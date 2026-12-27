package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// View renders the whole panel: header (title + tabs + hub path), the active
// view, and the footer (status / error / busy indicator), plus any modal.
func (m Model) View() string {
	m = m.themedInputs()
	w, h := m.screenSize()
	if m.tooSmall() {
		return clipLines("SKILLBERTH\nResize to at least 30×8\nq: quit", h, w)
	}
	m.syncReadingViews()
	var body string
	if m.help {
		body = m.helpViewport.View()
	} else if (m.review != nil && m.diff == nil) || m.reportActive {
		body = m.reportViewport.View()
	} else if m.diff != nil {
		body = m.diffViewport.View()
	} else {
		switch m.tab {
		case tabSkills:
			body = m.viewSkills()
		case tabTargets:
			body = m.viewTargets()
		case tabHub:
			body = m.hubViewport.View()
		}
	}
	bodyH := m.bodyHeight()
	body = clipLines(body, bodyH, w)
	footer := m.renderFooter()
	if bodyH == 0 {
		return clipLines(m.renderHeader()+"\n\n"+footer, h, w)
	}
	body += strings.Repeat("\n", maxInt(0, bodyH-lipgloss.Height(body)))
	return clipLines(m.renderHeader()+"\n\n"+body+"\n"+footer, h, w)
}

// renderHelp builds the scrollable help overlay; Esc closes it.
func (m Model) renderHelp() string {
	var b strings.Builder
	b.WriteString(colHeaderStyle.Render("HELP") + "  " + footerStyle.Render("esc to close") + "\n\n")

	rows := [][2]string{
		{"1/2/3 · tab", "switch view (Skills / Targets / Hub)"},
		{"j/k · ↑/↓", "select files / entries; scroll diff / help / results"},
		{"PgUp/PgDn", "scroll detail / Hub / diff / commit scope / help / results"},
		{"home/end", "first / last page"},
		{"v", "open last update results (esc closes)"},
		{"enter · esc", "open detail / return to list (narrow screen)"},
		{"enter (Hub)", "open selected file diff; esc returns to file list"},
		{"space", "Skills: toggle link · Targets: disable link"},
		{"h/l", "move focused target (Skills)"},
		{"E / X", "enable / disable entire source group on focused target"},
		{"/", "search Skills / Targets (enter confirm, esc cancel edit)"},
		{"s / S", "next / previous status (Skills / Targets)"},
		{"esc", "clear list query; narrow detail returns to list first"},
		{"ctrl+l", "clear list query and status (Skills / Targets)"},
		{"o", "open skill in $EDITOR (Skills)"},
		{"e", "edit upstream metadata (Skills)"},
		{"U", "preview selected Skill · j/k select · d diff · enter update"},
		{"esc", "cancel upstream operation or return from diff"},
		{"D", "review and delete selected Hub Skill"},
		{"u", "Skills: update all · Hub: pull"},
		{"a", "adopt foreign dir (Targets)"},
		{"A", "adopt visible source group (Targets)"},
		{"x", "remove foreign/broken link (Targets)"},
		{"c", "review all commit files, enter message, then enter to commit (Hub)"},
		{"p", "push (Hub)"},
		{"f", "staleness check (Hub)"},
		{"g", "clone GitHub skill repo into Hub"},
		{"r", "rescan"},
		{"t", "cycle color theme"},
		{"q / ctrl+c", "quit"},
	}
	for _, l := range rows {
		b.WriteString(selectedStyle.Render(fmt.Sprintf("%-16s", l[0])) + footerStyle.Render(l[1]) + "\n")
	}
	return b.String()
}

// clipLines cuts a multi-line block to at most n lines and width w.
func clipLines(block string, n, width int) string {
	if n < 1 || width < 1 {
		return ""
	}
	lines := strings.Split(strings.TrimRight(block, "\n"), "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	for i, l := range lines {
		lines[i] = truncate(l, width)
	}
	return strings.Join(lines, "\n")
}
