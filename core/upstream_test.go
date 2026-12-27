package core

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestConcurrentFirstClone(t *testing.T) {
	remote, _, m := fixture(t)
	want := m.Skills["grilling"].Synced
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			dir, err := EnsureBareClone(remote)
			if err != nil {
				t.Error(err)
				return
			}
			if head, err := HeadSha(dir); err != nil || head != want {
				t.Errorf("incomplete clone: got %q, want %q: %v", head, want, err)
			}
		})
	}
	wg.Wait()
}

// Count real Git operations without replacing Git or depending on network timing.
func traceUpstreamTransfers(t *testing.T) func() (clones, fetches int) {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "git.trace")
	t.Setenv("GIT_TRACE", trace)
	return func() (int, int) {
		t.Helper()
		data, err := os.ReadFile(trace)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(data), "built-in: git clone --bare "),
			strings.Count(string(data), "built-in: git fetch origin ")
	}
}

func TestCheckStalenessSharesFetchAndRefreshesNextCheck(t *testing.T) {
	base := t.TempDir()
	hub := filepath.Join(base, "hub")
	if err := os.MkdirAll(hub, 0o755); err != nil {
		t.Fatal(err)
	}
	remote := makeCloneRemote(t, base, "collection", map[string]string{
		"alpha/SKILL.md": "# alpha\n",
		"beta/SKILL.md":  "# beta\n",
	})
	gitCmd(t, remote, "branch", "stable")
	if _, err := CloneIntoHub(hub, remote); err != nil {
		t.Fatal(err)
	}
	m, err := LoadManifest(hub)
	if err != nil {
		t.Fatal(err)
	}
	beta := m.Skills["beta"]
	beta.Ref = "stable"
	m.Set("beta", beta)
	oldCache := CacheRootOverride
	CacheRootOverride = filepath.Join(base, "cache")
	t.Cleanup(func() { CacheRootOverride = oldCache })
	transfers := traceUpstreamTransfers(t)

	for run := 1; run <= 2; run++ {
		commitFile(t, remote, "alpha/new.txt", strings.Repeat("new", run), "advance")
		sts := CheckStaleness(hub, m)
		if len(sts) != 2 || sts[0].Err != nil || sts[1].Err != nil {
			t.Fatalf("check %d: %+v", run, sts)
		}
		if sts[0].Behind != run || sts[0].UpToDate || sts[0].Diverged || !sts[1].UpToDate || sts[1].Diverged {
			t.Fatalf("check %d did not respect each ref and latest head: %+v", run, sts)
		}
		clones, fetches := transfers()
		t.Logf("check %d cumulative transfers: clones=%d fetches=%d", run, clones, fetches)
		if clones != 1 || fetches != run-1 {
			t.Fatalf("check %d: clones=%d fetches=%d; want 1 clone and %d fetches", run, clones, fetches, run-1)
		}
	}
}

func TestCheckStalenessSharesFailureButRetriesNextCheck(t *testing.T) {
	remote, hub, m := fixture(t)
	meta := m.Skills["grilling"]
	meta.Source = filepath.Join(filepath.Dir(remote), "missing-remote")
	for _, name := range []string{"alpha", "beta"} {
		writeFile(t, filepath.Join(hub, name, "SKILL.md"), "# skill\n")
		m.Set(name, meta)
	}
	transfers := traceUpstreamTransfers(t)
	for run := 1; run <= 2; run++ {
		sts := CheckStaleness(hub, m)
		if len(sts) != 3 || sts[0].Err == nil || sts[1].Err == nil || sts[2].Err != nil || !sts[2].UpToDate {
			t.Fatalf("check %d should report shared failure and continue healthy upstream: %+v", run, sts)
		}
		clones, fetches := transfers()
		if clones != run+1 || fetches != run-1 {
			t.Fatalf("check %d: clones=%d fetches=%d; failed upstream should be attempted once per check", run, clones, fetches)
		}
	}
}
