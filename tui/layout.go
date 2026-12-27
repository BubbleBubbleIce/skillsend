package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const splitWidth = 100

func (m Model) screenSize() (int, int) {
	w, h := m.width, m.height
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	return w, h
}

func (m Model) narrow() bool {
	w, _ := m.screenSize()
	return w < splitWidth
}

func (m Model) tooSmall() bool {
	w, h := m.screenSize()
	return w < 30 || h < 8
}

func (m *Model) sizeInputs() {
	w, _ := m.screenSize()
	for _, input := range []*textinput.Model{&m.filter, &m.commitInput, &m.cloneInput, &m.upstreamInput} {
		position := input.Position()
		input.Width = maxInt(1, w-ansi.StringWidth(input.Prompt)-1)
		// Recalculate Bubbles' horizontal viewport while retaining the cursor.
		input.CursorEnd()
		input.SetCursor(position)
	}
}

func (m Model) renderHeader() string {
	w, _ := m.screenSize()
	title := titleStyle.Render("⚔ SKILLBERTH")
	if m.busy && !m.refreshing {
		title += " " + behindStyle.Render("…")
	}
	pathWidth := w - lipgloss.Width(title) - 2
	if pathWidth > 0 {
		title += "  " + hubPathStyle.Render(truncate(m.hub, pathWidth))
	}
	tabs := []string{"1 Skills", "2 Targets", "3 Hub"}
	var rendered []string
	for i, tab := range tabs {
		style := tabStyle
		if i == m.tab {
			style = activeTabStyle
		}
		rendered = append(rendered, style.Padding(0).Render(tab))
	}
	return title + "\n" + strings.Join(rendered, " · ")
}

// Inputs and confirmations own reserved rows; list length cannot hide them.
func (m Model) renderFooter() string {
	w, h := m.screenSize()
	status := statusStyle.Render("● " + m.status)
	if m.filterSummaryVisible && (!m.busy || m.refreshing) {
		if summary := m.filterSummary(); summary != "" {
			status = statusStyle.Render(summary)
		}
	}
	if m.errMsg != "" {
		status = errStyle.Render("✗ " + m.errMsg)
	}
	status = truncate(status, w)
	if m.review != nil && m.diff == nil && !m.busy {
		return m.reviewFooter(w)
	}
	if m.confirm != nil {
		question := clipLines(ansi.Wrap("⚠ "+m.confirm.title, w, ""), h-4, w)
		return conflictStyle.Render(question) + "\n" + selectedStyle.Render("y/enter: yes") + "  " + footerStyle.Render("n/esc: no")
	}
	var input *textinput.Model
	switch {
	case m.filtering:
		input = &m.filter
	case m.commitActive:
		input = &m.commitInput
	case m.cloneActive:
		input = &m.cloneInput
	case m.upstreamActive:
		input = &m.upstreamInput
	}
	if input != nil {
		hint := "enter: confirm · esc: cancel"
		if m.upstreamActive {
			hint = "tab: Source/Ref/Path · enter: save · esc: cancel"
		}
		if m.commitActive {
			hint = "enter: commit all · esc: cancel · PgUp/Dn: scope"
		}
		return status + "\n" + input.View() + "\n" + footerStyle.Render(truncate(hint, w))
	}
	hint := ""
	switch m.tab {
	case tabSkills:
		hint = "space: toggle · h/l: target · E/X: group on/off · /: search · s/S: status · U: preview · D: delete"
	case tabTargets:
		hint = "/: search · s/S: status · a/A: adopt/group · x: remove"
	case tabHub:
		hint = "enter: diff · c: commit · u/p: pull/push · f: check · g: clone"
	}
	if m.help || m.reportActive || m.diff != nil {
		hint = "PgUp/Dn: page · ↑/↓: line"
	}
	global := "? help · t flavor · q quit"
	if m.narrow() && m.tab != tabHub && !m.help {
		if m.showDetail {
			global = "esc list · ? help · q quit"
		} else {
			global = "enter detail · ? help · q quit"
		}
	}
	if position := m.readingPosition(); position != "" {
		global = "PgUp/Dn " + position + " · ? help · q quit"
		if m.narrow() && m.showDetail && m.tab != tabHub {
			global = "esc list · " + global
		}
	}
	if m.help || m.reportActive || m.diff != nil {
		global = "esc: close · " + m.readingPosition() + " · q quit"
	} else if m.updateReport != nil {
		global = "v: results · " + global
	}
	if m.busy && !m.refreshing {
		hint = "working · operation keys disabled"
		global = "q / ctrl+c: quit"
		if m.cancelUpdate != nil {
			global = "esc: cancel · " + global
		}
	}
	return status + "\n" + footerStyle.Render(truncate(hint, w)) + "\n" + footerStyle.Render(truncate(global, w))
}

func (m Model) bodyHeight() int {
	_, h := m.screenSize()
	return maxInt(0, h-3-lipgloss.Height(m.renderFooter()))
}

// fitColumn includes padding and borders in its width budget.
func fitColumn(block string, width int) string {
	return lipgloss.NewStyle().Width(width).Render(clipLines(block, lipgloss.Height(block), width))
}

func padCells(s string, width int) string {
	s = truncate(s, width)
	return s + strings.Repeat(" ", maxInt(0, width-ansi.StringWidth(s)))
}
