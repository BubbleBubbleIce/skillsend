package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"strings"

	"github.com/BubbleBubbleIce/skillsend/core"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
)

// tab indices
const (
	tabSkills = iota
	tabTargets
	tabHub
)

// opResultMsg carries the outcome of a core operation plus a fresh scan.
type opResultMsg struct {
	review     *skillReview
	status     string
	err        error
	state      *core.State
	staleness  []core.Staleness
	report     *updateReport
	diff       *hubDiff
	scope      *[]core.FileChange
	commitDone bool
}

type statusMsg string

// Model is the root bubbletea model.
type Model struct {
	hub     string
	targets []string
	state   *core.State
	watcher *hubWatcher
	width   int
	height  int

	tab        int
	showDetail bool // narrow screens show either the list or its selected detail

	// skills view
	cursor               int
	focusTarget          int // which target column space toggles
	filtering            bool
	filter               textinput.Model
	filterText           string
	filterBefore         string
	skillStatus          skillStatus
	filterSummaryVisible bool

	// targets view
	tcursor          int
	targetFilterText string
	targetStatus     targetStatus

	// hub view
	staleness    []core.Staleness
	hcursor      int
	diff         *hubDiff
	diffViewport viewport.Model
	commitScope  []core.FileChange
	commitInput  textinput.Model
	commitActive bool
	cloneInput   textinput.Model
	cloneActive  bool

	// upstream edit modal
	upstreamInput  textinput.Model
	upstreamActive bool
	upstreamFields [3]string
	upstreamIndex  int
	review         *skillReview
	cancelUpdate   func()

	// confirmation modal
	confirm      *confirmRequest
	confirmRight int // right pane cursor in y/n

	status string
	errMsg string
	busy   bool
	// Automatic scans keep operation keys blocked without flashing busy chrome.
	refreshing bool
	// refreshPending records a filesystem event that arrived while another
	// scan or user operation was still running.
	refreshPending bool
	help           bool
	detailViewport viewport.Model
	hubViewport    viewport.Model
	helpViewport   viewport.Model
	reportViewport viewport.Model
	detailKey      string
	updateReport   *updateReport
	reportActive   bool
}

type confirmRequest struct {
	title string
	// action to run on confirmation
	run func(m *Model) tea.Cmd
}

// New builds the root model from a scanned state.
func New(state *core.State, targets []string) Model {
	fi := textinput.New()
	fi.Placeholder = "filter skills…"
	fi.Prompt = "/"
	ci := textinput.New()
	ci.Placeholder = "commit message"
	ci.Prompt = "✓ "
	gi := textinput.New()
	gi.Placeholder = "https://github.com/user/skills.git"
	gi.Prompt = "git clone "
	ui := textinput.New()
	ui.Placeholder = "https://github.com/user/skills.git  (empty to clear)"
	ui.Prompt = "↑ "
	m := Model{
		hub:                  state.Hub,
		targets:              targets,
		state:                state,
		watcher:              newHubWatcher(state.Hub, targets),
		filter:               fi,
		commitInput:          ci,
		cloneInput:           gi,
		upstreamInput:        ui,
		status:               "ready",
		filterSummaryVisible: true,
		width:                80,
		height:               24,
		detailViewport:       viewport.New(80, 18),
		hubViewport:          viewport.New(80, 18),
		helpViewport:         viewport.New(80, 18),
		reportViewport:       viewport.New(80, 18),
		diffViewport:         viewport.New(80, 18),
	}
	m.sizeInputs()
	return m
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	if m.watcher == nil {
		return nil
	}
	return m.watcher.cmd()
}

// themedInputs paints the text inputs with the active palette. They
// live on the model, so a runtime flavor switch is picked up here — on the
// value copy View is about to render — rather than at construction time.
func (m Model) themedInputs() Model {
	themeInput(&m.filter)
	themeInput(&m.commitInput)
	themeInput(&m.cloneInput)
	themeInput(&m.upstreamInput)
	return m
}

func refreshCmd(hub string, targets []string) tea.Cmd {
	return func() tea.Msg {
		st, err := core.Scan(hub, targets)
		return opResultMsg{state: st, err: err}
	}
}

// Keep selections by identity across rescans, then clamp if an entry vanished.
func (m *Model) replaceState(state *core.State) {
	selected := m.selection()
	path := ""
	if m.hcursor < len(m.state.Changes) {
		path = m.state.Changes[m.hcursor].Path
	}
	m.state, m.hub = state, state.Hub
	for i, change := range state.Changes {
		if change.Path == path {
			m.hcursor = i
			break
		}
	}
	m.hcursor = max(0, min(m.hcursor, len(state.Changes)-1))
	if m.tab == tabHub && !m.commitActive && m.diff == nil && !m.help && !m.reportActive {
		m.keepSelectionVisible()
	}
	m.restoreSelection(selected)
	skillFound := m.selection().skill == selected.skill && selected.skill != ""
	if m.upstreamActive && !skillFound {
		m.upstreamActive = false
		m.upstreamInput.Blur()
		m.filterSummaryVisible = false
		m.status = "upstream edit cancelled: selected skill disappeared"
	}
}

func (m Model) watchCmd() tea.Cmd {
	if m.watcher == nil {
		return nil
	}
	return m.watcher.cmd()
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.sizeInputs()
		if m.tab == tabHub && !m.commitActive && m.diff == nil && !m.help && !m.reportActive {
			m.keepSelectionVisible()
		}
		return m, nil

	case opResultMsg:
		m.clearCancel()
		m.busy = false
		m.refreshing = false
		if msg.status != "" || msg.err != nil || msg.report != nil {
			m.filterSummaryVisible = false
		}
		if msg.staleness != nil {
			m.staleness = msg.staleness
		}
		if msg.state != nil {
			m.replaceState(msg.state)
		}
		if msg.diff != nil {
			m.diff = msg.diff
			m.diffViewport.GotoTop()
		}
		if msg.scope != nil {
			m.commitScope = *msg.scope
			m.hubViewport.GotoTop()
			if len(m.commitScope) == 0 {
				m.commitActive = false
				m.commitInput.Blur()
			}
		}
		if msg.commitDone {
			m.commitActive = false
			m.commitInput.Blur()
			m.commitScope = nil
		}
		if msg.err != nil {
			m.errMsg = msg.err.Error()
		} else {
			m.errMsg = ""
		}
		if msg.status != "" {
			m.status = msg.status
		}
		if msg.review != nil {
			m.review = msg.review
			m.reportViewport.GotoTop()
			if m.review.dirty() {
				m.upstreamInput.Prompt = "> "
				m.upstreamInput.Placeholder = "Skill name"
				m.upstreamInput.SetValue("")
				m.upstreamInput.Focus()
				m.sizeInputs()
			}
		}
		if msg.report != nil {
			m.updateReport = msg.report
			m.reportViewport.GotoTop()
			// The summary stays visible; full errors live in the results pane.
			m.errMsg = ""
		}
		switch {
		case errors.Is(msg.err, context.Canceled):
			m.status = "cancelled"
			m.errMsg = ""
		case errors.Is(msg.err, context.DeadlineExceeded):
			m.errMsg = "operation timed out"
		}
		if m.refreshPending {
			m.refreshPending = false
			m.busy = true
			m.refreshing = true
			return m, refreshCmd(m.hub, m.targets)
		}
		if msg.scope != nil && m.commitActive {
			return m, textinput.Blink
		}
		return m, nil

	case updateProgressMsg:
		m.status = msg.status
		return m, msg.next

	case hubChangedMsg:
		watchCmd := m.watchCmd()
		if m.busy {
			m.refreshPending = true
			return m, watchCmd
		}
		m.busy = true
		m.refreshing = true
		return m, tea.Batch(watchCmd, refreshCmd(m.hub, m.targets))

	case hubWatchErrorMsg:
		m.filterSummaryVisible = false
		m.errMsg = "file watcher: " + msg.err.Error()
		return m, retryWatchCmd()

	case hubWatchRetryMsg:
		return m, m.watchCmd()

	case hubWatchClosedMsg:
		return m, nil

	case statusMsg:
		m.filterSummaryVisible = false
		m.status = string(msg)
		return m, nil

	case tea.KeyMsg:
		// A single long-running operation owns the model until its result
		// arrives. Keep an explicit quit path, but do not let other keys start
		// another filesystem or Git operation while it is running.
		if msg.String() == "ctrl+c" {
			m.stopWatcher()
			return m, tea.Quit
		}
		if m.busy && msg.String() == "esc" && m.cancelUpdate != nil {
			m.cancelUpdate()
			m.status = "cancelling…"
			return m, nil
		}
		if m.tooSmall() {
			if msg.String() == "q" {
				m.stopWatcher()
				return m, tea.Quit
			}
			return m, nil
		}
		if m.busy {
			if msg.String() == "q" && m.confirm == nil && !m.commitActive &&
				!m.cloneActive && !m.upstreamActive && !m.filtering && !m.help {
				m.stopWatcher()
				return m, tea.Quit
			}
			return m, nil
		}
		if m.help {
			if msg.String() == "esc" || msg.String() == "?" {
				m.help = false
			} else if msg.String() == "q" {
				m.stopWatcher()
				return m, tea.Quit
			} else {
				m.scrollReading(msg)
			}
			return m, nil
		}
		if m.reportActive {
			if msg.String() == "esc" || msg.String() == "v" {
				m.reportActive = false
			} else if msg.String() == "q" {
				m.stopWatcher()
				return m, tea.Quit
			} else {
				m.scrollReading(msg)
			}
			return m, nil
		}
		if m.diff != nil {
			if msg.String() == "esc" {
				m.diff = nil
			} else if msg.String() == "q" {
				m.stopWatcher()
				return m, tea.Quit
			} else {
				m.scrollReading(msg)
			}
			return m, nil
		}
		if m.review != nil {
			return m.reviewKey(msg)
		}
		if m.confirm != nil {
			return m.updateConfirm(msg)
		}
		if m.commitActive {
			return m.updateCommitInput(msg)
		}
		if m.cloneActive {
			return m.updateCloneInput(msg)
		}
		if m.upstreamActive {
			return m.updateUpstreamInput(msg)
		}
		if m.filtering {
			return m.updateFilter(msg)
		}
		if m.scrollReading(msg) {
			m.resumeFilterSummary()
			return m, nil
		}
		return m.updateGlobal(msg)
	}
	return m, nil
}

func (m Model) updateGlobal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	previousTab := m.tab
	if next, handled := m.updateListFilter(msg.String()); handled {
		return next, nil
	}
	switch msg.String() {
	case "ctrl+c", "q":
		m.stopWatcher()
		return m, tea.Quit
	case "?":
		m.help = true
		return m, nil
	case "v":
		if m.updateReport != nil {
			m.reportActive = true
		} else {
			m.filterSummaryVisible = false
			m.status = "no update results yet — press u in Skills"
		}
		return m, nil
	case "1":
		m.tab = tabSkills
	case "2":
		m.tab = tabTargets
	case "3":
		m.tab = tabHub
	case "tab":
		m.tab = (m.tab + 1) % 3
	case "enter":
		if m.tab == tabHub {
			return m.openDiff()
		}
		m.resumeFilterSummary()
		if m.narrow() && ((m.tab == tabSkills && len(m.filtered()) > 0) ||
			(m.tab == tabTargets && len(m.filteredEntries()) > 0)) {
			m.showDetail = true
		}
		return m, nil
	case "esc":
		if m.showDetail {
			m.showDetail = false
			m.resumeFilterSummary()
			return m, nil
		}
	case "r":
		m.busy = true
		return m, refreshCmd(m.hub, m.targets)
	case "t":
		m.filterSummaryVisible = false
		m.status = "theme: " + CycleFlavor()
		return m, nil
	}
	if m.tab != previousTab {
		m.resumeFilterSummary()
		m.showDetail = false
	}

	switch m.tab {
	case tabSkills:
		return m.updateSkills(msg)
	case tabTargets:
		return m.updateTargets(msg)
	case tabHub:
		return m.updateHub(msg)
	}
	return m, nil
}

func (m Model) stopWatcher() {
	m.clearCancel()
	if m.watcher != nil {
		m.watcher.close()
	}
}

// --- skills view ---

func (m *Model) clampCursor() {
	n := len(m.filtered())
	if n == 0 {
		m.cursor = 0
		return
	}
	if m.cursor >= n {
		m.cursor = n - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

func (m Model) updateSkills(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	selected := m.selection()
	switch msg.String() {
	case "j", "down":
		m.resumeFilterSummary()
		m.cursor++
		m.clampCursor()
	case "k", "up":
		m.resumeFilterSummary()
		m.cursor--
		m.clampCursor()
	case "h", "left", "l", "right":
		if (msg.String() == "h" || msg.String() == "left") && m.focusTarget > 0 {
			m.focusTarget--
		} else if (msg.String() == "l" || msg.String() == "right") && m.focusTarget < len(m.targets)-1 {
			m.focusTarget++
		}
		m.restoreSelection(selected)
		m.resumeFilterSummary()
	case "/":
		return m.startFilter()
	case " ":
		return m.toggleFocused()
	case "E", "X":
		skills := m.filtered()
		if len(skills) == 0 || m.focusTarget >= len(m.targets) {
			return m, nil
		}
		source := skills[m.cursor].Source
		if source == "" {
			m.status = "no source group"
			return m, nil
		}
		rels := m.state.GroupRels(source)
		hub, targets, idx := m.hub, m.targets, m.focusTarget
		enable := msg.String() == "E"
		m.busy = true
		return m, func() tea.Msg {
			st, err := core.Scan(hub, targets)
			if err != nil {
				return opResultMsg{err: err}
			}
			n, err := st.SetGroupLinks(st.Targets[idx], source, rels, enable)
			fresh, scanErr := core.Scan(hub, targets)
			if err != nil {
				return opResultMsg{err: err, state: fresh}
			}
			return opResultMsg{state: fresh, err: scanErr, status: fmt.Sprintf("%s: changed %d links", core.TargetName(targets[idx]), n)}
		}
	case "o":
		return m.openEditor()
	case "U", "D":
		return m.startReview(msg.String() == "D")
	case "e":
		return m.startUpstreamEdit()
	case "u":
		return m.updateAll()
	}
	if m.selection().skill != selected.skill {
		m.resetDetailScroll()
	}
	return m, nil
}

func (m Model) toggleFocused() (tea.Model, tea.Cmd) {
	skills := m.filtered()
	if len(skills) == 0 || m.focusTarget >= len(m.targets) {
		return m, nil
	}
	sk := skills[m.cursor]
	target := m.targets[m.focusTarget]
	enabled := sk.Enabled[target]
	hub, targets := m.hub, m.targets
	m.busy = true
	return m, func() tea.Msg {
		var err error
		status := ""
		if enabled {
			err = core.Disable(hub, target, sk.Name)
			status = fmt.Sprintf("disabled %s in %s", sk.Name, filepath.Base(target))
		} else {
			err = core.Enable(hub, target, sk.Rel)
			status = fmt.Sprintf("enabled %s in %s", sk.Name, filepath.Base(target))
		}
		if err != nil {
			return opResultMsg{err: err}
		}
		st, serr := core.Scan(hub, targets)
		return opResultMsg{status: status, err: serr, state: st}
	}
}

func (m Model) openEditor() (tea.Model, tea.Cmd) {
	skills := m.filtered()
	if len(skills) == 0 {
		return m, nil
	}
	dir := filepath.Join(m.hub, filepath.FromSlash(skills[m.cursor].Rel))
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	var cmd *exec.Cmd
	if editor != "" {
		cmd = exec.Command("sh", "-c", editor+" "+escapeArg(dir))
	} else {
		cmd = exec.Command("open", dir) // reveal in Finder on macOS
	}
	m.busy = true
	return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
		if err != nil {
			return opResultMsg{err: err}
		}
		return refreshCmd(m.hub, m.targets)()
	})
}

func escapeArg(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (m Model) startUpstreamEdit() (tea.Model, tea.Cmd) {
	skills := m.filtered()
	if len(skills) == 0 {
		return m, nil
	}
	sk := skills[m.cursor]
	m.upstreamActive = true
	m.upstreamFields = [3]string{sk.Upstream.Source, sk.Upstream.Ref, sk.Upstream.Path}
	m.upstreamIndex = 0
	m.showUpstreamField()
	m.upstreamInput.Focus()
	return m, textinput.Blink
}

func (m Model) updateUpstreamInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "tab", "shift+tab":
		m.upstreamFields[m.upstreamIndex] = m.upstreamInput.Value()
		step := 1
		if msg.String() == "shift+tab" {
			step = 2
		}
		m.upstreamIndex = (m.upstreamIndex + step) % 3
		m.showUpstreamField()
		return m, nil
	case "esc":
		m.upstreamActive = false
		m.upstreamInput.Blur()
		return m, nil
	case "enter":
		skills := m.filtered()
		if len(skills) == 0 {
			return m, nil
		}
		sk := skills[m.cursor]
		m.upstreamActive = false
		m.upstreamInput.Blur()
		m.upstreamFields[m.upstreamIndex] = m.upstreamInput.Value()
		f := m.upstreamFields
		m.busy = true
		return m, func() tea.Msg {
			err := core.SetUpstream(m.hub, sk.Name, sk.Rel, core.UpstreamInput{Source: f[0], Ref: f[1], Path: f[2]})
			return m.skillResult("upstream saved for "+sk.Name, err)
		}
	}
	var cmd tea.Cmd
	m.upstreamInput, cmd = m.upstreamInput.Update(msg)
	return m, cmd
}

func (m *Model) showUpstreamField() {
	m.upstreamInput.Prompt = []string{"Source: ", "Ref: ", "Path: "}[m.upstreamIndex]
	m.upstreamInput.Placeholder = []string{"Git URL (empty to clear)", "branch/tag/SHA (default HEAD)", "subdirectory (default root)"}[m.upstreamIndex]
	m.upstreamInput.SetValue(m.upstreamFields[m.upstreamIndex])
	m.upstreamInput.CursorEnd()
	m.sizeInputs()
}
