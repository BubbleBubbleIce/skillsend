package webui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/BubbleBubbleIce/skillsend/core"
)

var (
	errUnknownTarget = errors.New("unknown target")
	errTargetMissing = errors.New("target directory missing")
	errSkillNotFound = errors.New("skill not found")
)

// targetMissingError carries the missing path while still matching
// errTargetMissing for friendlyError.
type targetMissingError struct{ Path string }

func (e *targetMissingError) Error() string {
	return "Target 目录不存在，Skillberth 不会自动创建：" + e.Path
}
func (e *targetMissingError) Is(target error) bool { return target == errTargetMissing }

type opResponse struct {
	Imported  []string      `json:"imported,omitempty"`
	Message   string        `json:"message,omitempty"`
	Rel       string        `json:"rel,omitempty"`
	State     *Snapshot     `json:"state,omitempty"`
	Report    *UpdateReport `json:"report,omitempty"`
	Staleness []StaleView   `json:"staleness,omitempty"`
}

type UpdateReport = core.UpdateReport

// StaleView is one upstream freshness result.
type StaleView struct {
	Name     string `json:"name"`
	Behind   int    `json:"behind"`
	UpToDate bool   `json:"upToDate"`
	Diverged bool   `json:"diverged"`
	Error    string `json:"error,omitempty"`
}

func (s *Server) targetIndex(id string) (int, error) {
	i, err := strconv.Atoi(id)
	if err != nil || i < 0 || i >= len(s.targets) {
		return 0, errUnknownTarget
	}
	return i, nil
}

func requireTargetDir(targetPath string) error {
	info, err := os.Stat(targetPath)
	if err != nil {
		if os.IsNotExist(err) {
			return &targetMissingError{Path: targetPath}
		}
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("Target 路径不是目录：%s", targetPath)
	}
	return nil
}

func findTargetEntry(st *core.State, targetID, name string) (core.Target, core.TargetEntry, bool, error) {
	i, err := strconv.Atoi(targetID)
	if err != nil || i < 0 || i >= len(st.Targets) {
		return core.Target{}, core.TargetEntry{}, false, errUnknownTarget
	}
	target := st.Targets[i]
	if name == "" || filepath.Base(name) != name {
		return target, core.TargetEntry{}, false, nil
	}
	for _, entry := range target.Entries {
		if entry.Name == name {
			return target, entry, true, nil
		}
	}
	return target, core.TargetEntry{}, false, nil
}

func respondWithState(w http.ResponseWriter, st *core.State, message string) {
	snap := buildSnapshot(st)
	writeJSON(w, http.StatusOK, opResponse{Message: message, State: &snap})
}

func failOperation(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, context.Canceled):
		status = 499
	case errors.Is(err, context.DeadlineExceeded):
		status = http.StatusGatewayTimeout
	case errors.Is(err, core.ErrInvalidPreview):
		status = http.StatusBadRequest
	case errors.Is(err, core.ErrInvalidBackup), errors.Is(err, core.ErrRestoreConflict),
		errors.Is(err, core.ErrPreviewExpired), errors.Is(err, errUnknownTarget), errors.Is(err, errSkillNotFound),
		errors.Is(err, errTargetMissing), errors.Is(err, core.ErrConflict), errors.Is(err, core.ErrNotLink),
		errors.Is(err, core.ErrOutsideHub), core.IsUpdateBlocked(err), errors.Is(err, core.ErrNoUpstream),
		errors.Is(err, core.ErrDirtySkill), errors.Is(err, core.ErrInvalidSkill):
		status = http.StatusConflict
	}
	writeError(w, status, friendlyError(err))
}

func (s *Server) handleLink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Skill   string   `json:"skill"`
		Target  string   `json:"target"`
		Enabled *bool    `json:"enabled"`
		Source  string   `json:"source"`
		Group   []string `json:"group"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	single, group := req.Skill != "", req.Group != nil
	if req.Enabled == nil || single == group || s.hub == "" {
		writeError(w, http.StatusBadRequest, "请指定 Skill 或来源组及开关状态")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	idx, err := s.targetIndex(req.Target)
	if err != nil {
		failOperation(w, err)
		return
	}
	target := st.Targets[idx]
	verb := "已停用"
	if *req.Enabled {
		if err := requireTargetDir(target.Path); err != nil {
			failOperation(w, err)
			return
		}
		verb = "已启用"
	}
	var label string
	if group {
		if _, err := st.SetGroupLinks(target, req.Source, req.Group, *req.Enabled); err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		label = fmt.Sprintf("整组 %d 个 Skill", len(req.Group))
	} else {
		sk, ok := findSkill(st, req.Skill)
		if !ok {
			failOperation(w, errSkillNotFound)
			return
		}
		label = sk.Label
		if *req.Enabled {
			err = core.Enable(st.Hub, target.Path, sk.Rel)
		} else {
			err = core.Disable(st.Hub, target.Path, sk.Name)
		}
		if err != nil {
			failOperation(w, err)
			return
		}
	}
	st, err = core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	respondWithState(w, st, fmt.Sprintf("%s %s · %s", verb, label, targetLabel(target.Path)))
}

func (s *Server) handleAdopt(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target  string   `json:"target"`
		Entry   string   `json:"entry"`
		Source  string   `json:"source"`
		Entries []string `json:"entries"`
	}
	if !readJSON(w, r, &req) {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hub == "" {
		writeError(w, http.StatusConflict, "请先设置 Hub")
		return
	}
	if req.Entries != nil {
		idx, err := s.targetIndex(req.Target)
		if err != nil {
			failOperation(w, err)
			return
		}
		if err := core.AdoptGroup(s.hub, s.targets[idx], req.Source, req.Entries); err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		st, err := core.Scan(s.hub, s.targets)
		if err != nil {
			failOperation(w, err)
			return
		}
		respondWithState(w, st, fmt.Sprintf("已收编 %d 个 Skill，并在原位置建立直链", len(req.Entries)))
		return
	}
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	target, entry, ok, err := findTargetEntry(st, req.Target, req.Entry)
	if err != nil {
		failOperation(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "Target 中找不到这个条目，请刷新后重试")
		return
	}
	if entry.Kind != core.KindForeignDir {
		writeError(w, http.StatusConflict, "只有外部实体目录可以收编")
		return
	}
	if entry.Conflicts {
		writeError(w, http.StatusConflict, "Hub 中已有同名 Skill；请先处理名称冲突，Skillberth 不会覆盖。")
		return
	}
	manifest, err := core.LoadManifest(st.Hub)
	if err != nil {
		failOperation(w, err)
		return
	}
	meta, err := core.Adopt(filepath.Join(target.Path, entry.Name), st.Hub, manifest)
	if err != nil {
		failOperation(w, err)
		return
	}
	st, err = core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	message := "已把 " + entry.Name + " 收编进 Hub，并在原位置建立直链"
	if meta.Source != "" {
		message += "；已记录 Upstream"
	}
	respondWithState(w, st, message)
}

func (s *Server) handleRemoveLink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target string `json:"target"`
		Entry  string `json:"entry"`
	}
	if !readJSON(w, r, &req) {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	target, entry, ok, err := findTargetEntry(st, req.Target, req.Entry)
	if err != nil {
		failOperation(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "Target 中找不到这个条目，请刷新后重试")
		return
	}
	switch entry.Kind {
	case core.KindForeignLink, core.KindBroken:
		// These are the only entries the user may remove without first
		// adopting them.
	case core.KindHubLink:
		writeError(w, http.StatusConflict, "这是 Hub 链接，请用开关停用。")
		return
	default:
		writeError(w, http.StatusConflict, "真实目录不会被删除，只能显式收编。")
		return
	}
	if err := core.RemoveLink(target.Path, entry.Name); err != nil {
		failOperation(w, err)
		return
	}
	st, err = core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	respondWithState(w, st, "已移除链接 "+entry.Name+"（没有改动链接所指向的内容）")
}

func (s *Server) handlePull(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	if !st.RepoOK {
		writeError(w, http.StatusConflict, "Hub 不是可用的 git 仓库")
		return
	}
	if err := core.PullFF(st.Hub); err != nil {
		failOperation(w, err)
		return
	}
	st, err = core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	respondWithState(w, st, "Hub 已 fast-forward 更新")
}

func (s *Server) handlePush(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	if !st.RepoOK {
		writeError(w, http.StatusConflict, "Hub 不是可用的 git 仓库")
		return
	}
	if err := core.Push(st.Hub); err != nil {
		failOperation(w, err)
		return
	}
	st, err = core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	respondWithState(w, st, "Hub 已推送到远端")
}

func (s *Server) handleCommit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Message string       `json:"message"`
		Scope   []ChangeView `json:"scope"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Message) == "" {
		writeError(w, http.StatusBadRequest, "请输入提交说明")
		return
	}
	if req.Scope == nil {
		writeError(w, http.StatusBadRequest, "请先查看完整的提交范围，再确认提交")
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	if !st.RepoOK {
		writeError(w, http.StatusConflict, "Hub 不是可用的 git 仓库")
		return
	}
	scope, err := core.CommitScope(st.Hub)
	if err != nil {
		failOperation(w, err)
		return
	}
	if !sameScope(scope, req.Scope) {
		writeJSON(w, http.StatusConflict, errorResponse{
			Error: "提交范围已经变化，请查看新的范围后再次确认。",
			Scope: changeViews(scope),
		})
		return
	}
	committed, err := core.CommitAll(st.Hub, strings.TrimSpace(req.Message))
	if err != nil {
		failOperation(w, err)
		return
	}
	st, err = core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	message := "已提交全部变更"
	if !committed {
		message = "没有可提交的变更"
	}
	respondWithState(w, st, message)
}

func sameScope(actual []core.FileChange, reviewed []ChangeView) bool {
	if len(actual) != len(reviewed) {
		return false
	}
	for i := range actual {
		a := actual[i]
		b := reviewed[i]
		if a.Path != b.Path || a.Status != b.Status || a.OldPath != b.OldPath {
			return false
		}
	}
	return true
}

func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hub == "" {
		failOperation(w, core.ErrInvalidSkill)
		return
	}
	stream := r.URL.Path == "/api/hub/update-stream"
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	var progress func(core.UpdateProgress)
	encoder := json.NewEncoder(w)
	if stream {
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
		w.Header().Set("X-Accel-Buffering", "no")
		controller := http.NewResponseController(w)
		progress = func(p core.UpdateProgress) {
			if ctx.Err() != nil {
				return
			}
			err := encoder.Encode(struct {
				Type string `json:"type"`
				core.UpdateProgress
			}{"progress", p})
			if err != nil || controller.Flush() != nil {
				cancel()
			}
		}
		progress(core.UpdateProgress{Stage: "hub", Message: "正在拉取 Hub…"})
	}
	report, err := core.UpdateAll(ctx, s.hub, core.UpdateAllOptions{}, progress)
	// Per-skill failures are part of a completed report. Cancellation is not.
	if ctx.Err() != nil {
		if !stream {
			failOperation(w, ctx.Err())
		}
		return
	}
	result := opResponse{Message: report.Summary, Report: &report}
	if err != nil {
		result.Message += " · " + friendlyError(err)
	}
	st, err := core.Scan(s.hub, s.targets)
	if ctx.Err() != nil {
		if !stream {
			failOperation(w, ctx.Err())
		}
		return
	}
	if err != nil {
		if stream {
			encoder.Encode(map[string]string{"type": "error", "error": friendlyError(err)})
		} else {
			failOperation(w, err)
		}
		return
	}
	result.State = ptrSnapshot(buildSnapshot(st))
	if stream {
		encoder.Encode(struct {
			Type string `json:"type"`
			opResponse
		}{"done", result})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleStaleness(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Context().Err() != nil {
		failOperation(w, r.Context().Err())
		return
	}
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	manifest, err := core.LoadManifest(st.Hub)
	if err != nil {
		failOperation(w, err)
		return
	}
	results, err := core.CheckStalenessCtx(r.Context(), st.Hub, manifest)
	if err != nil {
		failOperation(w, err)
		return
	}
	out := make([]StaleView, 0, len(results))
	for _, result := range results {
		sv := StaleView{
			Name:     result.Name,
			Behind:   result.Behind,
			UpToDate: result.UpToDate,
			Diverged: result.Diverged,
		}
		if result.Err != nil {
			sv.Error = result.Err.Error()
		}
		out = append(out, sv)
	}
	message := fmt.Sprintf("已检查 %d 个 Upstream", len(out))
	if len(out) == 0 {
		message = "没有记录 Upstream 的 Skill"
	}
	writeJSON(w, http.StatusOK, opResponse{
		Message:   message,
		State:     ptrSnapshot(buildSnapshot(st)),
		Staleness: out,
	})
}

func (s *Server) handleClone(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.URL) == "" {
		writeError(w, http.StatusBadRequest, "请输入 Git URL")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	names, err := core.CloneIntoHub(st.Hub, req.URL)
	if err != nil {
		failOperation(w, err)
		return
	}
	st, err = core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	message := "已从 Git 导入 " + strings.Join(names, "、")
	var imported []string
	for _, sk := range st.Skills {
		if slices.Contains(names, sk.Name) {
			imported = append(imported, sk.Rel)
		}
	}
	writeJSON(w, http.StatusOK, opResponse{Message: message, State: ptrSnapshot(buildSnapshot(st)), Imported: imported})
}

func (s *Server) handleUpstream(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Skill  string `json:"skill"`
		Source *string
		Ref    *string
		Path   *string
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	sk, ok := findSkill(st, req.Skill)
	if !ok {
		failOperation(w, errSkillNotFound)
		return
	}
	in := core.UpstreamInput{Source: sk.Upstream.Source, Ref: sk.Upstream.Ref, Path: sk.Upstream.Path}
	if req.Source != nil {
		in.Source = *req.Source
	}
	if req.Ref != nil {
		in.Ref = *req.Ref
	}
	if req.Path != nil {
		in.Path = *req.Path
	}
	err = core.SetUpstream(st.Hub, sk.Name, sk.Rel, in)
	s.skillResponse(w, "已保存 "+sk.Name+" 的 Upstream 设置", err)
}

// handleSetup is the first-run path for desktop-first users. It accepts an
// existing directory, persists it through the main package's config adapter,
// and returns a normal snapshot so the UI can enter the workspace.
func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Hub string `json:"hub"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	raw := strings.TrimSpace(req.Hub)
	if raw == "" {
		writeError(w, http.StatusBadRequest, "请输入 Hub 目录的路径")
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hub != "" {
		writeError(w, http.StatusConflict, "Hub 已经设置好了")
		return
	}
	if s.saveHub == nil {
		writeError(w, http.StatusInternalServerError, "当前启动方式不支持在这里保存 Hub 配置")
		return
	}
	path := expandHome(raw)
	abs, err := filepath.Abs(path)
	if err != nil {
		writeError(w, http.StatusBadRequest, "无法解析这个路径："+err.Error())
		return
	}
	info, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusBadRequest, "这个目录不存在。请先创建它，或者选择一个已有的 Hub 目录。")
			return
		}
		failOperation(w, err)
		return
	}
	if !info.IsDir() {
		writeError(w, http.StatusBadRequest, "这个路径不是目录")
		return
	}
	if err := s.saveHub(abs); err != nil {
		writeError(w, http.StatusInternalServerError, "保存配置失败："+err.Error())
		return
	}
	s.hub = abs
	st, err := core.Scan(abs, s.targets)
	if err != nil {
		failOperation(w, err)
		return
	}
	writeJSON(w, http.StatusOK, opResponse{
		Message: "Hub 已设置：" + abs,
		State:   ptrSnapshot(buildSnapshot(st)),
	})
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if path == "~" {
				return home
			}
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

func ptrSnapshot(s Snapshot) *Snapshot { return &s }

func (s *Server) handleCodexPlugins(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var req struct {
			ID      string `json:"id"`
			Enabled *bool  `json:"enabled"`
		}
		if !readJSON(w, r, &req) {
			return
		}
		if req.Enabled == nil || req.ID == "" {
			writeError(w, 400, "请指定插件和启用状态")
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := core.SetCodexPlugin(req.ID, *req.Enabled); err != nil {
			writeError(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, opResponse{Message: "已保存插件设置，请重启 Codex 使配置生效。"})
		return
	}
	plugins, err := core.CodexPlugins()
	if err != nil {
		failOperation(w, err)
		return
	}
	writeJSON(w, 200, plugins)
}
