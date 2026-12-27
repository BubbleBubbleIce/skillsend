package webui

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/BubbleBubbleIce/skillsend/core"
)

type discoverItem struct {
	core.CatalogSkill
	Key     string   `json:"key"`
	Status  string   `json:"status"`
	Rel     string   `json:"rel,omitempty"`
	Enabled []string `json:"enabled,omitempty"`
}

type discoverResponse struct {
	Feeds  []core.FeedStatus `json:"feeds"`
	Skills []discoverItem    `json:"skills"`
}

// A feed can reuse an ID for a different repository or path after a refresh.
func catalogKey(skill core.CatalogSkill) string {
	data, _ := json.Marshal(skill)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func repositoryURL(source string) string {
	return strings.TrimSuffix(strings.TrimRight(source, "/"), ".git")
}

func (s *Server) handleDiscover(w http.ResponseWriter, r *http.Request) {
	if s.hub == "" {
		writeError(w, http.StatusConflict, "请先设置 Hub")
		return
	}
	refresh := r.Method == http.MethodPost
	if refresh {
		if !readJSON(w, r, &struct{}{}) {
			return
		}
		if !s.refreshFeeds.TryLock() {
			writeError(w, http.StatusConflict, "索引正在刷新")
			return
		}
		defer s.refreshFeeds.Unlock()
	}
	catalog, err := core.Discover(r.Context(), s.hub, refresh)
	if err != nil {
		failOperation(w, err)
		return
	}
	items, err := s.discoveryStatus(catalog.Skills)
	if err != nil {
		failOperation(w, err)
		return
	}
	writeJSON(w, http.StatusOK, discoverResponse{Feeds: catalog.Feeds, Skills: items})
}

func (s *Server) discoveryStatus(entries []core.CatalogSkill) ([]discoverItem, error) {
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		return nil, err
	}
	manifest, err := core.LoadManifest(st.Hub)
	if err != nil {
		return nil, err
	}
	local := make(map[string]core.Skill, len(st.Skills))
	for _, sk := range st.Skills {
		local[sk.Name] = sk
	}
	out := make([]discoverItem, 0, len(entries))
	for _, entry := range entries {
		item := discoverItem{CatalogSkill: entry, Key: catalogKey(entry), Status: "available"}
		sk, found := local[entry.Name]
		_, reserved := manifest.Get(entry.Name)
		switch {
		case found && repositoryURL(sk.Upstream.Source) == repositoryURL(entry.Source) &&
			sk.Upstream.Path == entry.Path && sk.Upstream.Ref == entry.Ref:
			item.Status, item.Rel, item.Enabled = "installed", sk.Rel, enabledTargets(sk, st.Targets)
		case found || reserved:
			item.Status = "conflict"
		default:
			if _, err := os.Lstat(filepath.Join(st.Hub, entry.Name)); !os.IsNotExist(err) {
				item.Status = "conflict"
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Server) discoverEntry(w http.ResponseWriter, r *http.Request, key string) (core.ImportSkillRequest, bool) {
	if s.hub == "" {
		writeError(w, http.StatusConflict, "请先设置 Hub")
		return core.ImportSkillRequest{}, false
	}
	if key == "" {
		writeError(w, http.StatusBadRequest, "请选择索引中的 Skill")
		return core.ImportSkillRequest{}, false
	}
	catalog, err := core.Discover(r.Context(), s.hub, false)
	if err != nil {
		failOperation(w, err)
		return core.ImportSkillRequest{}, false
	}
	for _, entry := range catalog.Skills {
		if catalogKey(entry) == key {
			return core.ImportSkillRequest{
				Name: entry.Name, Source: entry.Source, Ref: entry.Ref, Path: entry.Path,
			}, true
		}
	}
	writeError(w, http.StatusConflict, "索引条目已变化，请重新扫描并预览")
	return core.ImportSkillRequest{}, false
}

func (s *Server) handleDiscoverPreview(w http.ResponseWriter, r *http.Request) {
	var req struct{ Key string }
	if !readJSON(w, r, &req) {
		return
	}
	entry, ok := s.discoverEntry(w, r, req.Key)
	if !ok {
		return
	}
	preview, err := core.PreviewRemoteSkill(r.Context(), s.hub, entry)
	if err != nil {
		failOperation(w, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewedFiles(entry, preview))
}

func (s *Server) handleDiscoverImport(w http.ResponseWriter, r *http.Request) {
	var req struct{ Key, Head string }
	if !readJSON(w, r, &req) {
		return
	}
	if req.Head == "" {
		writeError(w, http.StatusBadRequest, "请先预览并核对上游提交")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.discoverEntry(w, r, req.Key)
	if !ok {
		return
	}
	entry.TargetSha = req.Head
	rel, err := core.ImportSkill(r.Context(), s.hub, entry)
	switch {
	case errors.Is(err, core.ErrPreviewExpired):
		writeError(w, http.StatusConflict, "上游提交已变化，请重新预览后再导入")
		return
	case errors.Is(err, core.ErrConflict):
		writeError(w, http.StatusConflict, "Hub 已有同名目录、Skill 或上游记录，未覆盖任何内容")
		return
	case err != nil:
		failOperation(w, err)
		return
	}
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "已导入 "+rel+"，但重新扫描失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, opResponse{Message: "已导入 " + rel, State: ptrSnapshot(buildSnapshot(st)), Rel: rel})
}
