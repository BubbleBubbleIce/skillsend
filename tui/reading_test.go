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

func TestReadingShowsFullSkillAndResetsOnSelectionChange(t *testing.T) {
	hub, _, m := tuiEnv(t)
	body := strings.Repeat("资料库中的较长一行说明，需要在半屏中自动换行。\n", 70) + "LAST_SKILL_LINE\n"
	if err := os.WriteFile(filepath.Join(hub, "grilling", "SKILL.md"), []byte("# grilling\n"+body), 0644); err != nil {
		t.Fatal(err)
	}
	m = resized(t, m, 60, 24)
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if strings.Contains(m.View(), "LAST_SKILL_LINE") {
		t.Fatal("last line should initially be below the viewport")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
	if m.detailViewport.YOffset == 0 || m.cursor != 0 {
		t.Fatal("page down should scroll detail without moving selection")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	if !strings.Contains(m.View(), "LAST_SKILL_LINE") {
		t.Fatal("full Skill body is not reachable")
	}
	for _, size := range [][2]int{{30, 8}, {60, 24}, {120, 30}} {
		m = resized(t, m, size[0], size[1])
		assertFits(t, m, size[0], size[1])
	}
	m, _ = key(t, m, "j")
	m, _ = key(t, m, "k")
	if strings.Contains(m.View(), "LAST_SKILL_LINE") {
		t.Fatal("changing selection should reset detail scroll")
	}
}

func TestHubAndHelpLastLinesAreReachable(t *testing.T) {
	_, _, m := tuiEnv(t)
	for i := 0; i < 100; i++ {
		m.state.DirtyAll = append(m.state.DirtyAll, fmt.Sprintf("file-%03d", i))
		m.state.Changes = append(m.state.Changes, core.FileChange{Status: " M", Path: fmt.Sprintf("file-%03d", i)})
	}
	m.staleness = []core.Staleness{{Name: "LAST_STALENESS", UpToDate: true}}
	m = resized(t, m, 60, 12)
	m, _ = key(t, m, "3")
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	if !strings.Contains(m.View(), "LAST_STALENESS") {
		t.Fatal("Hub staleness result was clipped")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyPgUp})
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyHome})
	if !strings.Contains(m.View(), "HUB") {
		t.Fatal("home did not return to Hub top")
	}
	m, _ = key(t, m, "?")
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	if !strings.Contains(m.View(), "ctrl+c") || !m.help {
		t.Fatal("last help command is not reachable")
	}
	m, cmd := key(t, m, "u")
	if cmd != nil || m.busy || !m.help {
		t.Fatal("help key leaked into a Hub operation")
	}
	assertFits(t, m, 60, 12)
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.help || m.tab != tabHub {
		t.Fatal("escape should restore Hub")
	}
}

func TestUpdateReportCanBeReadAndClosed(t *testing.T) {
	_, _, m := tuiEnv(t)
	report := &updateReport{updated: 4, current: 6, skipped: 1, failed: 1}
	for i := 0; i < 70; i++ {
		report.lines = append(report.lines, fmt.Sprintf("skill-%02d: failed — %s", i, strings.Repeat("error detail ", 10)))
	}
	report.lines = append(report.lines, "LAST_REPORT_LINE")
	m = apply(t, m, opResultMsg{report: report, status: report.summary(), err: fmt.Errorf("partial failure")})
	m = resized(t, m, 60, 24)
	if !strings.Contains(m.View(), "failed 1") {
		t.Fatal("error hid the summary")
	}
	m, _ = key(t, m, "v")
	if !strings.Contains(m.View(), "UPDATE RESULTS") {
		t.Fatal("v did not open the update report")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	if !strings.Contains(m.View(), "LAST_REPORT_LINE") {
		t.Fatal("full errors are not reachable")
	}
	m, cmd := key(t, m, "u")
	if cmd != nil || m.busy {
		t.Fatal("report reading started an update")
	}
	m = apply(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.reportActive || m.updateReport != report {
		t.Fatal("closing report lost its contents")
	}
	m = apply(t, m, opResultMsg{state: m.state})
	m, _ = key(t, m, "v")
	if !m.reportActive {
		t.Fatal("rescan lost the report")
	}
}
