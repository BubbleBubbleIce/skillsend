package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/BubbleBubbleIce/skillsend/core"
	tea "github.com/charmbracelet/bubbletea"
)

type skillReview struct {
	skill        core.Skill
	deletion     *core.DeletePlan
	preview      core.UpstreamPreview
	confirmForce bool
	fileCursor   int
}

func (r *skillReview) dirty() bool { return r.deletion != nil && len(r.deletion.DirtyFiles) > 0 }
func (r *skillReview) text() string {
	var b strings.Builder
	if d := r.deletion; d != nil {
		fmt.Fprintf(&b, "DELETE SKILL · %s\n%s\n", r.skill.Name, d.AbsPath)
		fmt.Fprintln(&b, "Backup:", d.BackupDir)
		if r.dirty() {
			b.WriteString("WARNING: uncommitted / untracked files will be backed up and removed.\n")
		}
		for _, link := range d.LinkedTargets {
			fmt.Fprintln(&b, "Remove link:", filepath.Join(link.Target, link.Name))
		}
		if d.HasManifestEntry {
			fmt.Fprintln(&b, "Remove Upstream:", r.skill.Name)
		}
		if d.WillRemoveEmptyParent {
			fmt.Fprintln(&b, "Remove empty parent:", filepath.Dir(d.AbsPath))
		}
		for _, path := range d.DirtyFiles {
			fmt.Fprintln(&b, "! "+path)
		}
	} else {
		p := r.preview
		current := core.ShortSha(p.CurrentSha)
		if current == "" {
			current = "unsynced"
		}
		fmt.Fprintf(&b, "UPSTREAM · %s\n%s → %s", r.skill.Rel, current, core.ShortSha(p.TargetSha))
		if p.CurrentSha != "" && p.Behind >= 0 {
			fmt.Fprintf(&b, " · behind %d", p.Behind)
		}
		b.WriteString("\n")
		if p.Blocked != "" {
			fmt.Fprintln(&b, "Skipped:", p.Blocked)
		}
		fmt.Fprintf(&b, "\n%d file changes\n", len(p.ChangedFiles))
		for i, f := range p.ChangedFiles {
			line := "  " + changeLabel(f)
			if i == r.fileCursor {
				line = selectedStyle.Render("› " + changeLabel(f))
			}
			fmt.Fprintln(&b, line)
		}
		for _, c := range p.Commits {
			fmt.Fprintln(&b, core.ShortSha(c.Sha), c.Subject)
		}
	}
	return b.String()
}

func (m Model) reviewFooter(w int) string {
	r := m.review
	if r.dirty() {
		hint := "Type " + r.skill.Name + " to delete"
		if m.errMsg != "" {
			hint = m.errMsg
		}
		return errStyle.Render(truncate(hint, w)) + "\n" + m.upstreamInput.View() + "\n" + truncate("enter: delete · esc: cancel", w)
	}
	hint := "enter: update"
	switch {
	case r.deletion != nil:
		hint = "y: delete · n: cancel"
	case r.confirmForce:
		hint = "y: overwrite local files!"
	case r.preview.Blocked != "":
		hint = "F: force sync"
	}
	if len(r.preview.ChangedFiles) > 0 {
		hint += " · j/k: select · d: diff"
		if m.errMsg != "" {
			hint = m.errMsg
		}
	}
	return conflictStyle.Render(truncate(hint, w)) + "\n" + truncate("esc: cancel · PgUp/Dn: scroll", w)
}

func (m Model) startReview(deleting bool) (tea.Model, tea.Cmd) {
	skills := m.filtered()
	if len(skills) == 0 {
		return m, nil
	}
	sk := skills[m.cursor]
	m.busy = true
	var ctx context.Context
	if !deleting {
		ctx = m.startCancellable()
	}
	m.status = "checking " + sk.Name
	m.errMsg = ""
	return m, func() tea.Msg {
		r := &skillReview{skill: sk}
		if deleting {
			plan, err := core.PlanDeleteSkill(m.hub, m.targets, sk.Rel)
			if err != nil {
				return opResultMsg{err: err}
			}
			r.deletion = &plan
		} else {
			meta, err := core.SkillUpstream(m.hub, sk.Rel)
			if err != nil {
				return opResultMsg{err: err}
			}
			r.preview, err = core.PreviewUpstreamUpdate(ctx, m.hub, sk.Rel, meta, nil)
			if err != nil {
				return opResultMsg{err: err}
			}
		}
		return opResultMsg{review: r, status: "review " + sk.Name}
	}
}

func (m Model) reviewKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	r := m.review
	key := msg.String()
	if key == "esc" || (!r.dirty() && key == "n") {
		m.review = nil
		m.errMsg = ""
		m.status = "cancelled"
		m.upstreamInput.Blur()
		return m, nil
	}
	if n := len(r.preview.ChangedFiles); n > 0 {
		if key == "d" {
			return m.openDiff()
		}
		if m.moveFileCursor(key, &r.fileCursor, n) {
			return m, nil
		}
	}
	if key == "pgup" || key == "pgdown" || !r.dirty() {
		if m.scrollReading(msg) {
			return m, nil
		}
	}
	switch {
	case r.dirty():
		if key != "enter" {
			var cmd tea.Cmd
			m.upstreamInput, cmd = m.upstreamInput.Update(msg)
			return m, cmd
		}
		if m.upstreamInput.Value() != r.skill.Name {
			m.errMsg = "Name must match " + r.skill.Name
			return m, nil
		}
		m.upstreamInput.Blur()
	case r.deletion != nil || r.confirmForce:
		if key != "y" {
			return m, nil
		}
	case r.preview.Blocked != "":
		if key == "F" {
			r.confirmForce = true
		}
		return m, nil
	default:
		if key != "enter" {
			return m, nil
		}
	}
	m.review = nil
	m.errMsg = ""
	m.busy = true
	var ctx context.Context
	if r.deletion == nil {
		ctx = m.startCancellable()
	}
	m.status = "applying changes to " + r.skill.Name
	return m, func() tea.Msg {
		if r.deletion != nil {
			deleted, err := core.DeleteSkill(m.hub, m.targets, r.skill.Rel, core.DeleteOptions{AllowDirty: r.dirty()})
			return m.skillResult("deleted "+r.skill.Name+" · backup: "+deleted.BackupDir, err)
		}
		err := core.SyncSkill(ctx, m.hub, r.skill.Rel, core.UpdateOptions{Force: r.confirmForce, TargetSha: r.preview.TargetSha})
		return m.skillResult("synced "+r.skill.Name, err)
	}
}

func (m Model) skillResult(status string, err error) tea.Msg {
	st, scanErr := core.Scan(m.hub, m.targets)
	if err != nil {
		status = ""
		scanErr = err
	}
	return opResultMsg{status: status, state: st, err: scanErr, staleness: []core.Staleness{}}
}
