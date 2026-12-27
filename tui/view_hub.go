package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/BubbleBubbleIce/skillsend/core"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type hubDiff struct {
	change core.FileChange
	text   string
}

func (m *Model) moveFileCursor(key string, cursor *int, count int) bool {
	switch key {
	case "j", "down":
		*cursor++
	case "k", "up":
		*cursor--
	default:
		return false
	}
	*cursor = max(0, min(*cursor, count-1))
	m.keepSelectionVisible()
	return true
}

func (m Model) updateHub(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.moveFileCursor(msg.String(), &m.hcursor, len(m.state.Changes)) {
		return m, nil
	}
	switch msg.String() {
	case "u":
		hub, targets := m.hub, m.targets
		m.busy = true
		return m, func() tea.Msg {
			err := core.PullFF(hub)
			st, serr := core.Scan(hub, targets)
			return opResultMsg{status: "hub pull finished", err: firstErr(err, serr), state: st}
		}
	case "p":
		hub, targets := m.hub, m.targets
		m.busy = true
		return m, func() tea.Msg {
			err := core.Push(hub)
			st, serr := core.Scan(hub, targets)
			return opResultMsg{status: "hub push finished", err: firstErr(err, serr), state: st}
		}
	case "c":
		if len(m.state.DirtyAll) == 0 {
			m.status = "nothing to commit"
			return m, nil
		}
		m.commitActive = true
		m.commitInput.SetValue("")
		m.commitInput.Focus()
		m.commitScope = nil
		m.hubViewport.GotoTop()
		m.busy = true
		hub := m.hub
		return m, func() tea.Msg {
			scope, err := core.CommitScope(hub)
			status := "review all files below, then enter a commit message"
			if err != nil || len(scope) == 0 {
				status = "nothing to commit"
			}
			return opResultMsg{scope: &scope, status: status, err: err}
		}
	case "g":
		m.cloneActive = true
		m.cloneInput.SetValue("")
		m.cloneInput.Focus()
		return m, textinput.Blink
	case "f":
		hub, targets := m.hub, m.targets
		ctx := m.startCancellable()
		m.status = "checking upstreams…"
		return m, func() tea.Msg {
			manifest, err := core.LoadManifest(hub)
			if err != nil {
				return opResultMsg{err: err}
			}
			stale, err := core.CheckStalenessCtx(ctx, hub, manifest)
			st, serr := core.Scan(hub, targets)
			msg := opResultMsg{status: "staleness check finished", err: firstErr(err, serr), state: st}
			msg.staleness = stale
			return msg
		}
	}
	return m, nil
}

func (m Model) openDiff() (tea.Model, tea.Cmd) {
	var ctx context.Context
	var change core.FileChange
	if m.review != nil {
		ctx = m.startCancellable()
		change = m.review.preview.ChangedFiles[m.review.fileCursor]
	} else {
		if len(m.state.Changes) == 0 {
			return m, nil
		}
		change = m.state.Changes[m.hcursor]
		m.busy = true
	}
	return m, func() tea.Msg {
		var out string
		var err error
		if r := m.review; r != nil {
			out, err = core.PreviewUpstreamFileDiff(ctx, m.hub, r.skill.Rel, r.preview.TargetSha, change.Path)
		} else {
			out, err = core.FileDiff(m.hub, change)
		}
		if err != nil {
			return opResultMsg{err: err}
		}
		return opResultMsg{diff: &hubDiff{change: change, text: out}}
	}
}

func (m *Model) keepSelectionVisible() {
	m.syncReadingViews()
	w, _ := m.screenSize()
	v := m.readingViewport()
	var content string
	if m.review != nil {
		content = m.review.text()
	} else {
		content = m.renderHub()
	}
	lines := strings.Split(ansi.Wrap(content, w, ""), "\n")
	for row, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(ansi.Strip(line)), "› ") {
			if row < v.YOffset {
				v.SetYOffset(row)
			} else if row >= v.YOffset+v.Height {
				v.SetYOffset(row - v.Height + 1)
			}
			return
		}
	}
}

func (m Model) renderDiff() string {
	var b strings.Builder
	b.WriteString(colHeaderStyle.Render("DIFF") + "  " + changeLabel(m.diff.change) + "\n")
	label := "Commit preview: HEAD → working tree"
	if m.review != nil {
		label = "Upstream preview: local → " + core.ShortSha(m.review.preview.TargetSha)
	}
	b.WriteString(footerStyle.Render(label+" · esc: back") + "\n\n")
	for _, line := range strings.Split(m.diff.text, "\n") {
		switch {
		case strings.HasPrefix(line, "+"):
			line = onStyle.Render(line)
		case strings.HasPrefix(line, "-"):
			line = brokenStyle.Render(line)
		case strings.HasPrefix(line, "@@"):
			line = behindStyle.Render(line)
		case strings.HasPrefix(line, "diff ") || strings.HasPrefix(line, "index "):
			line = colHeaderStyle.Render(line)
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

func changeLabel(change core.FileChange) string {
	path := change.Path
	if change.OldPath != "" {
		path = change.OldPath + " → " + path
	}
	return change.Status + " " + path
}

func (m Model) commitCmd(message string) tea.Cmd {
	hub, targets, reviewed := m.hub, m.targets, slices.Clone(m.commitScope)
	return func() tea.Msg {
		scope, err := core.CommitScope(hub)
		if err != nil {
			return opResultMsg{err: err}
		}
		if !slices.Equal(scope, reviewed) {
			return opResultMsg{scope: &scope, status: "commit scope changed — review the updated list and press enter again"}
		}
		did, err := core.CommitAll(hub, message)
		st, serr := core.Scan(hub, targets)
		status := "nothing to commit"
		if did {
			status = "committed: " + message
		}
		return opResultMsg{status: status, err: firstErr(err, serr), state: st, commitDone: err == nil}
	}
}

func (m Model) updateCloneInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.cloneActive = false
		m.cloneInput.Blur()
		return m, nil
	case "enter":
		source := strings.TrimSpace(m.cloneInput.Value())
		m.cloneActive = false
		m.cloneInput.Blur()
		if source == "" {
			m.status = "clone cancelled (empty URL)"
			return m, nil
		}
		hub, targets := m.hub, m.targets
		m.busy = true
		return m, func() tea.Msg {
			names, err := core.CloneIntoHub(hub, source)
			if err != nil {
				return opResultMsg{err: err}
			}
			st, serr := core.Scan(hub, targets)
			return opResultMsg{
				status: "cloned: " + strings.Join(names, ", "),
				err:    serr,
				state:  st,
			}
		}
	}
	var cmd tea.Cmd
	m.cloneInput, cmd = m.cloneInput.Update(msg)
	return m, cmd
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

func (m Model) renderHub() string {
	var b strings.Builder
	b.WriteString(colHeaderStyle.Render("HUB") + " " + m.hub + "\n")
	if !m.state.RepoOK {
		b.WriteString("\n" + errStyle.Render("hub is not a git repository — update/push/commit unavailable") + "\n")
	}
	changes := m.state.Changes
	heading := "Uncommitted changes"
	if m.commitActive {
		changes = m.commitScope
		heading = "Commit scope — all changes (git add -A)"
	}
	b.WriteString("\n" + colHeaderStyle.Render(heading) + fmt.Sprintf(" (%d files)\n", len(changes)))
	if m.commitActive {
		b.WriteString(footerStyle.Render("A added · M modified · D deleted · T type changed") + "\n")
		if m.busy && m.commitScope == nil {
			b.WriteString("  Loading commit scope…\n")
			return b.String()
		}
	} else {
		b.WriteString(footerStyle.Render("j/k: select · enter: diff · status: index / working tree") + "\n")
	}
	for i, change := range changes {
		line := "  " + changeLabel(change)
		if !m.commitActive && i == m.hcursor {
			line = selectedStyle.Render("› " + changeLabel(change))
		}
		b.WriteString(line + "\n")
	}
	if len(changes) == 0 {
		b.WriteString("  " + statusStyle.Render("clean") + "\n")
	}

	if len(m.staleness) > 0 && !m.commitActive {
		b.WriteString("\n" + colHeaderStyle.Render("Upstream staleness (f)") + "\n")
		for _, st := range m.staleness {
			line := "  " + st.Name + ": "
			switch {
			case st.Err != nil:
				line += errStyle.Render("error: " + st.Err.Error())
			case st.Diverged && !st.UpToDate:
				line += conflictStyle.Render(fmt.Sprintf("behind %d, local changes — update will skip", st.Behind))
			case st.UpToDate:
				line += statusStyle.Render("up to date")
			default:
				if st.Behind < 0 {
					line += colHeaderStyle.Render("behind unknown — press u")
				} else {
					line += behindStyle.Render(fmt.Sprintf("behind %d commit(s) — press u", st.Behind))
				}
			}
			b.WriteString(line + "\n")
		}
	}

	return lipgloss.NewStyle().PaddingLeft(1).Render(b.String())
}
