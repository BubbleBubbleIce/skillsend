package tui

import (
	"github.com/BubbleBubbleIce/skillsend/core"
	"testing"
)

func TestSearchMatching(t *testing.T) {
	for _, tc := range []struct {
		query         string
		names, fields []string
		want          bool
	}{
		{"REVIEW", []string{"code-review"}, nil, true},
		{"cdr", []string{"code-review"}, nil, true},
		{" review  git \t", []string{"code-review"}, []string{"Review Git changes"}, true},
		{"review python", []string{"code-review"}, []string{"Review Git changes"}, false},
		{"rvg", []string{"helper"}, []string{"Review Git changes"}, false},
		{"图检", []string{"图谱检索"}, nil, true},
		{"t dt", []string{"tdd"}, nil, false},
		{"ewgi", []string{"review"}, []string{"git"}, false},
		{" \t ", nil, nil, true},
	} {
		t.Run(tc.query, func(t *testing.T) {
			if got := matchesQuery(tc.query, tc.names, tc.fields); got != tc.want {
				t.Fatalf("match=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestSkillStatusAndSearchFields(t *testing.T) {
	agents, claude := "/home/.agents/skills", "/home/.claude/skills"
	sk := core.Skill{Name: "code-review", Label: "图谱检索", Rel: "tools/code-review", Description: "Review Git changes", Upstream: core.Upstream{Source: "https://example.com/project"}, Enabled: map[string]bool{agents: true}, Dirty: []string{"tools/code-review/a"}}
	for _, tc := range []struct {
		status skillStatus
		target string
		want   bool
	}{
		{skillsAll, claude, true}, {skillsEnabled, agents, true}, {skillsEnabled, claude, false}, {skillsDisabled, agents, false}, {skillsDisabled, claude, true}, {skillsModified, agents, true},
	} {
		if got := matchesSkillStatus(sk, tc.status, tc.target); got != tc.want {
			t.Errorf("status %v target %s: %v", tc.status, tc.target, got)
		}
	}
	m := New(&core.State{Skills: []core.Skill{sk}, RepoOK: true}, []string{agents, claude})
	for _, q := range []string{"图检", "tools/", "example.com", "review git"} {
		m.filterText = q
		if len(m.filtered()) != 1 {
			t.Errorf("missing field query %q", q)
		}
	}
	m.skillStatus = skillsDisabled
	if len(m.filtered()) != 0 {
		t.Fatal("query and status must be AND")
	}
	m.focusTarget = 1
	if len(m.filtered()) != 1 {
		t.Fatal("status must use focused target")
	}
	sk.Dirty = nil
	if matchesSkillStatus(sk, skillsModified, agents) {
		t.Fatal("upstream is not Modified")
	}
}

func TestTargetStatusAndMetadata(t *testing.T) {
	kinds := []core.EntryKind{core.KindHubLink, core.KindForeignLink, core.KindForeignDir, core.KindBroken}
	for _, status := range []targetStatus{targetsAll, targetsHubLinks, targetsExternalLinks, targetsExternalDirs, targetsBroken, targetsNameConflicts} {
		count := 0
		for _, kind := range kinds {
			if matchesTargetStatus(core.TargetEntry{Kind: kind, Conflicts: kind == core.KindForeignDir}, status) {
				count++
			}
		}
		want := 1
		if status == targetsAll {
			want = 4
		}
		if count != want {
			t.Errorf("status %v matched %d, want %d", status, count, want)
		}
	}
	agents, claude := "/home/.agents/skills", "/home/.claude/skills"
	sk := core.Skill{Name: "code-review", Label: "图谱检索", Rel: "tools/code-review", Description: "Review Git changes"}
	entry := core.TargetEntry{Name: "alias", Kind: core.KindHubLink, HubSkill: sk.Rel, Resolved: "/hub/tools/code-review"}
	state := &core.State{Skills: []core.Skill{sk}, Targets: []core.Target{{Path: agents, Entries: []core.TargetEntry{entry}}, {Path: claude, Entries: []core.TargetEntry{entry, {Name: "dead", Kind: core.KindBroken}}}}}
	m := New(state, []string{agents, claude})
	for _, q := range []string{".claude cdr", ".claude 图检", ".claude git", ".claude /hub", ".claude tools/"} {
		m.targetFilterText = q
		rows := m.filteredEntries()
		if len(rows) != 1 || rows[0].target != claude {
			t.Errorf("wrong metadata match for %q: %+v", q, rows)
		}
	}
	m.targetFilterText = ".claude dead"
	m.targetStatus = targetsBroken
	if len(m.filteredEntries()) != 1 {
		t.Fatal("broken entries must be searchable without Resolved")
	}
	m.targetFilterText = "cdr"
	if len(m.filteredEntries()) != 0 {
		t.Fatal("target status and query must be AND")
	}
	// External links do not borrow Hub metadata even if their fields resemble it.
	state.Targets[0].Entries[0].Kind = core.KindForeignLink
	m.targetStatus = targetsAll
	m.targetFilterText = "图检"
	if len(m.filteredEntries()) != 1 {
		t.Fatal("external entry borrowed Hub metadata")
	}
}
