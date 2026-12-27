package webui

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BubbleBubbleIce/skillsend/core"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

// Snapshot is the browser-friendly projection of core.State. The JSON shape
// is consumed by webui/assets/*.js; keep the two sides in sync.
type Snapshot struct {
	Hub       string       `json:"hub"`
	HubName   string       `json:"hubName"`
	Home      string       `json:"home"`
	RepoOK    bool         `json:"repoOk"`
	Head      string       `json:"head"`
	HeadShort string       `json:"headShort"`
	Targets   []TargetView `json:"targets"`
	Skills    []SkillView  `json:"skills"`
	Changes   []ChangeView `json:"changes"`
}

// TargetView is one target directory plus its audited entries.
type TargetView struct {
	ID           string      `json:"id"`
	Label        string      `json:"label"`
	Path         string      `json:"path"`
	Missing      bool        `json:"missing"`
	HubLinks     int         `json:"hubLinks"`
	ForeignLinks int         `json:"foreignLinks"`
	ForeignDirs  int         `json:"foreignDirs"`
	Broken       int         `json:"broken"`
	Conflicts    int         `json:"conflicts"`
	Entries      []EntryView `json:"entries"`
}

// EntryView is one audited item inside a target directory.
type EntryView struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	LinkPath string `json:"linkPath,omitempty"`
	Resolved string `json:"resolved,omitempty"`
	HubSkill string `json:"hubSkill,omitempty"`
	Conflict bool   `json:"conflict"`
	Source   string `json:"source,omitempty"`
}

// SkillView is one skill in the hub.
type SkillView struct {
	Source      string       `json:"source,omitempty"`
	Name        string       `json:"name"`
	Rel         string       `json:"rel"`
	Label       string       `json:"label"`
	Description string       `json:"description"`
	Enabled     []string     `json:"enabled"`
	Dirty       []string     `json:"dirty"`
	Upstream    UpstreamView `json:"upstream"`
}

// UpstreamView describes recorded git provenance for a skill.
type UpstreamView struct {
	Source      string `json:"source"`
	Ref         string `json:"ref"`
	Path        string `json:"path"`
	Synced      string `json:"synced"`
	SyncedShort string `json:"syncedShort"`
}

// ChangeView is one uncommitted hub change.
type ChangeView struct {
	Status  string `json:"status"`
	Path    string `json:"path"`
	OldPath string `json:"oldPath,omitempty"`
}

// DetailResponse is the readable SKILL.md payload for the inspector.
type DetailResponse struct {
	Rel       string `json:"rel"`
	Content   string `json:"content"`
	HTML      string `json:"html"`
	Bytes     int    `json:"bytes"`
	UpdatedAt string `json:"updatedAt"`
}

// DiffResponse carries one read-only hub diff.
type DiffResponse struct {
	Path string `json:"path"`
	Diff string `json:"diff"`
}

var markdownRenderer = goldmark.New(goldmark.WithExtensions(extension.GFM))

func enabledTargets(sk core.Skill, targets []core.Target) []string {
	enabled := make([]string, 0, len(targets))
	for i, target := range targets {
		if sk.Enabled[target.Path] {
			enabled = append(enabled, strconv.Itoa(i))
		}
	}
	return enabled
}

func buildSnapshot(st *core.State) Snapshot {
	home, _ := os.UserHomeDir()
	snap := Snapshot{
		Hub:     st.Hub,
		HubName: filepath.Base(st.Hub),
		Home:    home,
		RepoOK:  st.RepoOK,
		Targets: make([]TargetView, 0, len(st.Targets)),
		Skills:  make([]SkillView, 0, len(st.Skills)),
		Changes: changeViews(st.Changes),
	}
	if st.RepoOK {
		if sha, err := core.HeadSha(st.Hub); err == nil {
			snap.Head = sha
			snap.HeadShort = core.ShortSha(sha)
		}
	}

	for i, target := range st.Targets {
		tv := TargetView{
			ID:      strconv.Itoa(i),
			Label:   targetLabel(target.Path),
			Path:    target.Path,
			Missing: target.Missing,
			Entries: make([]EntryView, 0, len(target.Entries)),
		}
		for _, entry := range target.Entries {
			ev := EntryView{
				Name:     entry.Name,
				Kind:     entry.Kind.String(),
				LinkPath: entry.LinkPath,
				Resolved: entry.Resolved,
				HubSkill: entry.HubSkill,
				Conflict: entry.Conflicts,
				Source:   entry.Source,
			}
			switch entry.Kind {
			case core.KindHubLink:
				tv.HubLinks++
			case core.KindForeignLink:
				tv.ForeignLinks++
			case core.KindForeignDir:
				tv.ForeignDirs++
			case core.KindBroken:
				tv.Broken++
			}
			if entry.Conflicts {
				tv.Conflicts++
			}
			tv.Entries = append(tv.Entries, ev)
		}
		snap.Targets = append(snap.Targets, tv)
	}

	for _, sk := range st.Skills {
		dirty := make([]string, 0, len(sk.Dirty))
		dirty = append(dirty, sk.Dirty...)
		snap.Skills = append(snap.Skills, SkillView{
			Source:      sk.Source,
			Name:        sk.Name,
			Rel:         sk.Rel,
			Label:       sk.Label,
			Description: sk.Description,
			Enabled:     enabledTargets(sk, st.Targets),
			Dirty:       dirty,
			Upstream: UpstreamView{
				Source:      sk.Upstream.Source,
				Ref:         sk.Upstream.Ref,
				Path:        sk.Upstream.Path,
				Synced:      sk.Upstream.Synced,
				SyncedShort: core.ShortSha(sk.Upstream.Synced),
			},
		})
	}
	return snap
}

func changeViews(changes []core.FileChange) []ChangeView {
	out := make([]ChangeView, 0, len(changes))
	for _, change := range changes {
		out = append(out, ChangeView{Status: change.Status, Path: change.Path, OldPath: change.OldPath})
	}
	return out
}

// targetLabel gives the configured targets human names, while keeping the
// derivation local instead of storing presentation labels in the model.
func targetLabel(targetPath string) string {
	name := strings.TrimPrefix(core.TargetName(targetPath), ".")
	if name == "" || name == "." {
		name = filepath.Base(targetPath)
	}
	if name == "" {
		return targetPath
	}
	r := []rune(name)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	// After aborting a stream the last successful update may still be saving.
	if r.URL.Query().Get("afterUpdate") == "1" {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	if s.hub == "" {
		writeJSON(w, http.StatusConflict, errorResponse{
			Error:        "还没有设置 Hub",
			NeedsSetup:   true,
			SuggestedHub: s.suggestedHub,
			SetupReason:  s.setupReason,
			TargetPaths:  append([]string(nil), s.targets...),
		})
		return
	}
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, buildSnapshot(st))
}

func (s *Server) handleSkill(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimSpace(r.URL.Query().Get("rel"))
	if rel == "" {
		writeError(w, http.StatusBadRequest, "缺少 Skill 标识")
		return
	}
	st, err := core.Scan(s.hub, s.targets)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	sk, ok := findSkill(st, rel)
	if !ok {
		writeError(w, http.StatusNotFound, "Hub 中找不到这个 Skill")
		return
	}
	skillPath := filepath.Join(st.Hub, filepath.FromSlash(sk.Rel), "SKILL.md")
	data, err := os.ReadFile(skillPath)
	if err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "这个 Skill 没有 SKILL.md")
			return
		}
		fail(w, http.StatusInternalServerError, err)
		return
	}
	rendered, err := renderMarkdown(stripFrontmatter(string(data)))
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	updated := ""
	info, statErr := os.Stat(skillPath)
	if statErr == nil {
		updated = info.ModTime().UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, DetailResponse{
		Rel:       sk.Rel,
		Content:   string(data),
		HTML:      rendered,
		Bytes:     len(data),
		UpdatedAt: updated,
	})
}

func (s *Server) handleDiff(w http.ResponseWriter, r *http.Request) {
	changePath := r.URL.Query().Get("path")
	if changePath == "" {
		writeError(w, http.StatusBadRequest, "缺少文件路径")
		return
	}
	var diff string
	var err error
	if r.URL.Path == "/api/skill/upstream-diff" {
		s.mu.Lock()
		defer s.mu.Unlock()
		q := r.URL.Query()
		diff, err = core.PreviewUpstreamFileDiff(r.Context(), s.hub, q.Get("rel"), q.Get("targetSha"), changePath)
	} else {
		st, scanErr := core.Scan(s.hub, s.targets)
		if scanErr != nil {
			failOperation(w, scanErr)
			return
		}
		i := slices.IndexFunc(st.Changes, func(c core.FileChange) bool { return c.Path == changePath })
		if i < 0 {
			writeError(w, http.StatusNotFound, "这个文件已不在未提交变更中")
			return
		}
		diff, err = core.FileDiff(st.Hub, st.Changes[i])
	}
	if err != nil {
		failOperation(w, err)
		return
	}
	writeJSON(w, http.StatusOK, DiffResponse{Path: changePath, Diff: diff})
}

func (s *Server) handleScope(w http.ResponseWriter, _ *http.Request) {
	scope, err := core.CommitScope(s.hub)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Scope []ChangeView `json:"scope"`
	}{Scope: changeViews(scope)})
}

func findSkill(st *core.State, rel string) (core.Skill, bool) {
	for _, sk := range st.Skills {
		if sk.Rel == rel {
			return sk, true
		}
	}
	return core.Skill{}, false
}

// stripFrontmatter hides the YAML preamble that the inspector already shows
// as metadata. An unterminated block is left untouched.
func stripFrontmatter(content string) string {
	lines := strings.SplitAfter(content, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return content
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return strings.Join(lines[i+1:], "")
		}
	}
	return content
}

func renderMarkdown(content string) (string, error) {
	var buf bytes.Buffer
	if err := markdownRenderer.Convert([]byte(content), &buf); err != nil {
		return "", fmt.Errorf("render SKILL.md: %w", err)
	}
	return buf.String(), nil
}
