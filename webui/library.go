package webui

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/BubbleBubbleIce/skillsend/core"
)

type libraryResponse struct {
	core.Library
	Revision string `json:"revision"`
}

func (s *Server) handleLibrary(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var edit core.LibraryEdit
		if !readJSON(w, r, &edit) {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := core.SaveLibrary(s.hub, edit, len(s.targets)); err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, core.ErrLibraryChanged) {
				code = http.StatusConflict
			}
			writeError(w, code, err.Error())
			return
		}
	}
	lib, revision, err := core.LoadLibrary(s.hub)
	if err != nil {
		failOperation(w, err)
		return
	}
	writeJSON(w, http.StatusOK, libraryResponse{lib, revision})
}

func (s *Server) handleProfile(w http.ResponseWriter, r *http.Request) {
	var req struct{ Name, Revision, Review string }
	if !readJSON(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	lib, revision, err := core.LoadLibrary(s.hub)
	if err != nil {
		failOperation(w, err)
		return
	}
	var selected *core.Profile
	for i := range lib.Profiles {
		if lib.Profiles[i].Name == req.Name {
			selected = &lib.Profiles[i]
			break
		}
	}
	if revision != req.Revision || selected == nil {
		writeError(w, http.StatusConflict, core.ErrLibraryChanged.Error())
		return
	}
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	if r.URL.Path == "/api/profiles/preview" {
		plan, err := core.PlanProfile(st, *selected)
		if err != nil {
			failOperation(w, err)
			return
		}
		writeJSON(w, http.StatusOK, plan)
		return
	}
	n, err := core.ApplyProfile(st, *selected, req.Review)
	if err != nil {
		writeError(w, http.StatusConflict, fmt.Sprintf("已处理 %d 项，链接或配置有变化，请重新预览。%s", n, friendlyError(err)))
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"count": n})
}
