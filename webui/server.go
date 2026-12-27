// Package webui serves Skillberth's optional local browser interface.
//
// The server is deliberately small and local-only: it binds to a loopback
// address, embeds every asset in the binary, and exposes the same core
// operations the TUI already uses. It adds no persistent state of its own.
package webui

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"

	"github.com/BubbleBubbleIce/skillsend/core"
)

//go:embed assets
var embeddedAssets embed.FS

// Server is the browser-facing adapter over the same core used by the TUI.
type Server struct {
	hub     string
	targets []string

	// First-run setup: when hub is empty the UI is shown a setup screen and
	// POST /api/setup persists the chosen directory through saveHub.
	saveHub      func(string) error
	suggestedHub string
	setupReason  string

	// mu serialises mutating operations. Reads (state, skill content, diffs)
	// can proceed while a long network operation is running.
	mu           sync.Mutex
	refreshFeeds sync.Mutex
	mux          *http.ServeMux
	root         fs.FS
}

// New builds a local web UI server for one hub and its target directories.
func New(hub string, targets []string) *Server {
	return NewWithSetup(hub, targets, SetupOptions{})
}

// SetupOptions carries the main package's config adapter into the web layer,
// without making webui depend on the executable's config file code.
type SetupOptions struct {
	Version      string
	Desktop      bool
	SuggestedHub string
	Reason       string
	Save         func(string) error
}

// NewWithSetup builds a server that can finish first-run configuration from
// the UI when hub is empty.
func NewWithSetup(hub string, targets []string, setup SetupOptions) *Server {
	root, err := fs.Sub(embeddedAssets, "assets")
	if err != nil {
		panic(err) // the embedded directory is part of the binary
	}
	s := &Server{
		hub:          hub,
		targets:      append([]string(nil), targets...),
		root:         root,
		saveHub:      setup.Save,
		suggestedHub: setup.SuggestedHub,
		setupReason:  setup.Reason,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /assets/{name}", s.handleAsset)
	mux.HandleFunc("GET /api/app", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"version": setup.Version, "desktop": setup.Desktop})
	})
	if setup.Desktop {
		mux.HandleFunc("POST /api/desktop", s.handleDesktop)
	}
	s.registerRepository(mux)
	s.registerFeeds(mux)
	s.registerFiles(mux)
	mux.HandleFunc("GET /api/library", s.handleLibrary)
	mux.HandleFunc("POST /api/library", s.handleLibrary)
	mux.HandleFunc("POST /api/profiles/preview", s.handleProfile)
	mux.HandleFunc("POST /api/profiles/apply", s.handleProfile)

	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/skill", s.handleSkill)
	mux.HandleFunc("GET /api/discover", s.handleDiscover)
	mux.HandleFunc("POST /api/discover/refresh", s.handleDiscover)
	mux.HandleFunc("POST /api/discover/preview", s.handleDiscoverPreview)
	mux.HandleFunc("POST /api/discover/import", s.handleDiscoverImport)
	mux.HandleFunc("GET /api/codex/plugins", s.handleCodexPlugins)
	mux.HandleFunc("POST /api/codex/plugins", s.handleCodexPlugins)
	mux.HandleFunc("GET /api/backups", s.handleBackups)
	mux.HandleFunc("GET /api/backups/files", s.handleBackupFiles)
	mux.HandleFunc("POST /api/backups/restore", s.handleBackupRestore)
	mux.HandleFunc("POST /api/backups/delete", s.handleBackupDelete)
	mux.HandleFunc("GET /api/hub/diff", s.handleDiff)
	mux.HandleFunc("GET /api/hub/scope", s.handleScope)
	mux.HandleFunc("POST /api/setup", s.handleSetup)

	mux.HandleFunc("POST /api/link", s.handleLink)
	mux.HandleFunc("POST /api/targets/adopt", s.handleAdopt)
	mux.HandleFunc("POST /api/targets/remove-link", s.handleRemoveLink)
	mux.HandleFunc("POST /api/hub/pull", s.handlePull)
	mux.HandleFunc("POST /api/hub/push", s.handlePush)
	mux.HandleFunc("POST /api/hub/commit", s.handleCommit)
	mux.HandleFunc("POST /api/hub/update", s.handleUpdate)
	mux.HandleFunc("POST /api/hub/update-stream", s.handleUpdate)
	mux.HandleFunc("GET /api/skill/upstream-diff", s.handleDiff)
	mux.HandleFunc("POST /api/hub/staleness", s.handleStaleness)
	mux.HandleFunc("POST /api/hub/clone", s.handleClone)
	mux.HandleFunc("POST /api/upstream", s.handleUpstream)
	mux.HandleFunc("GET /api/skill/upstream-preview", s.handlePreview)
	mux.HandleFunc("GET /api/skill/delete-plan", s.handleDeletePlan)
	mux.HandleFunc("POST /api/skill/update", s.handleSkillUpdate)
	mux.HandleFunc("POST /api/skill/delete", s.handleDelete)
	mux.HandleFunc("POST /api/hub/prune-manifest", s.handlePrune)
	s.mux = mux
	return s
}

// Handler wraps the router with local-only guards and security headers.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
				"img-src 'self' data:; connect-src 'self'; font-src 'self'; base-uri 'none'; "+
				"form-action 'self'; frame-ancestors 'none'")

		if !isLocalHost(r.Host) {
			writeError(w, http.StatusForbidden, "只接受来自本机的访问")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		if r.Method == http.MethodPost {
			// A custom header forces a CORS preflight from other origins, which
			// this server never answers. The loopback host check is a second
			// line of defence against DNS-rebinding style requests.
			if r.Header.Get("X-Skillberth-Request") != "1" {
				writeError(w, http.StatusForbidden, "缺少本地请求标识")
				return
			}
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				writeError(w, http.StatusUnsupportedMediaType, "请求必须为 application/json")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		}
		s.mux.ServeHTTP(w, r)
	})
}

func isLocalHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) handleIndex(w http.ResponseWriter, _ *http.Request) {
	data, err := fs.ReadFile(s.root, "index.html")
	if err != nil {
		http.Error(w, "index.html missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleAsset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" || path.Base(name) != name || strings.HasPrefix(name, ".") {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(s.root, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ct := mime.TypeByExtension(path.Ext(name))
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

// writeJSON writes one JSON response. Encoding happens before the status is
// committed so a marshalling failure cannot leave a half-written 200.
func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "encoding response: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(append(data, '\n'))
}

type errorResponse struct {
	Error string `json:"error"`
	// Scope is populated when a commit's reviewed scope became stale.
	Scope []ChangeView `json:"scope,omitempty"`
	// First-run setup metadata lets the UI offer a configuration screen
	// instead of a dead end when /api/state is called before a Hub exists.
	NeedsSetup   bool     `json:"needsSetup,omitempty"`
	SuggestedHub string   `json:"suggestedHub,omitempty"`
	SetupReason  string   `json:"setupReason,omitempty"`
	TargetPaths  []string `json:"targetPaths,omitempty"`
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "请求内容无法解析："+err.Error())
		return false
	}
	return true
}

// friendlyError turns the sentinel errors that describe a refused operation
// into actionable Chinese copy. Unknown errors keep their original detail.
func friendlyError(err error) string {
	switch {
	case errors.Is(err, errTargetMissing):
		return err.Error()
	case errors.Is(err, errUnknownTarget):
		return "未知的 Target"
	case errors.Is(err, errSkillNotFound):
		return "这个 Skill 已不在 Hub 中，请刷新后重试"
	case errors.Is(err, core.ErrConflict):
		return "目标位置已被占用，Skillberth 不会覆盖它（不是 Hub 链接）。"
	case errors.Is(err, core.ErrNotLink):
		return "这不是一个链接，Skillberth 不会删除真实目录或文件。"
	case errors.Is(err, core.ErrOutsideHub):
		return "这个链接不指向 Hub，Skillberth 不会改动它。"
	case errors.Is(err, core.ErrDirtySkill):
		return "存在未提交或未跟踪的文件，请重新查看删除清单并输入 Skill 名称。"
	case errors.Is(err, core.ErrNoUpstream):
		return "该 Skill 未设置 Upstream"
	case errors.Is(err, core.ErrInvalidSkill):
		return "无效的 Skill 目录，请检查路径和 SKILL.md"
	case errors.Is(err, core.ErrDiverged):
		return "本地有改动，已跳过更新以保护你的内容。"
	case errors.Is(err, core.ErrNoBaseline):
		return "没有可用的上游基线，已跳过更新。"
	case errors.Is(err, core.ErrNonFastForward):
		return "上游历史不是 fast-forward，已跳过更新。"
	default:
		return err.Error()
	}
}

func fail(w http.ResponseWriter, status int, err error) {
	writeError(w, status, friendlyError(err))
}
