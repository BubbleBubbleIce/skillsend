package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func gitHubEnv(t *testing.T) (string, []string, Model) {
	t.Helper()
	hub, targets, m := tuiEnv(t)
	updateTestGit(t, hub, "init", "-b", "main")
	updateTestGit(t, hub, "config", "user.name", "test")
	updateTestGit(t, hub, "config", "user.email", "test@example.com")
	updateTestGit(t, hub, "add", "-A")
	updateTestGit(t, hub, "commit", "-m", "base")
	m.tab = tabHub
	return hub, targets, m
}

func hubWrite(t *testing.T, hub, path, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(hub, path), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestHubFileSelectionDiffAndRescan(t *testing.T) {
	hub, targets, m := gitHubEnv(t)
	for i := 0; i < 35; i++ {
		hubWrite(t, hub, fmt.Sprintf("file-%02d.txt", i), strings.Repeat("a long added line needing to wrap on a narrow screen\n", 40)+"LAST_DIFF_LINE\n")
	}
	m = apply(t, m, refreshCmd(hub, targets)())
	m = resized(t, m, 60, 12)
	for i := 0; i < 34; i++ {
		m, _ = key(t, m, "j")
	}
	if m.hcursor != 34 || !strings.Contains(m.View(), "› ?? file-34.txt") {
		t.Fatalf("selection not visible: %s", m.View())
	}
	offset := m.hubViewport.YOffset
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("Enter did not load diff")
	}
	m = apply(t, m, cmd())
	if m.diff == nil || !strings.Contains(m.View(), "DIFF") {
		t.Fatal("diff did not open")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	if !strings.Contains(m.View(), "LAST_DIFF_LINE") {
		t.Fatal("last diff line not reachable")
	}
	m, cmd = key(t, m, "c")
	if cmd != nil || m.commitActive {
		t.Fatal("diff key leaked into commit")
	}
	for _, size := range [][2]int{{30, 8}, {60, 12}, {120, 30}} {
		m = resized(t, m, size[0], size[1])
		assertFits(t, m, size[0], size[1])
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.diff != nil || m.hcursor != 34 || m.hubViewport.YOffset != offset {
		t.Fatal("diff close did not restore selection and scroll")
	}
	hubWrite(t, hub, "aaa.txt", "new first file\n")
	m = apply(t, m, refreshCmd(hub, targets)())
	if m.state.Changes[m.hcursor].Path != "file-34.txt" {
		t.Fatal("rescan lost selected file identity")
	}
}

func TestHubCommitReviewsAllFilesAndChangedScope(t *testing.T) {
	hub, targets, m := gitHubEnv(t)
	for i := 0; i < 30; i++ {
		hubWrite(t, hub, fmt.Sprintf("file-%02d.txt", i), "added\n")
	}
	hubWrite(t, hub, "grilling/SKILL.md", "modified\n")
	if err := os.Remove(filepath.Join(hub, "tdd/SKILL.md")); err != nil {
		t.Fatal(err)
	}
	m = apply(t, m, refreshCmd(hub, targets)())
	m = resized(t, m, 80, 12)
	head := updateTestGit(t, hub, "rev-parse", "HEAD")
	m, cmd := key(t, m, "c")
	if cmd == nil || !m.commitActive {
		t.Fatal("c did not prepare scope")
	}
	m = apply(t, m, cmd())
	if len(m.commitScope) != 32 || !strings.Contains(m.View(), "Commit scope") {
		t.Fatalf("scope not shown: %s", m.View())
	}
	if updateTestGit(t, hub, "diff", "--cached") != "" {
		t.Fatal("opening scope staged files")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	if !strings.Contains(m.View(), "D tdd/SKILL.md") || !strings.Contains(m.View(), "commit message") {
		t.Fatalf("scope or input clipped: %s", m.View())
	}
	m, _ = key(t, m, "review changes")
	hubWrite(t, hub, "late.txt", "late addition\n")
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	m = apply(t, m, cmd())
	if !m.commitActive || len(m.commitScope) != 33 || !strings.Contains(m.status, "scope changed") {
		t.Fatal("changed scope was not returned for review")
	}
	if updateTestGit(t, hub, "rev-parse", "HEAD") != head {
		t.Fatal("committed before reviewing changed scope")
	}
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	m = apply(t, m, cmd())
	if m.commitActive || len(m.state.Changes) != 0 || !strings.Contains(m.status, "committed: review changes") {
		t.Fatalf("commit failed: %s", m.View())
	}
	if got := strings.TrimSpace(updateTestGit(t, hub, "show", "--format=", "--name-only", "HEAD")); len(strings.Split(got, "\n")) != 33 {
		t.Fatalf("wrong committed file count: %s", got)
	}
}

func TestHubCommitCancelKeepsIndexAndEmptyMessageDoesNotCommit(t *testing.T) {
	hub, targets, m := gitHubEnv(t)
	hubWrite(t, hub, "grilling/SKILL.md", "staged version\n")
	updateTestGit(t, hub, "add", "grilling/SKILL.md")
	hubWrite(t, hub, "grilling/SKILL.md", "final version\n")
	before := updateTestGit(t, hub, "diff", "--cached")
	m = apply(t, m, refreshCmd(hub, targets)())
	m, cmd := key(t, m, "c")
	m = apply(t, m, cmd())
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if cmd != nil || !m.commitActive || !strings.Contains(m.status, "enter a commit message") {
		t.Fatal("empty message changed scope")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.commitActive || updateTestGit(t, hub, "diff", "--cached") != before {
		t.Fatal("cancel changed the index")
	}
}
