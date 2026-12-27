package webui

import (
	"fmt"
	"net/http"

	"github.com/BubbleBubbleIce/skillsend/core"
)

func (s *Server) skillResponse(w http.ResponseWriter, message string, err error) {
	if err != nil {
		failOperation(w, err)
		return
	}
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	respondWithState(w, st, message)
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rel := r.URL.Query().Get("rel")
	meta, err := core.SkillUpstream(s.hub, rel)
	if err != nil {
		failOperation(w, err)
		return
	}
	preview, err := core.PreviewUpstreamUpdate(r.Context(), s.hub, rel, meta, nil)
	if err != nil {
		failOperation(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleDeletePlan(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	plan, err := core.PlanDeleteSkill(s.hub, s.targets, r.URL.Query().Get("rel"))
	if err != nil {
		failOperation(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) handleSkillUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Skill, TargetSha string
		Force            bool
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err := core.SyncSkill(r.Context(), s.hub, req.Skill, core.UpdateOptions{Force: req.Force, TargetSha: req.TargetSha})
	s.skillResponse(w, "已同步 "+req.Skill, err)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Skill      string
		AllowDirty bool
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	deleted, err := core.DeleteSkill(s.hub, s.targets, req.Skill, core.DeleteOptions{AllowDirty: req.AllowDirty})
	s.skillResponse(w, "已删除 "+req.Skill+"，备份保存在 "+deleted.BackupDir, err)
}

func (s *Server) handlePrune(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hub == "" {
		failOperation(w, core.ErrInvalidSkill)
		return
	}
	removed, err := core.PruneManifest(s.hub)
	s.skillResponse(w, fmt.Sprintf("已清理 %d 条失效的 Upstream 记录", len(removed)), err)
}
