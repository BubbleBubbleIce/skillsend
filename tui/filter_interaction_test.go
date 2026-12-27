package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BubbleBubbleIce/skillsend/core"
	tea "github.com/charmbracelet/bubbletea"
)

func TestSearchEditingAndPageIsolation(t *testing.T) {
	_, _, m := tuiEnv(t)
	m.filterText = "tdd"
	m.skillStatus = skillsDisabled
	m, _ = key(t, m, "/")
	if m.filter.Value() != "tdd" {
		t.Fatal("reopening search lost query")
	}
	for _, input := range []string{"s", "q", "1", "2", "3"} {
		m, _ = key(t, m, input)
		if m.busy || m.tab != tabSkills || m.skillStatus != skillsDisabled {
			t.Fatal("input leaked to list commands")
		}
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.filterText != "tdd" || m.filtering {
		t.Fatal("Esc did not restore previous query")
	}
	m, _ = key(t, m, "/")
	m.filter.SetValue("")
	m, _ = key(t, m, "grl")
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.showDetail || m.filterText != "grl" || m.filtering {
		t.Fatal("Enter must only confirm query")
	}
	m, _ = key(t, m, "2")
	m, _ = key(t, m, "/")
	m, _ = key(t, m, ".claude")
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = key(t, m, "S")
	if m.targetStatus != targetsNameConflicts {
		t.Fatal("reverse status wrap failed")
	}
	m, _ = key(t, m, "1")
	if m.filterText != "grl" || m.skillStatus != skillsDisabled {
		t.Fatal("Skills filter lost on tab switch")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.filterText != "" || m.skillStatus != skillsDisabled {
		t.Fatal("list Esc must preserve status")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyCtrlL})
	if m.skillStatus != skillsAll {
		t.Fatal("Ctrl+L did not reset status")
	}
	m, _ = key(t, m, "2")
	if m.targetFilterText != ".claude" || m.targetStatus != targetsNameConflicts {
		t.Fatal("Targets filter lost")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyCtrlL})
	if m.targetFilterText != "" || m.targetStatus != targetsAll {
		t.Fatal("Targets Ctrl+L did not reset")
	}
	m, _ = key(t, m, "3")
	m, _ = key(t, m, "/")
	m, _ = key(t, m, "s")
	if m.filtering || m.targetStatus != targetsAll || m.skillStatus != skillsAll {
		t.Fatal("Hub gained filtering")
	}
}

func TestFilterSelectionAndTargetFocus(t *testing.T) {
	_, targets, m := tuiEnv(t)
	m.state.Skills[0].Enabled = map[string]bool{targets[0]: true}
	m.state.Skills[1].Enabled = map[string]bool{targets[1]: true}
	m.cursor = 1
	m, _ = key(t, m, "/")
	m, _ = key(t, m, "t")
	if m.selection().skill != "tdd" || m.cursor != 1 {
		t.Fatal("search did not retain visible selected identity")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m, _ = key(t, m, "s")
	if m.selection().skill != "grilling" {
		t.Fatal("Enabled must use first target")
	}
	m, _ = key(t, m, "l")
	if m.selection().skill != "tdd" {
		t.Fatal("focus change did not re-filter")
	}
	m, _ = key(t, m, "h")
	if m.selection().skill != "grilling" {
		t.Fatal("reverse focus did not re-filter")
	}
}

func TestFilteredTargetToggleUsesDisplayedRow(t *testing.T) {
	hub, targets, m := tuiEnv(t)
	targets = []string{filepath.Join(filepath.Dir(hub), ".agents", "skills"), filepath.Join(filepath.Dir(hub), ".claude", "skills")}
	for _, target := range targets {
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m.targets = targets
	for _, target := range targets {
		if err := core.Enable(hub, target, "tdd"); err != nil {
			t.Fatal(err)
		}
	}
	state, err := core.Scan(hub, targets)
	if err != nil {
		t.Fatal(err)
	}
	m.replaceState(state)
	m.tab = tabTargets
	// Both entries have the same name; the filtered index 0 belongs to Claude.
	m.targetFilterText = ".claude tdd"
	m.tcursor = 0
	selected := m.selection()
	m.targetStatus = targetsHubLinks
	m.restoreSelection(selected)
	m, cmd := key(t, m, " ")
	if cmd == nil {
		t.Fatal("missing disable command")
	}
	m = apply(t, m, cmd())
	if m.errMsg != "" {
		t.Fatal(m.errMsg)
	}
	if _, err := os.Lstat(filepath.Join(targets[0], "tdd")); err != nil {
		t.Fatal("disabled wrong target")
	}
	if _, err := os.Lstat(filepath.Join(targets[1], "tdd")); !os.IsNotExist(err) {
		t.Fatal("displayed second target was not disabled")
	}
	if m.targetFilterText != ".claude tdd" || m.targetStatus != targetsHubLinks || m.tcursor != 0 {
		t.Fatal("rescan lost conditions or nearby selection")
	}
	if strings.Contains(m.renderFooter(), "0/1") {
		t.Fatal("summary hid operation feedback")
	}
	m, _ = key(t, m, "j")
	if !strings.Contains(m.renderFooter(), "0/1 · Hub links") {
		t.Fatal("navigation did not restore summary")
	}
}

func TestFilteredRemovalConfirmationKeepsCapturedTarget(t *testing.T) {
	hub, targets, m := tuiEnv(t)
	// Search skips the first entry; a filtered index must never address the raw list.
	for _, target := range targets {
		for _, name := range []string{"aaa", "dead"} {
			if err := os.Symlink("/missing", filepath.Join(target, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	st, err := core.Scan(hub, targets)
	if err != nil {
		t.Fatal(err)
	}
	m.replaceState(st)
	m.tab = tabTargets
	m.targetFilterText = "dead"
	m.targetStatus = targetsBroken
	m.tcursor = 1
	m, cmd := key(t, m, "x")
	if cmd != nil || m.confirm == nil {
		t.Fatal("missing confirmation")
	}
	// Watcher reorders the list while confirmation is open.
	changed := *st
	changed.Targets = []core.Target{st.Targets[1], st.Targets[0]}
	m = apply(t, m, opResultMsg{state: &changed})
	m, cmd = key(t, m, "y")
	if cmd == nil {
		t.Fatal("missing confirmed command")
	}
	m = apply(t, m, cmd())
	if m.errMsg != "" {
		t.Fatal(m.errMsg)
	}
	for _, path := range []string{filepath.Join(targets[0], "dead"), filepath.Join(targets[0], "aaa"), filepath.Join(targets[1], "aaa")} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatalf("wrong item removed: %s", path)
		}
	}
	if _, err := os.Lstat(filepath.Join(targets[1], "dead")); !os.IsNotExist(err) {
		t.Fatal("captured link survived")
	}
}

func TestEmptyResultsCloseDetailAndBlockActions(t *testing.T) {
	_, _, base := tuiEnv(t)
	for _, tab := range []int{tabSkills, tabTargets} {
		m := base
		m.tab = tab
		m.showDetail = true
		if tab == tabTargets {
			m.state.Targets[0].Entries = []core.TargetEntry{{Name: "outside", Kind: core.KindForeignDir}}
		}
		m, _ = key(t, m, "/")
		m, _ = key(t, m, "no-match")
		m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		if m.showDetail || !strings.Contains(m.View(), "没有匹配项") {
			t.Fatal("empty result retained detail or wrong empty message")
		}
		for _, action := range []string{" ", "o", "e", "a", "x"} {
			next, cmd := key(t, m, action)
			if cmd != nil || next.busy || next.confirm != nil || next.upstreamActive {
				t.Fatalf("empty result allowed %q", action)
			}
		}
	}
	base.state.RepoOK = false
	base.skillStatus = skillsModified
	if !strings.Contains(base.View(), "Hub Git 状态不可用") {
		t.Fatal("Git failure presented as no modifications")
	}
}

func TestWatcherPreservesSearchEditAndFilteredSelection(t *testing.T) {
	_, _, m := tuiEnv(t)
	m.cursor = 1
	m.filterText = "t"
	m, _ = key(t, m, "/")
	m, _ = key(t, m, "dd")
	st := *m.state
	st.Skills = append([]core.Skill{{Name: "alpha", Rel: "alpha", Label: "alpha"}}, st.Skills...)
	m = apply(t, m, opResultMsg{state: &st})
	if m.filter.Value() != "tdd" || m.filterText != "tdd" || m.selection().skill != "tdd" {
		t.Fatal("refresh changed editing query or identity")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.filterText != "t" || m.selection().skill != "tdd" {
		t.Fatal("refresh lost cancel baseline or selected identity")
	}
	m.showDetail = true
	st.Skills = st.Skills[:1]
	m = apply(t, m, opResultMsg{state: &st})
	if m.showDetail || m.cursor != 0 {
		t.Fatal("watcher removal did not close empty detail")
	}
}

func TestToggleLeavesEnabledAndDisabledResults(t *testing.T) {
	_, _, m := tuiEnv(t)
	m.skillStatus = skillsDisabled
	m.filterText = "tdd"
	m.clampCursor()
	m, cmd := key(t, m, " ")
	if cmd == nil {
		t.Fatal("no enable command")
	}
	m = apply(t, m, cmd())
	if len(m.filtered()) != 0 || m.skillStatus != skillsDisabled || m.filterText != "tdd" {
		t.Fatal("enabled item should leave Disabled results")
	}
	m, _ = key(t, m, "S")
	if len(m.filtered()) != 1 || m.skillStatus != skillsEnabled {
		t.Fatal("Enabled should show newly enabled item")
	}
	m, cmd = key(t, m, " ")
	m = apply(t, m, cmd())
	if len(m.filtered()) != 0 || m.skillStatus != skillsEnabled {
		t.Fatal("disabled item should leave Enabled results")
	}
}

func TestSearchLayoutsAndNarrowControls(t *testing.T) {
	for _, size := range [][2]int{{30, 8}, {60, 20}, {100, 24}, {140, 40}} {
		for _, tab := range []int{tabSkills, tabTargets} {
			t.Run(fmt.Sprintf("%dx%d/%d", size[0], size[1], tab), func(t *testing.T) {
				_, _, m := tuiEnv(t)
				m = resized(t, m, size[0], size[1])
				m.tab = tab
				m.showDetail = true
				m, _ = key(t, m, "s")
				if m.showDetail {
					t.Fatal("status must return to list")
				}
				*m.currentQuery() = strings.Repeat("完整中文查询", 20)
				m, _ = key(t, m, "/")
				if m.showDetail || m.filter.Value() != *m.currentQuery() {
					t.Fatal("search did not retain complete query")
				}
				assertFits(t, m, size[0], size[1])
				if !strings.Contains(m.View(), "esc: cancel") {
					t.Fatal("search input controls clipped")
				}
				m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
				assertFits(t, m, size[0], size[1])
				m = apply(t, m, tea.KeyMsg{Type: tea.KeyCtrlL})
				assertFits(t, m, size[0], size[1])
			})
		}
	}
}

func TestNarrowEscAndCtrlLDoNotClearFromDetail(t *testing.T) {
	_, _, m := tuiEnv(t)
	m = resized(t, m, 60, 20)
	m.filterText = "tdd"
	m.skillStatus = skillsDisabled
	m.clampCursor()
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyCtrlL})
	if !m.showDetail || m.filterText != "tdd" || m.skillStatus != skillsDisabled {
		t.Fatal("Ctrl+L cleared from detail")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.showDetail || m.filterText != "tdd" {
		t.Fatal("detail Esc must only return to list")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.filterText != "" || m.skillStatus != skillsDisabled {
		t.Fatal("list Esc must only clear query")
	}
}

func TestStatusCyclesAndSummaryPriority(t *testing.T) {
	_, _, m := tuiEnv(t)
	for i := 1; i <= len(skillStatusNames); i++ {
		m, _ = key(t, m, "s")
		if int(m.skillStatus) != i%len(skillStatusNames) {
			t.Fatal("wrong Skills cycle")
		}
	}
	m, _ = key(t, m, "2")
	for i := 1; i <= len(targetStatusNames); i++ {
		m, _ = key(t, m, "s")
		if int(m.targetStatus) != i%len(targetStatusNames) {
			t.Fatal("wrong Targets cycle")
		}
	}
	m, _ = key(t, m, "1")
	m.filterText = "tdd"
	m.clampCursor()
	m = apply(t, m, opResultMsg{err: fmt.Errorf("operation failed")})
	if !strings.Contains(m.renderFooter(), "operation failed") {
		t.Fatal("filter hid error")
	}
	m, _ = key(t, m, "j")
	if !strings.Contains(m.renderFooter(), "1/2 · All · /tdd") || m.errMsg != "" {
		t.Fatal("navigation failed to restore summary")
	}
	m = resized(t, m, 30, 8)
	m.skillStatus = skillsEnabled
	m.targets = []string{"/home/.agents/skills", "/home/.claude/skills"}
	m.filterText = strings.Repeat("query", 20)
	if !strings.Contains(m.renderFooter(), "0/2 · Enabled .agents") {
		t.Fatal("narrow summary clipped Target before query")
	}
}

func TestFilterChangesResetReadingOnlyWhenIdentityChanges(t *testing.T) {
	_, _, m := tuiEnv(t)
	m.cursor = 1
	m.detailViewport.SetContent(strings.Repeat("line\n", 100))
	m.detailViewport.SetYOffset(10)
	m, _ = key(t, m, "/")
	m, _ = key(t, m, "tdd")
	if m.cursor != 0 || m.detailViewport.YOffset != 10 {
		t.Fatal("visible identity moved index but lost scroll")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.cursor != 1 || m.detailViewport.YOffset != 10 {
		t.Fatal("cancel lost selected identity or scroll")
	}
	m, _ = key(t, m, "/")
	m, _ = key(t, m, "grilling")
	if m.selection().skill != "grilling" || m.detailViewport.YOffset != 0 {
		t.Fatal("new identity did not reset detail scroll")
	}
}

func TestSearchDoesNotReadSkillBody(t *testing.T) {
	_, _, m := tuiEnv(t)
	m, _ = key(t, m, "/")
	m, _ = key(t, m, "tdd")
	if strings.Contains(m.renderSkillDetail(), "# tdd") {
		t.Fatal("search preview read SKILL.md body")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(m.renderSkillDetail(), "# tdd") {
		t.Fatal("confirmed search did not restore body")
	}
}

func TestHubNavigationKeepsOperationFeedback(t *testing.T) {
	_, _, m := tuiEnv(t)
	m.tab = tabHub
	m = apply(t, m, opResultMsg{err: fmt.Errorf("pull failed")})
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
	if m.errMsg != "pull failed" {
		t.Fatal("list filtering changed Hub feedback behavior")
	}
}
