package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/BubbleBubbleIce/skillsend/core"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func (m Model) updateFilter(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	selected := m.selection()
	switch msg.String() {
	case "esc":
		m.filtering = false
		m.filter.Blur()
		*m.currentQuery() = m.filterBefore
		m.filter.SetValue(m.filterBefore)
		m.restoreSelection(selected)
		m.resumeFilterSummary()
		return m, nil
	case "enter":
		m.filtering = false
		m.filter.Blur()
		m.resumeFilterSummary()
		return m, nil
	}
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	*m.currentQuery() = m.filter.Value()
	m.restoreSelection(selected)
	m.resumeFilterSummary()
	return m, cmd
}

func (m Model) updateConfirm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "n", "esc", "q":
		m.confirm = nil
		m.filterSummaryVisible = false
		m.status = "cancelled"
		return m, nil
	case "y", "enter":
		req := m.confirm
		m.confirm = nil
		m.busy = true
		return m, req.run(&m)
	}
	return m, nil
}

func (m Model) updateCommitInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "pgup", "pgdown", "home", "end":
		m.scrollReading(msg)
		return m, nil
	case "esc":
		m.commitActive = false
		m.commitInput.Blur()
		return m, nil
	case "enter":
		msgText := strings.TrimSpace(m.commitInput.Value())
		if msgText == "" {
			m.status = "enter a commit message, or esc to cancel"
			return m, nil
		}
		m.busy = true
		return m, m.commitCmd(msgText)
	}
	var cmd tea.Cmd
	m.commitInput, cmd = m.commitInput.Update(msg)
	return m, cmd
}

func (m Model) viewSkills() string {
	w, _ := m.screenSize()
	if m.narrow() {
		if m.showDetail {
			return m.detailViewport.View()
		}
		return m.renderSkillList(w)
	}
	listW := w * 45 / 100
	return lipgloss.JoinHorizontal(lipgloss.Top, m.renderSkillList(listW), "  ", m.detailViewport.View())
}

// stalenessByName indexes the last staleness check by skill name.
func (m *Model) stalenessByName() map[string]core.Staleness {
	out := map[string]core.Staleness{}
	for _, st := range m.staleness {
		out[st.Name] = st
	}
	return out
}

func (m *Model) renderSkillList(width int) string {
	skills := m.filtered()
	if len(skills) > 0 {
		if m.cursor >= len(skills) {
			m.cursor = len(skills) - 1
		}
		if m.cursor < 0 {
			m.cursor = 0
		}
	}
	stale := m.stalenessByName()

	// Budget display cells for cursor, target columns, and change badges.
	targetW := 8
	if width < 50 {
		targetW = 4
	}
	nameW := maxInt(1, width-2-2-targetW*len(m.targets)-5)
	var head strings.Builder
	head.WriteString("  " + colHeaderStyle.Render(padCells("SKILL", nameW)))
	for i, t := range m.targets {
		name := strings.TrimPrefix(core.TargetName(t), ".")
		name = ansi.Truncate(name, targetW-2, "")
		if m.focusTarget == i {
			head.WriteString(selectedStyle.Render(padCells("["+name+"]", targetW)))
		} else {
			head.WriteString(colHeaderStyle.Render(padCells(" "+name, targetW)))
		}
	}

	var lines []string
	cursorLine := 0
	for i, sk := range skills {
		if (i == 0 && sk.Source != "") || (i > 0 && skills[i-1].Source != sk.Source) {
			label := strings.TrimSuffix(strings.TrimPrefix(sk.Source, "https://github.com/"), ".git")
			if label == "" {
				label = "Other skills"
			} else {
				label += fmt.Sprintf(" (%d)", len(m.state.GroupRels(sk.Source)))
			}
			lines = append(lines, colHeaderStyle.Render(ansi.Truncate("── "+label, width-2, "…")))
		}
		if i == m.cursor {
			cursorLine = len(lines)
		}
		cursor := "  "
		if i == m.cursor {
			cursor = selectedStyle.Render("❯ ")
		}
		line := cursor + padCells(sk.Label, nameW)
		for _, t := range m.targets {
			if sk.Enabled[t] {
				line += onStyle.Render(padCells("●", targetW))
			} else {
				line += offStyle.Render(padCells("○", targetW))
			}
		}
		if len(sk.Dirty) > 0 {
			line += dirtyStyle.Render("⚠")
		}
		if st, ok := stale[sk.Name]; ok && !st.Diverged && st.Behind > 0 {
			line += " " + behindStyle.Render(fmt.Sprintf("↑%d", st.Behind))
		} else if sk.Upstream.Source != "" {
			line += " " + colHeaderStyle.Render("↑")
		}
		lines = append(lines, line)
	}

	// Keep the selected row visible within the space left by the footer.
	scrollH := m.bodyHeight() - 1
	if scrollH < 1 {
		scrollH = 1
	}
	start := 0
	if cursorLine >= scrollH {
		start = cursorLine - scrollH + 1
	}
	end := start + scrollH
	if end > len(lines) {
		end = len(lines)
	}

	var b strings.Builder
	b.WriteString(head.String() + "\n")
	for _, l := range lines[start:end] {
		b.WriteString(l + "\n")
	}
	if len(skills) == 0 {
		b.WriteString(footerStyle.Render(m.skillEmptyText()) + "\n")
	}
	return fitColumn(focusRingStyle.Render(b.String()), width)
}

func (m *Model) renderSkillDetail() string {
	skills := m.filtered()
	if len(skills) == 0 {
		return detailKeyStyle.Render(m.skillEmptyText())
	}
	sk := skills[m.cursor]
	var b strings.Builder
	kv := func(k, v string) {
		b.WriteString(detailKeyStyle.Render(fmt.Sprintf("%-12s", k)) + v + "\n")
	}
	b.WriteString(selectedStyle.Render(sk.Label) + "\n\n")
	kv("path", sk.Rel)
	if sk.Label != sk.Name {
		kv("dir", sk.Name)
	}
	if sk.Description != "" {
		kv("desc", sk.Description)
	}
	if sk.Upstream.Source != "" {
		kv("upstream", sk.Upstream.Source)
		if sk.Upstream.Ref != "" {
			kv("ref", sk.Upstream.Ref)
		}
		if sk.Upstream.Path != "" {
			kv("path", sk.Upstream.Path)
		}
		if sk.Upstream.Synced != "" {
			kv("synced", core.ShortSha(sk.Upstream.Synced))
		}
		if st, ok := m.stalenessByName()[sk.Name]; ok {
			switch {
			case st.Err != nil:
				kv("staleness", errStyle.Render("check failed"))
			case st.Diverged:
				kv("staleness", conflictStyle.Render("local changes — u will skip"))
			case st.UpToDate:
				kv("staleness", statusStyle.Render("up to date"))
			default:
				kv("staleness", behindStyle.Render(fmt.Sprintf("behind %d — press u", st.Behind)))
			}
		} else {
			kv("staleness", footerStyle.Render("press f in Hub view"))
		}
	} else {
		kv("upstream", "— (own skill)")
	}
	if len(sk.Dirty) > 0 {
		kv("dirty", dirtyStyle.Render(fmt.Sprintf("%d file(s) uncommitted", len(sk.Dirty))))
	}

	// Link states remain visible above the body preview.
	b.WriteString("\n")
	for i, t := range m.targets {
		state := offStyle.Render("○ disabled")
		if sk.Enabled[t] {
			state = onStyle.Render("● enabled")
		}
		marker := " "
		if m.focusTarget == i {
			marker = selectedStyle.Render("❯")
		}
		b.WriteString(fmt.Sprintf("%s %s %s\n", marker, core.TargetName(t), state))
	}
	for _, t := range m.targets {
		if core.TargetName(t) == ".agents" && sk.Enabled[t] && len(m.targets) >= 3 {
			b.WriteString(foreignStyle.Render("Codex and Antigravity also read Agents.") + "\n")
		}
	}
	// The viewport provides access to the entire SKILL.md body.
	if !m.filtering {
		if body := m.skillBody(sk); body != "" {
			b.WriteString("\n" + colHeaderStyle.Render("SKILL.md") + "\n")
			for _, l := range strings.Split(body, "\n") {
				b.WriteString("  " + footerStyle.Render(l) + "\n")
			}
		}
	}
	return b.String()
}

// skillBody reads the full body; the viewport handles its visible range.
func (m *Model) skillBody(sk core.Skill) string {
	_, _, body := core.ReadSkillMD(filepath.Join(m.hub, filepath.FromSlash(sk.Rel)))
	return body
}

func truncate(s string, n int) string {
	if n <= 0 {
		return ""
	}
	return ansi.Truncate(s, n, "…")
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
