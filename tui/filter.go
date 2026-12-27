package tui

import (
	"fmt"
	"strings"

	"github.com/BubbleBubbleIce/skillsend/core"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type skillStatus int

const (
	skillsAll skillStatus = iota
	skillsEnabled
	skillsDisabled
	skillsModified
)

var skillStatusNames = [...]string{"All", "Enabled", "Disabled", "Modified"}

type targetStatus int

const (
	targetsAll targetStatus = iota
	targetsHubLinks
	targetsExternalLinks
	targetsExternalDirs
	targetsBroken
	targetsNameConflicts
)

var targetStatusNames = [...]string{"All", "Hub links", "External links", "External dirs", "Broken", "Name conflicts"}

// orderedMatch allows skipped characters only in short name fields.
func orderedMatch(name, word string) bool {
	remaining := []rune(strings.ToLower(word))
	if len(remaining) == 0 {
		return true
	}
	i := 0
	for _, r := range strings.ToLower(name) {
		if r == remaining[i] {
			i++
			if i == len(remaining) {
				return true
			}
		}
	}
	return false
}

func matchesQuery(query string, names, fields []string) bool {
	for _, word := range strings.Fields(strings.ToLower(query)) {
		matched := false
		for _, name := range names {
			if orderedMatch(name, word) {
				matched = true
				break
			}
		}
		if !matched {
			for _, field := range fields {
				if strings.Contains(strings.ToLower(field), word) {
					matched = true
					break
				}
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func matchesSkillStatus(sk core.Skill, status skillStatus, target string) bool {
	switch status {
	case skillsEnabled:
		return sk.Enabled[target]
	case skillsDisabled:
		return !sk.Enabled[target]
	case skillsModified:
		return len(sk.Dirty) > 0
	default:
		return true
	}
}

func matchesTargetStatus(entry core.TargetEntry, status targetStatus) bool {
	switch status {
	case targetsHubLinks:
		return entry.Kind == core.KindHubLink
	case targetsExternalLinks:
		return entry.Kind == core.KindForeignLink
	case targetsExternalDirs:
		return entry.Kind == core.KindForeignDir
	case targetsBroken:
		return entry.Kind == core.KindBroken
	case targetsNameConflicts:
		return entry.Conflicts
	default:
		return true
	}
}

func (m *Model) filtered() []core.Skill {
	var out []core.Skill
	target := ""
	if m.focusTarget < len(m.targets) {
		target = m.targets[m.focusTarget]
	}
	for _, sk := range m.state.Skills {
		if matchesSkillStatus(sk, m.skillStatus, target) && matchesQuery(m.filterText,
			[]string{sk.Name, sk.Label}, []string{sk.Description, sk.Rel, sk.Upstream.Source, sk.Source}) {
			out = append(out, sk)
		}
	}
	return out
}

func (m *Model) filteredEntries() []flatEntry {
	// Metadata is joined by Rel, not by a potentially different link name.
	skills := make(map[string]core.Skill, len(m.state.Skills))
	for _, sk := range m.state.Skills {
		skills[sk.Rel] = sk
	}
	var out []flatEntry
	for _, fe := range m.flatEntries() {
		if !matchesTargetStatus(fe.entry, m.targetStatus) {
			continue
		}
		names := []string{fe.entry.Name}
		fields := []string{core.TargetName(fe.target), fe.entry.Resolved, fe.entry.HubSkill, fe.entry.Source}
		if fe.entry.Kind == core.KindHubLink {
			if sk, ok := skills[fe.entry.HubSkill]; ok {
				names = append(names, sk.Name, sk.Label)
				fields = append(fields, sk.Description)
			}
		}
		if matchesQuery(m.targetFilterText, names, fields) {
			out = append(out, fe)
		}
	}
	return out
}

type selection struct {
	skill, target, entry string
}

func (m *Model) selection() selection {
	var selected selection
	if skills := m.filtered(); m.cursor >= 0 && m.cursor < len(skills) {
		selected.skill = skills[m.cursor].Rel
	}
	if entries := m.filteredEntries(); m.tcursor >= 0 && m.tcursor < len(entries) {
		selected.target, selected.entry = entries[m.tcursor].target, entries[m.tcursor].entry.Name
	}
	return selected
}

func (m *Model) restoreSelection(selected selection) {
	for i, sk := range m.filtered() {
		if sk.Rel == selected.skill {
			m.cursor = i
			break
		}
	}
	for i, fe := range m.filteredEntries() {
		if fe.target == selected.target && fe.entry.Name == selected.entry {
			m.tcursor = i
			break
		}
	}
	m.clampCursor()
	m.clampTargetCursor()
	next := m.selection()
	if (m.tab == tabSkills && next.skill != selected.skill) ||
		(m.tab == tabTargets && (next.target != selected.target || next.entry != selected.entry)) {
		m.resetDetailScroll()
	}
	if (m.tab == tabSkills && next.skill == "") || (m.tab == tabTargets && next.target == "") {
		m.showDetail = false
	}
}

func (m *Model) currentQuery() *string {
	if m.tab == tabTargets {
		return &m.targetFilterText
	}
	return &m.filterText
}

func (m *Model) resumeFilterSummary() {
	if m.tab == tabHub {
		return
	}
	m.filterSummaryVisible = true
	m.errMsg = ""
}

func (m Model) updateListFilter(key string) (Model, bool) {
	if m.tab == tabHub {
		return m, false
	}
	if key != "s" && key != "S" && key != "ctrl+l" && key != "esc" {
		return m, false
	}
	if m.narrow() && m.showDetail && (key == "ctrl+l" || key == "esc") {
		return m, false
	}
	selected := m.selection()
	switch key {
	case "s", "S":
		m.showDetail = false
		delta := 1
		if key == "S" {
			delta = -1
		}
		if m.tab == tabSkills {
			m.skillStatus = skillStatus((int(m.skillStatus) + delta + len(skillStatusNames)) % len(skillStatusNames))
		} else {
			m.targetStatus = targetStatus((int(m.targetStatus) + delta + len(targetStatusNames)) % len(targetStatusNames))
		}
	case "ctrl+l":
		*m.currentQuery() = ""
		if m.tab == tabSkills {
			m.skillStatus = skillsAll
		} else {
			m.targetStatus = targetsAll
		}
	case "esc":
		*m.currentQuery() = ""
	}
	m.restoreSelection(selected)
	m.resumeFilterSummary()
	return m, true
}

func (m *Model) filterSummary() string {
	switch m.tab {
	case tabSkills:
		if strings.TrimSpace(m.filterText) == "" && m.skillStatus == skillsAll {
			return ""
		}
		status := skillStatusNames[m.skillStatus]
		if (m.skillStatus == skillsEnabled || m.skillStatus == skillsDisabled) && m.focusTarget < len(m.targets) {
			status += " " + core.TargetName(m.targets[m.focusTarget])
		}
		if m.skillStatus == skillsModified && !m.state.RepoOK {
			status += " · Hub Git 状态不可用"
		}
		return querySummary(len(m.filtered()), len(m.state.Skills), status, m.filterText)
	case tabTargets:
		if strings.TrimSpace(m.targetFilterText) == "" && m.targetStatus == targetsAll {
			return ""
		}
		return querySummary(len(m.filteredEntries()), len(m.flatEntries()), targetStatusNames[m.targetStatus], m.targetFilterText)
	}
	return ""
}

func querySummary(count, total int, status, query string) string {
	summary := fmt.Sprintf("%d/%d · %s", count, total, status)
	if strings.TrimSpace(query) != "" {
		summary += " · /" + query
	}
	return summary
}

func (m *Model) skillEmptyText() string {
	if m.skillStatus == skillsModified && !m.state.RepoOK {
		return "Hub Git 状态不可用"
	}
	if len(m.state.Skills) == 0 {
		return "no skills in Hub"
	}
	return "没有匹配项，Ctrl+L 清除筛选"
}

func (m *Model) targetEmptyText() string {
	if len(m.flatEntries()) == 0 {
		return "(empty)"
	}
	return "没有匹配项，Ctrl+L 清除筛选"
}

func (m Model) startFilter() (tea.Model, tea.Cmd) {
	m.showDetail = false
	m.filtering = true
	m.filterBefore = *m.currentQuery()
	m.filter.SetValue(m.filterBefore)
	m.filter.CursorEnd()
	m.filter.Placeholder = "filter skills…"
	if m.tab == tabTargets {
		m.filter.Placeholder = "filter targets…"
	}
	m.filter.Focus()
	m.resumeFilterSummary()
	return m, textinput.Blink
}
