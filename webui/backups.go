package webui

import (
	"net/http"

	"github.com/BubbleBubbleIce/skillsend/core"
)

func (s *Server) handleBackups(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	backups, err := core.ListBackups(s.hub)
	if err != nil {
		failOperation(w, err)
		return
	}
	writeJSON(w, http.StatusOK, backups)
}

func (s *Server) handleBackupFiles(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	files, err := core.BackupFiles(s.hub, r.URL.Query().Get("id"))
	if err != nil {
		failOperation(w, err)
		return
	}
	writeJSON(w, http.StatusOK, files)
}

type backupRequest struct {
	ID string `json:"id"`
}

func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	var req backupRequest
	if !readJSON(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err := core.RestoreBackup(s.hub, s.targets, req.ID)
	s.skillResponse(w, "已恢复 Skill，原备份已保留", err)
}

func (s *Server) handleBackupDelete(w http.ResponseWriter, r *http.Request) {
	var req backupRequest
	if !readJSON(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := core.DeleteBackup(s.hub, req.ID); err != nil {
		failOperation(w, err)
		return
	}
	writeJSON(w, http.StatusOK, opResponse{Message: "已删除备份"})
}
