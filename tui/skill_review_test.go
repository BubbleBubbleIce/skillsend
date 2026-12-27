package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BubbleBubbleIce/skillsend/core"
	tea "github.com/charmbracelet/bubbletea"
)

func reviewAction(t *testing.T, m Model, k string) Model {
	t.Helper()
	m, cmd := key(t, m, k)
	if cmd == nil || !m.busy {
		t.Fatal("operation did not start", k)
	}
	if _, other := key(t, m, " "); other != nil {
		t.Fatal("busy accepted toggle")
	}
	return apply(t, m, cmd())
}

func TestDeleteReview(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	hub, targets, m := tuiEnv(t)
	if err := core.Enable(hub, targets[0], "grilling"); err != nil {
		t.Fatal(err)
	}
	m = reviewAction(t, m, "D")
	if !strings.Contains(m.review.text(), "agents-skills") || !strings.Contains(m.View(), "Remove link") || !strings.Contains(m.View(), "WARNING") {
		t.Fatal(m.View())
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if _, err := os.Stat(filepath.Join(targets[0], "grilling")); err != nil {
		t.Fatal(err)
	}
	m = reviewAction(t, m, "D")
	m, _ = key(t, m, "wrong")
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.errMsg == "" || m.review == nil {
		t.Fatal("wrong name allowed")
	}
	m.upstreamInput.SetValue("grilling")
	m = reviewAction(t, m, "enter")
	if m.errMsg != "" || len(m.filtered()) != 1 || m.cursor != 0 {
		t.Fatal(m.View())
	}
	updateTestGit(t, hub, "init", "-b", "main")
	updateTestGit(t, hub, "add", "-A")
	updateTestGit(t, hub, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "init")
	m = reviewAction(t, m, "D")
	m = reviewAction(t, m, "y")
	if len(m.filtered()) != 0 || m.cursor != 0 {
		t.Fatal(m.View())
	}
}

func TestEditAndForceReview(t *testing.T) {
	hub, _, m := tuiEnv(t)
	remote := t.TempDir()
	old := core.CacheRootOverride
	core.CacheRootOverride = t.TempDir()
	t.Cleanup(func() { core.CacheRootOverride = old })
	if err := os.Mkdir(filepath.Join(remote, "part"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remote, "part", "SKILL.md"), []byte("remote"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remote, "part", "other"), []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	updateTestGit(t, remote, "init", "-b", "main")
	updateTestGit(t, remote, "add", "-A")
	updateTestGit(t, remote, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-m", "init")
	m, _ = key(t, m, "e")
	m.upstreamInput.SetValue(remote)
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if _, err := os.Stat(filepath.Join(hub, "skillsend.toml")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	m, _ = key(t, m, "e")
	m.upstreamInput.SetValue(remote)
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyTab})
	m.upstreamInput.SetValue("main")
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyTab})
	m.upstreamInput.SetValue("part")
	m = reviewAction(t, m, "enter")
	m = reviewAction(t, m, "U")
	if m.review == nil || !m.review.preview.Diverged {
		t.Fatal(m.View())
	}
	for _, k := range []string{"j", "j"} {
		m, _ = key(t, m, k)
	}
	if m.review.fileCursor != 1 {
		t.Fatal(m.review.fileCursor)
	}
	m = reviewAction(t, m, "d")
	if m.diff == nil || !strings.Contains(m.View(), "+new") || !strings.Contains(m.View(), "Upstream preview") {
		t.Fatal(m.View())
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.review == nil || m.review.fileCursor != 1 || m.diff != nil {
		t.Fatal("lost preview position")
	}
	for _, k := range []string{"k", "k"} {
		m, _ = key(t, m, k)
	}
	if m.review.fileCursor != 0 {
		t.Fatal(m.review.fileCursor)
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.review != nil {
		t.Fatal("review still active")
	}
	m = reviewAction(t, m, "U")
	m, _ = key(t, m, "F")
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m = reviewAction(t, m, "U")
	if !m.review.preview.Diverged {
		t.Fatal("cancel overwrote files")
	}
	m, _ = key(t, m, "F")
	m = reviewAction(t, m, "y")
	if m.errMsg != "" || m.filtered()[0].Upstream.Synced == "" {
		t.Fatal(m.View())
	}
}

func TestCancelUpstreamOperations(t *testing.T) {
	hub, _, base := tuiEnv(t)
	if err := core.SetUpstream(hub, "grilling", "grilling", core.UpstreamInput{Source: "unused"}); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"u", "U", "f", "enter"} {
		t.Run(k, func(t *testing.T) {
			m := base
			if k == "f" {
				m.tab = tabHub
			}
			if k == "enter" {
				m.review = &skillReview{skill: m.filtered()[0]}
			}
			m, cmd := key(t, m, k)
			if m.cancelUpdate == nil || cmd == nil {
				t.Fatal("no cancellable command")
			}
			m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
			if m.status != "cancelling…" {
				t.Fatal(m.status)
			}
			for cmd != nil {
				next, nextCmd := m.Update(cmd())
				m, cmd = next.(Model), nextCmd
			}
			if m.busy || m.cancelUpdate != nil || m.errMsg != "" || m.status != "cancelled" {
				t.Fatal(m.View())
			}
		})
	}
}
