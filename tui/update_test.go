package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BubbleBubbleIce/skillsend/core"
)

func updateTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestUpdateWithoutUpstreamsStillFinishesWithReport(t *testing.T) {
	_, _, m := tuiEnv(t)
	m, cmd := key(t, m, "u")
	for steps := 0; cmd != nil; steps++ {
		if steps > 3 {
			t.Fatal("empty update did not finish")
		}
		next, nextCmd := m.Update(cmd())
		m, cmd = next.(Model), nextCmd
	}
	if m.busy || m.updateReport == nil || m.updateReport.failed != 0 {
		t.Fatal("empty update should finish with a readable report")
	}
	m, _ = key(t, m, "v")
	if !strings.Contains(m.View(), "No upstream skills") {
		t.Fatal("empty report does not explain the result")
	}
}

func TestUpdateProgressAndMixedResultsThroughRealGit(t *testing.T) {
	hub, targets, _ := tuiEnv(t)
	remote := filepath.Join(filepath.Dir(hub), "upstream")
	for _, name := range []string{"alpha", "beta", "gamma"} {
		dir := filepath.Join(remote, name)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# "+name+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-b", "main"}, {"config", "user.email", "test@example.com"}, {"config", "user.name", "Test"}, {"add", "-A"}, {"commit", "-m", "initial"}} {
		updateTestGit(t, remote, args...)
	}
	if _, err := core.CloneIntoHub(hub, remote); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remote, "alpha", "SKILL.md"), []byte("# alpha updated\n"), 0644); err != nil {
		t.Fatal(err)
	}
	updateTestGit(t, remote, "add", "-A")
	updateTestGit(t, remote, "commit", "-m", "advance")
	if err := os.WriteFile(filepath.Join(hub, "upstream", "gamma", "SKILL.md"), []byte("# keep my edits\n"), 0644); err != nil {
		t.Fatal(err)
	}
	manifest, err := core.LoadManifest(hub)
	if err != nil {
		t.Fatal(err)
	}
	meta := manifest.Skills["beta"]
	meta.Synced = updateTestGit(t, remote, "rev-parse", "HEAD")
	manifest.Set("beta", meta)
	manifest.Set("tdd", core.SkillMeta{Source: filepath.Join(filepath.Dir(hub), "missing-remote"), Tree: "baseline"})
	if err := manifest.Save(hub); err != nil {
		t.Fatal(err)
	}
	oldCache := core.CacheRootOverride
	core.CacheRootOverride = filepath.Join(filepath.Dir(hub), "cache")
	t.Cleanup(func() { core.CacheRootOverride = oldCache })
	if _, err := core.EnsureBareClone(remote); err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(t.TempDir(), "git.trace")
	t.Setenv("GIT_TRACE", trace)
	state, err := core.Scan(hub, targets)
	if err != nil {
		t.Fatal(err)
	}
	m := New(state, targets)
	m.watcher = nil // Deliver the pending refresh deterministically below.
	m, cmd := key(t, m, "u")
	progress := []string{}
	for steps := 0; cmd != nil; steps++ {
		if steps > 10 {
			t.Fatal("update did not finish")
		}
		msg := cmd()
		next, nextCmd := m.Update(msg)
		m = next.(Model)
		if _, ok := msg.(updateProgressMsg); ok {
			progress = append(progress, m.status)
			if !m.busy {
				t.Fatal("progress released operation ownership")
			}
			blocked, otherCmd := key(t, m, " ")
			if otherCmd != nil || !blocked.busy {
				t.Fatal("progress allowed a concurrent toggle")
			}
			m = apply(t, m, hubChangedMsg{})
		}
		cmd = nextCmd
	}
	if len(progress) != 5 || !strings.Contains(progress[0], "(0/4) updating alpha") || !strings.Contains(progress[3], "(3/4) updating tdd") || !strings.Contains(progress[4], "(4/4)") {
		t.Fatalf("unexpected progress: %v", progress)
	}
	if m.busy || m.refreshPending {
		t.Fatal("update did not finish the deferred refresh")
	}
	r := m.updateReport
	if r == nil || r.updated != 1 || r.current != 1 || r.skipped != 1 || r.failed != 1 {
		t.Fatalf("unexpected report: %+v", r)
	}
	if !strings.Contains(r.view(), "gamma: skipped") || !strings.Contains(r.view(), "tdd: failed") {
		t.Fatal("per-skill reasons are missing")
	}
	data, err := os.ReadFile(filepath.Join(hub, "upstream", "alpha", "SKILL.md"))
	if err != nil || string(data) != "# alpha updated\n" {
		t.Fatalf("update was not applied: %q %v", data, err)
	}
	data, err = os.ReadFile(filepath.Join(hub, "upstream", "gamma", "SKILL.md"))
	if err != nil || string(data) != "# keep my edits\n" {
		t.Fatal("skipped local edits changed")
	}
	saved, err := core.LoadManifest(hub)
	if err != nil || saved.Skills["alpha"].Synced != meta.Synced {
		t.Fatal("updated metadata was not saved")
	}
	assertTransfers := func(want int) {
		t.Helper()
		data, err := os.ReadFile(trace)
		if err != nil {
			t.Fatal(err)
		}
		fetches := strings.Count(string(data), "built-in: git fetch origin ")
		failedClones := strings.Count(string(data), "built-in: git clone --bare ")
		if fetches != want || failedClones != want {
			t.Fatalf("want one fetch and one missing-source attempt per update; after %d runs: fetches=%d clones=%d", want, fetches, failedClones)
		}
	}
	assertTransfers(1)

	// A second user operation must refresh the shared cache and apply new work.
	if err := os.WriteFile(filepath.Join(remote, "alpha", "SKILL.md"), []byte("# alpha newest\n"), 0644); err != nil {
		t.Fatal(err)
	}
	updateTestGit(t, remote, "add", "-A")
	updateTestGit(t, remote, "commit", "-m", "advance again")
	m, cmd = key(t, m, "u")
	for steps := 0; cmd != nil; steps++ {
		if steps > 10 {
			t.Fatal("second update did not finish")
		}
		next, nextCmd := m.Update(cmd())
		m, cmd = next.(Model), nextCmd
	}
	assertTransfers(2)
	data, err = os.ReadFile(filepath.Join(hub, "upstream", "alpha", "SKILL.md"))
	if err != nil || string(data) != "# alpha newest\n" {
		t.Fatalf("second update reused stale upstream content: %q %v", data, err)
	}
}
