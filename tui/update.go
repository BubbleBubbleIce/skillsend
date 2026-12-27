package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/BubbleBubbleIce/skillsend/core"
	tea "github.com/charmbracelet/bubbletea"
)

type updateReport struct {
	updated, current, skipped, failed int
	lines                             []string
}

func (r *updateReport) summary() string {
	return fmt.Sprintf("updated %d · current %d · skipped %d · failed %d", r.updated, r.current, r.skipped, r.failed)
}

func (r *updateReport) view() string {
	return colHeaderStyle.Render("UPDATE RESULTS") + "\n" + r.summary() + "\n\n" + strings.Join(r.lines, "\n\n")
}

// Bridge the shared synchronous progress callback to Bubble Tea messages.
type updateProgressMsg struct {
	status string
	next   tea.Cmd
}

func (m *Model) startCancellable() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelUpdate = cancel
	m.busy = true
	m.errMsg = ""
	return ctx
}

func (m *Model) clearCancel() {
	if m.cancelUpdate != nil {
		m.cancelUpdate()
		m.cancelUpdate = nil
	}
}

func (m Model) updateAll() (tea.Model, tea.Cmd) {
	ctx := m.startCancellable()
	m.status = "updating Hub…"
	m.reportActive = false
	events := make(chan tea.Msg)
	// Closing the progress channel publishes the final result, even after Esc.
	var final opResultMsg
	next := func() tea.Msg {
		msg, ok := <-events
		if !ok {
			return final
		}
		return msg
	}
	return m, func() tea.Msg {
		go func() {
			defer close(events)

			result, err := core.UpdateAll(ctx, m.hub, core.UpdateAllOptions{}, func(progress core.UpdateProgress) {
				select {
				case events <- updateProgressMsg{progress.Message, next}:
				case <-ctx.Done():
				}
			})
			c := result.Counts
			report := &updateReport{updated: c.Updated, current: c.Current, skipped: c.Skipped, failed: c.Failed}
			for _, line := range result.Lines {
				text := line.Message
				if line.Name != "" {
					text = line.Name + ": " + line.Status + " — " + text
				}
				report.lines = append(report.lines, text)
			}
			st, scanErr := core.Scan(m.hub, m.targets)
			if scanErr != nil {
				report.lines = append(report.lines, "Rescan Hub: "+scanErr.Error())
				err = scanErr
			}
			final = opResultMsg{state: st, err: err, status: result.Summary, report: report, staleness: []core.Staleness{}}
		}()
		return next()
	}
}
