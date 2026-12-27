package webui

import (
	"errors"
	"net/http"
	"strings"

	"github.com/BubbleBubbleIce/skillsend/core"
)

func (s *Server) registerFeeds(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/feeds", s.handleFeeds)
	mux.HandleFunc("POST /api/feeds", s.handleFeeds)
	mux.HandleFunc("POST /api/feeds/test", s.handleFeeds)
	mux.HandleFunc("POST /api/feeds/refresh", s.handleFeeds)
}

func (s *Server) handleFeeds(w http.ResponseWriter, r *http.Request) {
	if s.hub == "" {
		writeError(w, http.StatusConflict, "请先设置 Hub")
		return
	}
	var refresh struct {
		Index    int    `json:"index"`
		Revision string `json:"revision"`
	}
	switch r.URL.Path {
	case "/api/feeds/test":
		var req struct{ URL string }
		if !readJSON(w, r, &req) {
			return
		}
		count, err := core.TestFeed(r.Context(), strings.TrimSpace(req.URL))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"count": count})
		return
	case "/api/feeds/refresh":
		if !readJSON(w, r, &refresh) {
			return
		}
		if refresh.Index < 1 {
			writeError(w, http.StatusBadRequest, "请选择自定义索引源")
			return
		}
		if !s.refreshFeeds.TryLock() {
			writeError(w, http.StatusConflict, "索引正在刷新")
			return
		}
		defer s.refreshFeeds.Unlock()
	case "/api/feeds":
		if r.Method == http.MethodPost {
			var change core.FeedChange
			if !readJSON(w, r, &change) {
				return
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if err := core.SaveFeed(s.hub, change); err != nil {
				feedError(w, err)
				return
			}
		}
	}
	list, err := core.ListFeeds(r.Context(), s.hub, refresh.Revision, refresh.Index)
	if err != nil {
		feedError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func feedError(w http.ResponseWriter, err error) {
	if errors.Is(err, core.ErrFeedsChanged) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}
