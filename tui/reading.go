package tui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func setReadingContent(v *viewport.Model, content string, width, height int) {
	v.Width, v.Height = width, height
	v.SetContent(ansi.Wrap(content, width, ""))
	v.SetYOffset(v.YOffset)
}

func (m *Model) resetDetailScroll() {
	m.detailViewport.GotoTop()
	m.detailKey = ""
}

// View also calls this on its value copy, so external state/size changes are
// reflected immediately without resetting a saved scroll position.
func (m *Model) syncReadingViews() {
	w, _ := m.screenSize()
	h := m.bodyHeight()
	if h < 1 {
		return
	}
	switch {
	case m.review != nil && m.diff == nil:
		setReadingContent(&m.reportViewport, m.review.text(), w, h)
	case m.help:
		setReadingContent(&m.helpViewport, m.renderHelp(), w, h)
	case m.reportActive && m.updateReport != nil:
		setReadingContent(&m.reportViewport, m.updateReport.view(), w, h)
	case m.diff != nil:
		setReadingContent(&m.diffViewport, m.renderDiff(), w, h)
	case m.tab == tabHub:
		setReadingContent(&m.hubViewport, m.renderHub(), w, h)
	case m.tab == tabSkills || m.tab == tabTargets:
		if m.narrow() && !m.showDetail {
			return
		}
		detailWidth, key, content := w, "", ""
		if m.tab == tabSkills {
			if !m.narrow() {
				detailWidth = w - w*45/100 - 2
			}
			if skills := m.filtered(); len(skills) > 0 {
				key = "skill:" + skills[m.cursor].Rel
			}
			content = m.renderSkillDetail()
		} else {
			if !m.narrow() {
				detailWidth = w - w*55/100 - 2
			}
			if entries := m.filteredEntries(); len(entries) > 0 {
				key = "target:" + entries[m.tcursor].target + "/" + entries[m.tcursor].entry.Name
			}
			content = m.renderTargetDetail()
		}
		if key != m.detailKey {
			m.detailViewport.GotoTop()
			m.detailKey = key
		}
		setReadingContent(&m.detailViewport, content, detailWidth, h)
	}
}

func (m *Model) readingViewport() *viewport.Model {
	switch {
	case m.help:
		return &m.helpViewport
	case (m.review != nil && m.diff == nil) || m.reportActive:
		return &m.reportViewport
	case m.diff != nil:
		return &m.diffViewport
	case m.tab == tabHub:
		return &m.hubViewport
	case !m.narrow() || m.showDetail:
		return &m.detailViewport
	default:
		return nil
	}
}

func (m *Model) scrollReading(msg tea.KeyMsg) bool {
	v := m.readingViewport()
	if v == nil {
		return false
	}
	lineScroll := m.review != nil || m.help || m.reportActive || m.diff != nil
	switch msg.String() {
	case "pgup", "pgdown", "home", "end":
	case "j", "down", "k", "up":
		if !lineScroll {
			return false
		}
	default:
		return false
	}
	m.syncReadingViews()
	switch msg.String() {
	case "pgup":
		v.PageUp()
	case "pgdown":
		v.PageDown()
	case "home":
		v.GotoTop()
	case "end":
		v.GotoBottom()
	case "j", "down":
		v.ScrollDown(1)
	case "k", "up":
		v.ScrollUp(1)
	}
	return true
}

func (m *Model) readingPosition() string {
	v := m.readingViewport()
	if v == nil || v.TotalLineCount() == 0 {
		return ""
	}
	start := v.YOffset + 1
	end := min(v.YOffset+v.Height, v.TotalLineCount())
	return fmt.Sprintf("%d-%d/%d", start, end, v.TotalLineCount())
}
