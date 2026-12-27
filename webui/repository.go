package webui

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/BubbleBubbleIce/skillsend/core"
)

func (s *Server) registerRepository(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/repository/scan", s.handleRepositoryScan)
	mux.HandleFunc("POST /api/repository/preview", s.handleRepositoryPreview)
	mux.HandleFunc("POST /api/repository/import", s.handleRepositoryImport)
}

func (s *Server) handleRepositoryScan(w http.ResponseWriter, r *http.Request) {
	var req struct{ Source, Ref string }
	if !readJSON(w, r, &req) {
		return
	}
	if !strings.HasPrefix(req.Source, "https://") {
		writeError(w, http.StatusBadRequest, "请使用公开的 HTTPS Git 仓库地址")
		return
	}
	head, entries, err := core.ScanRepository(r.Context(), s.hub, req.Source, req.Ref)
	if err != nil {
		failOperation(w, err)
		return
	}
	items, err := s.discoveryStatus(entries)
	if err != nil {
		failOperation(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"head": head, "skills": items})
}

func (s *Server) handleRepositoryPreview(w http.ResponseWriter, r *http.Request) {
	var req core.ImportSkillRequest
	if !readJSON(w, r, &req) {
		return
	}
	if !strings.HasPrefix(req.Source, "https://") || req.Name == "" {
		failOperation(w, core.ErrInvalidPreview)
		return
	}
	p, err := core.PreviewRepositorySkill(r.Context(), s.hub, req)
	if err != nil {
		failOperation(w, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewedFiles(req, p))
}

type repositorySelection struct {
	Name, Path, FileToken string
}

func (s *Server) handleRepositoryImport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Source, Ref, Head string
		Skills            []repositorySelection
	}
	if !readJSON(w, r, &req) {
		return
	}
	if s.hub == "" || len(req.Skills) == 0 || !strings.HasPrefix(req.Source, "https://") {
		failOperation(w, core.ErrInvalidPreview)
		return
	}

	// Validate the entire selection before touching the Hub, including the
	// review token for each exact path and commit. Same-name choices collide.
	seen := make(map[string]bool)
	items := make([]core.ImportSkillRequest, 0, len(req.Skills))
	for _, sk := range req.Skills {
		entry := core.ImportSkillRequest{Name: sk.Name, Source: req.Source, Ref: req.Ref, Path: sk.Path, TargetSha: req.Head}
		if !verifyReviewed(entry, req.Head, sk.FileToken) {
			writeError(w, http.StatusConflict, "请重新预览所有选中的 Skill")
			return
		}
		if seen[sk.Name] {
			writeError(w, http.StatusConflict, "请为同名 Skill 只选择一个目录")
			return
		}
		seen[sk.Name] = true
		items = append(items, entry)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	enc := json.NewEncoder(w)
	controller := http.NewResponseController(w)
	var batch core.UpstreamBatch
	for _, entry := range items {
		if r.Context().Err() != nil {
			return
		}
		rel, err := batch.ImportSkill(r.Context(), s.hub, entry)
		event := map[string]string{"type": "progress", "name": entry.Name, "rel": rel}
		switch {
		case errors.Is(err, core.ErrPreviewExpired):
			event["error"] = "上游提交已变化，请重新扫描并预览"
		case errors.Is(err, core.ErrConflict):
			event["error"] = "Hub 中已有同名内容，未覆盖"
		case err != nil:
			event["error"] = friendlyError(err)
		}
		if enc.Encode(event) != nil || controller.Flush() != nil {
			return
		}
	}
	enc.Encode(map[string]string{"type": "done"})
}
