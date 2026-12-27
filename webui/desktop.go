package webui

import (
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/BubbleBubbleIce/skillsend/core"
)

// Registered only for the macOS sidecar. The webview supplies a Skill identifier,
// never an executable, a shell command, or an absolute path to open.
func (s *Server) handleDesktop(w http.ResponseWriter, r *http.Request) {
	var req struct{ Action, Rel string }
	if !readJSON(w, r, &req) {
		return
	}
	s.mu.Lock()
	hub := s.hub
	s.mu.Unlock()
	if req.Action == "choose" && hub == "" {
		const chooser = `try
activate
return POSIX path of (choose folder with prompt "选择 Skillberth Hub")
on error number -128
return ""
end try`
		out, err := exec.CommandContext(r.Context(), "/usr/bin/osascript", "-e", chooser).Output()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "无法打开目录选择器，请直接输入 Hub 路径")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"path": strings.TrimSuffix(string(out), "\n")})
		return
	}
	args, err := desktopOpenArgs(hub, req.Action, req.Rel)
	if err != nil {
		failOperation(w, err)
		return
	}
	if err := exec.CommandContext(r.Context(), "/usr/bin/open", args...).Run(); err != nil {
		writeError(w, http.StatusInternalServerError, "macOS 无法打开所选项目")
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

func desktopOpenArgs(hub, action, rel string) ([]string, error) {
	if hub == "" {
		return nil, core.ErrInvalidSkill
	}
	if action == "hub" && rel == "" {
		abs, err := filepath.Abs(hub)
		return []string{"-a", "Finder", abs}, err
	}
	dir, err := core.SkillDirectory(hub, rel)
	if err != nil {
		return nil, err
	}
	switch action {
	case "reveal":
		return []string{"-R", dir}, nil
	case "document":
		return []string{filepath.Join(dir, "SKILL.md")}, nil
	default:
		return nil, core.ErrInvalidSkill
	}
}
