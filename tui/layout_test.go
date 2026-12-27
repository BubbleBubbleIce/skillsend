package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BubbleBubbleIce/skillsend/core"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func resized(t *testing.T, m Model, width, height int) Model {
	t.Helper()
	return apply(t, m, tea.WindowSizeMsg{Width: width, Height: height})
}

func assertFits(t *testing.T, m Model, width, height int) {
	t.Helper()
	view := m.View()
	lines := strings.Split(view, "\n")
	if len(lines) > height {
		t.Fatalf("view has %d rows, terminal has %d", len(lines), height)
	}
	for i, line := range lines {
		if cells := ansi.StringWidth(line); cells > width {
			t.Fatalf("row %d has %d columns, terminal has %d: %q", i, cells, width, ansi.Strip(line))
		}
	}
}

func TestLayoutFitsResizedTerminals(t *testing.T) {
	_, targets, base := tuiEnv(t)
	state := *base.state
	state.Hub += "/" + strings.Repeat("很长的路径", 20)
	state.Skills = nil
	state.Targets = []core.Target{{Path: targets[0]}}
	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("s%02d_资料库技能", i)
		state.Skills = append(state.Skills, core.Skill{Name: name, Rel: name, Label: name + strings.Repeat("中文", 20), Description: strings.Repeat("描述", 40), Upstream: core.Upstream{Source: "https://github.com/" + strings.Repeat("upstream", 20)}})
		state.Targets[0].Entries = append(state.Targets[0].Entries, core.TargetEntry{Name: name, Kind: core.KindForeignLink, Resolved: strings.Repeat("/long/path", 20)})
		state.DirtyAll = append(state.DirtyAll, " M "+name+"/SKILL.md")
		state.Changes = append(state.Changes, core.FileChange{Status: " M", Path: name + "/SKILL.md"})
	}
	for _, size := range [][2]int{{30, 8}, {40, 12}, {60, 24}, {80, 24}, {99, 24}, {100, 30}, {140, 40}} {
		for tab := tabSkills; tab <= tabHub; tab++ {
			t.Run(fmt.Sprintf("%dx%d/tab%d", size[0], size[1], tab), func(t *testing.T) {
				m := resized(t, New(&state, targets), size[0], size[1])
				m.tab, m.cursor, m.tcursor = tab, 39, 39
				assertFits(t, m, size[0], size[1])
				if tab != tabHub {
					if size[1] >= 12 && !strings.Contains(m.View(), "s39") {
						t.Fatal("selected row was clipped")
					}
					m.showDetail = true
					assertFits(t, m, size[0], size[1])
				}
				for _, pressed := range map[int][]string{tabSkills: {"/", "e"}, tabTargets: {"x"}, tabHub: {"c", "g"}}[tab] {
					inputModel := m
					inputModel, _ = key(t, inputModel, pressed)
					assertFits(t, inputModel, size[0], size[1])
				}
			})
		}
	}
}

func TestInputsRemainVisibleWithLongLists(t *testing.T) {
	_, targets, base := tuiEnv(t)
	state := *base.state
	for i := 0; i < 40; i++ {
		state.Skills = append(state.Skills, core.Skill{Name: fmt.Sprintf("s%02d", i), Rel: fmt.Sprintf("s%02d", i), Label: fmt.Sprintf("s%02d", i)})
		state.DirtyAll = append(state.DirtyAll, fmt.Sprintf(" M s%02d/SKILL.md", i))
		state.Changes = append(state.Changes, core.FileChange{Status: " M", Path: fmt.Sprintf("s%02d/SKILL.md", i)})
	}
	for _, tc := range []struct {
		tab       int
		key, want string
	}{{tabSkills, "/", "filter skills"}, {tabSkills, "e", "empty to clear"}, {tabHub, "c", "commit message"}, {tabHub, "g", "git clone"}} {
		t.Run(tc.key, func(t *testing.T) {
			m := resized(t, New(&state, targets), 60, 24)
			m.tab = tc.tab
			m, _ = key(t, m, tc.key)
			if !strings.Contains(m.View(), tc.want) {
				t.Fatalf("input %q is hidden", tc.want)
			}
			if !strings.Contains(m.View(), "esc: cancel") {
				t.Fatal("input controls are hidden")
			}
			assertFits(t, m, 60, 24)
		})
	}
}

func TestNarrowDetailNavigation(t *testing.T) {
	_, _, m := tuiEnv(t)
	m = resized(t, m, 60, 24)
	if strings.Contains(m.View(), "Stress-test plans.") {
		t.Fatal("narrow list should not include detail")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(m.View(), "Stress-test plans.") {
		t.Fatal("enter did not open detail")
	}
	m = resized(t, m, 120, 30)
	if !strings.Contains(m.View(), "SKILL") || !strings.Contains(m.View(), "Stress-test plans.") {
		t.Fatal("wide screen should show both columns")
	}
	m = resized(t, m, 60, 24)
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.showDetail || strings.Contains(m.View(), "Stress-test plans.") {
		t.Fatal("escape did not return to list")
	}
	m, _ = key(t, m, "2")
	m, _ = key(t, m, "3")
	if m.showDetail {
		t.Fatal("tab switching should return to the list")
	}
}

func TestInputResizePreservesValueAndVisibleCursor(t *testing.T) {
	_, _, m := tuiEnv(t)
	m, _ = key(t, m, "e")
	value := "https://github.com/" + strings.Repeat("repository", 12) + "/END"
	m.upstreamInput.SetValue(value)
	m.upstreamInput.CursorEnd()
	for _, width := range []int{100, 60, 30, 120} {
		position := m.upstreamInput.Position()
		m = resized(t, m, width, 24)
		if m.upstreamInput.Value() != value || m.upstreamInput.Position() != position {
			t.Fatal("resize changed the input or cursor position")
		}
		if cells := ansi.StringWidth(m.upstreamInput.View()); cells > width {
			t.Fatalf("input viewport exceeds terminal: %d > %d", cells, width)
		}
		if !strings.Contains(m.View(), "/END") {
			t.Fatal("input cursor end was clipped")
		}
	}
	m.upstreamInput.SetCursor(20)
	m = resized(t, m, 30, 24)
	if m.upstreamInput.Position() != 20 || ansi.StringWidth(m.upstreamInput.View()) > 30 {
		t.Fatal("resizing with cursor in the middle broke the input viewport")
	}
}

func TestTooSmallWindowDoesNotPerformHiddenActions(t *testing.T) {
	_, _, m := tuiEnv(t)
	m = resized(t, m, 20, 6)
	m, cmd := key(t, m, " ")
	if cmd != nil || m.busy {
		t.Fatal("hidden toggle should not execute")
	}
	assertFits(t, m, 20, 6)
	m = resized(t, m, 60, 24)
	m, cmd = key(t, m, " ")
	if cmd == nil {
		t.Fatal("operation did not resume after enlarging the window")
	}
}

func TestRescanShrinksListBeforeToggle(t *testing.T) {
	hub, _, m := tuiEnv(t)
	m, _ = key(t, m, "j")
	if err := os.RemoveAll(filepath.Join(hub, "tdd")); err != nil {
		t.Fatal(err)
	}
	m, cmd := key(t, m, "r")
	m = apply(t, m, cmd())
	if m.cursor != 0 {
		t.Fatalf("cursor = %d after selected skill disappeared", m.cursor)
	}
	m, cmd = key(t, m, " ")
	if cmd == nil {
		t.Fatal("toggle did not start")
	}
	m = apply(t, m, cmd())
	if m.errMsg != "" {
		t.Fatalf("toggle failed: %s", m.errMsg)
	}
}

func TestRefreshKeepsSelectedIdentities(t *testing.T) {
	_, targets, m := tuiEnv(t)
	m.cursor = 1 // tdd
	m.state.Targets[0].Entries = []core.TargetEntry{{Name: "a"}, {Name: "b"}}
	m.tcursor = 1
	state := *m.state
	state.Skills = append([]core.Skill{{Name: "first", Rel: "first", Label: "first"}}, state.Skills...)
	state.Targets = []core.Target{{Path: targets[0], Entries: []core.TargetEntry{{Name: "0"}, {Name: "a"}, {Name: "b"}}}}
	m = apply(t, m, opResultMsg{state: &state})
	if m.filtered()[m.cursor].Name != "tdd" || m.flatEntries()[m.tcursor].entry.Name != "b" {
		t.Fatal("rescan changed selected identity")
	}
	shrunk := state
	shrunk.Targets = []core.Target{{Path: targets[0], Entries: []core.TargetEntry{{Name: "a", Kind: core.KindForeignLink}}}}
	m = apply(t, m, opResultMsg{state: &shrunk})
	m.tab = tabTargets
	m, _ = key(t, m, "x")
	if m.tcursor != 0 || m.confirm == nil {
		t.Fatal("removed target selection was not clamped before action")
	}
}

func TestRefreshCancelsEditWhenSelectedSkillDisappears(t *testing.T) {
	_, _, m := tuiEnv(t)
	m.cursor = 1
	m, _ = key(t, m, "e")
	state := *m.state
	state.Skills = state.Skills[:1]
	m = apply(t, m, opResultMsg{state: &state})
	if m.upstreamActive {
		t.Fatal("upstream edit would affect a different skill after removal")
	}
}
