package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/BubbleBubbleIce/skillsend/core"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// flatEntry is one row of the targets view: a target directory entry with its
// owning target index.
type flatEntry struct {
	targetIdx int
	target    string
	entry     core.TargetEntry
}

func (m *Model) flatEntries() []flatEntry {
	var out []flatEntry
	for ti, t := range m.state.Targets {
		for _, e := range t.Entries {
			out = append(out, flatEntry{targetIdx: ti, target: t.Path, entry: e})
		}
	}
	return out
}

func (m *Model) clampTargetCursor() {
	n := len(m.filteredEntries())
	if n == 0 {
		m.tcursor = 0
		return
	}
	if m.tcursor >= n {
		m.tcursor = n - 1
	}
	if m.tcursor < 0 {
		m.tcursor = 0
	}
}

func (m Model) updateTargets(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	previousCursor := m.tcursor
	entries := m.filteredEntries()
	switch msg.String() {
	case "/":
		return m.startFilter()
	case "j", "down":
		m.resumeFilterSummary()
		m.tcursor++
		m.clampTargetCursor()
	case "k", "up":
		m.resumeFilterSummary()
		m.tcursor--
		m.clampTargetCursor()
	case " ":
		if len(entries) == 0 {
			return m, nil
		}
		fe := entries[m.tcursor]
		if fe.entry.Kind != core.KindHubLink {
			return m, nil
		}
		hub, targets := m.hub, m.targets
		leaf := fe.entry.Name
		target := fe.target
		m.busy = true
		return m, func() tea.Msg {
			err := core.Disable(hub, target, leaf)
			if err != nil {
				return opResultMsg{err: err}
			}
			st, serr := core.Scan(hub, targets)
			return opResultMsg{status: "disabled " + leaf + " in " + filepath.Base(target), err: serr, state: st}
		}
	case "A":
		if len(entries) == 0 {
			return m, nil
		}
		fe := entries[m.tcursor]
		source := fe.entry.Source
		if source == "" {
			return m, nil
		}
		var names []string
		for _, item := range entries {
			if item.target == fe.target && item.entry.Source == source && item.entry.Kind == core.KindForeignDir && !item.entry.Conflicts {
				names = append(names, item.entry.Name)
			}
		}
		if len(names) == 0 {
			return m, nil
		}
		hub, targets := m.hub, m.targets
		m.confirm = &confirmRequest{
			title: fmt.Sprintf("Move %d visible skills from %s into Hub and link back? Stops on error. Nested .git removed. %s", len(names), source, strings.Join(names, ", ")),
			run: func(*Model) tea.Cmd {
				return func() tea.Msg {
					err := core.AdoptGroup(hub, fe.target, source, names)
					st, scanErr := core.Scan(hub, targets)
					if err != nil {
						return opResultMsg{err: err, state: st}
					}
					return opResultMsg{status: fmt.Sprintf("adopted %d skills", len(names)), state: st, err: scanErr}
				}
			},
		}
		return m, nil
	case "a": // adopt foreign dir
		if len(entries) == 0 {
			return m, nil
		}
		fe := entries[m.tcursor]
		if fe.entry.Kind != core.KindForeignDir || fe.entry.Conflicts {
			return m, nil
		}
		name := fe.entry.Name
		hub, targets := m.hub, m.targets
		m.confirm = &confirmRequest{
			title: fmt.Sprintf("Adopt %q into hub? (moves the directory, links it back in place)", name),
			run: func(mm *Model) tea.Cmd {
				return func() tea.Msg {
					manifest, err := core.LoadManifest(hub)
					if err != nil {
						return opResultMsg{err: err}
					}
					meta, err := core.Adopt(filepath.Join(fe.target, name), hub, manifest)
					if err != nil {
						return opResultMsg{err: err}
					}
					status := "adopted " + name
					if meta.Source != "" {
						status += " (upstream recorded)"
					}
					st, serr := core.Scan(hub, targets)
					return opResultMsg{status: status, err: serr, state: st}
				}
			},
		}
		return m, nil
	case "x": // remove foreign/broken link
		if len(entries) == 0 {
			return m, nil
		}
		fe := entries[m.tcursor]
		if fe.entry.Kind != core.KindForeignLink && fe.entry.Kind != core.KindBroken {
			return m, nil
		}
		leaf, target := fe.entry.Name, fe.target
		hub, targets := m.hub, m.targets
		m.confirm = &confirmRequest{
			title: fmt.Sprintf("Remove link %q from %s? (the link only — never a directory)", leaf, filepath.Base(target)),
			run: func(mm *Model) tea.Cmd {
				return func() tea.Msg {
					err := core.RemoveLink(target, leaf)
					if err != nil {
						return opResultMsg{err: err}
					}
					st, serr := core.Scan(hub, targets)
					return opResultMsg{status: "removed link " + leaf, err: serr, state: st}
				}
			},
		}
		return m, nil
	}
	if m.tcursor != previousCursor {
		m.resetDetailScroll()
	}
	return m, nil
}

func (m Model) viewTargets() string {
	w, _ := m.screenSize()
	if m.narrow() {
		if m.showDetail {
			return m.detailViewport.View()
		}
		return m.renderTargetList(w)
	}
	listW := w * 55 / 100
	return lipgloss.JoinHorizontal(lipgloss.Top, m.renderTargetList(listW), "  ", m.detailViewport.View())
}

func (m *Model) renderTargetList(width int) string {
	entries := m.filteredEntries()
	if len(entries) == 0 {
		return fitColumn(focusRingStyle.Render(colHeaderStyle.Render("TARGET ENTRIES")+"\n"+footerStyle.Render(m.targetEmptyText())+"\n"), width)
	}
	if m.tcursor >= len(entries) {
		m.tcursor = len(entries) - 1
	}
	if m.tcursor < 0 {
		m.tcursor = 0
	}

	// Build the full list as lines, recording which line each entry lands on
	// so the viewport can keep the cursor visible.
	var lines []string
	entryLine := make([]int, len(entries))
	for i := range entryLine {
		entryLine[i] = -1
	}
	lastTarget, lastSource := "", ""
	for i, fe := range entries {
		if fe.target != lastTarget {
			targetName := core.TargetName(fe.target)
			lines = append(lines,
				"",
				colHeaderStyle.Render("── "+targetName+" "+footerStyle.Render("("+filepath.Base(fe.target)+")")))
			lastTarget = fe.target
			lastSource = ""
		}
		if fe.entry.Source != lastSource {
			lastSource = fe.entry.Source
			label := strings.TrimSuffix(strings.TrimPrefix(lastSource, "https://github.com/"), ".git")
			if label == "" {
				label = "Other entries"
			}
			lines = append(lines, colHeaderStyle.Render("  "+label))
		}
		cursor := "  "
		if i == m.tcursor {
			cursor = selectedStyle.Render("❯ ")
		}
		glyph := glyphFor(fe.entry.Kind)
		nameW := maxInt(1, width-2-4)
		if fe.entry.Conflicts {
			nameW = maxInt(1, nameW-11)
		}
		name := cursor + glyph + " " + padCells(fe.entry.Name, nameW)
		if fe.entry.Conflicts {
			name += " " + conflictStyle.Render("⚠ conflict")
		}
		entryLine[i] = len(lines)
		lines = append(lines, name)
	}

	// The fixed header and scrolling rows share the reserved body height.
	scrollH := m.bodyHeight() - 1
	if scrollH < 1 {
		scrollH = 1
	}
	start := 0
	if cur := entryLine[m.tcursor]; cur >= scrollH {
		start = cur - scrollH + 1
	}
	end := start + scrollH
	if end > len(lines) {
		end = len(lines)
	}

	var b strings.Builder
	b.WriteString(colHeaderStyle.Render("TARGET ENTRIES") + "\n")
	for _, l := range lines[start:end] {
		b.WriteString(l + "\n")
	}
	return fitColumn(focusRingStyle.Render(b.String()), width)
}

func glyphFor(k core.EntryKind) string {
	switch k {
	case core.KindHubLink:
		return onStyle.Render("●")
	case core.KindForeignLink:
		return foreignStyle.Render("◌")
	case core.KindBroken:
		return brokenStyle.Render("✕")
	case core.KindForeignDir:
		return foreignStyle.Render("▣")
	}
	return "?"
}

func (m *Model) renderTargetDetail() string {
	entries := m.filteredEntries()
	if len(entries) == 0 {
		return detailKeyStyle.Render(m.targetEmptyText())
	}
	fe := entries[m.tcursor]
	var b strings.Builder
	kv := func(k, v string) {
		b.WriteString(detailKeyStyle.Render(fmt.Sprintf("%-10s", k)) + v + "\n")
	}
	b.WriteString(selectedStyle.Render(fe.entry.Name) + "\n\n")
	kv("kind", fe.entry.Kind.String())
	kv("target", fe.target)
	if fe.entry.Kind == core.KindHubLink {
		kv("skill", fe.entry.HubSkill)
		kv("resolves", fe.entry.Resolved)
		kv("action", onStyle.Render("space: disable"))
	} else if fe.entry.Kind == core.KindForeignLink {
		kv("resolves", fe.entry.Resolved)
		kv("action", foreignStyle.Render("x: remove link (confirm)"))
	} else if fe.entry.Kind == core.KindBroken {
		kv("action", brokenStyle.Render("x: remove dead link (confirm)"))
	} else if fe.entry.Kind == core.KindForeignDir {
		if fe.entry.Source != "" {
			kv("source", fe.entry.Source)
			kv("group", foreignStyle.Render("A: adopt visible group (confirm)"))
		}
		if fe.entry.Conflicts {
			kv("note", conflictStyle.Render("name collides with a hub skill"))
		}
		kv("action", foreignStyle.Render("a: adopt into hub (confirm)"))
	}
	b.WriteString("\n" + footerStyle.Render("a: adopt · x: remove link · space: disable hub link"))
	return b.String()
}
