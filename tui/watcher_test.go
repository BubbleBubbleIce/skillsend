package tui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BubbleBubbleIce/skillsend/core"
	"github.com/fsnotify/fsnotify"
)

// Scanning a Git Hub must not schedule its own next scan.
func TestHubScanDoesNotTriggerWatcher(t *testing.T) {
	for _, dirty := range []bool{false, true} {
		name := "clean"
		if dirty {
			name = "modified"
		}
		t.Run(name, func(t *testing.T) {
			hub, targets, m := tuiEnv(t)
			t.Setenv("GIT_OPTIONAL_LOCKS", "1")
			for _, args := range [][]string{{"init", "-b", "main"}, {"config", "user.email", "test@example.com"}, {"config", "user.name", "Test"}, {"add", "-A"}, {"commit", "-m", "initial"}} {
				updateTestGit(t, hub, args...)
			}
			if dirty {
				if err := os.WriteFile(filepath.Join(hub, "grilling", "SKILL.md"), []byte("# modified\n"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			if err := m.watcher.start(); err != nil {
				t.Fatal(err)
			}
			defer m.watcher.close()
			changes := make(chan string, 1)
			go func() {
				for event := range m.watcher.fs.Events {
					if m.watcher.relevantEvent(event) {
						changes <- event.String()
						return
					}
				}
			}()
			for i := 0; i < 2; i++ {
				st, err := core.Scan(hub, targets)
				if err != nil || !st.RepoOK {
					t.Fatalf("scan: state=%+v err=%v", st, err)
				}
				if got := len(st.DirtyAll) > 0; got != dirty {
					t.Fatalf("dirty=%v, want %v", got, dirty)
				}
				select {
				case msg := <-changes:
					t.Fatalf("scan %d triggered %s; watcher would scan again", i+1, msg)
				case <-time.After(300 * time.Millisecond):
				}
			}
			// Git metadata changes made by a real operation still trigger refreshes.
			updateTestGit(t, hub, "add", "-A")
			select {
			case msg := <-changes:
				t.Logf("real Git operation notified watcher: %s", msg)
			case <-time.After(2 * time.Second):
				t.Fatal("real Git metadata change was not detected")
			}
		})
	}
}

func TestGitAttributeEventsDoNotRefreshButContentAndSkillModeDo(t *testing.T) {
	hub := t.TempDir()
	w := newHubWatcher(hub, nil)
	for _, tc := range []struct {
		path string
		op   fsnotify.Op
		want bool
	}{
		{".git/index", fsnotify.Chmod, false},
		{".git", fsnotify.Chmod, false},
		{".git/index", fsnotify.Write | fsnotify.Chmod, true},
		{".git/HEAD", fsnotify.Write, true},
		{".git/index", fsnotify.Rename, true},
		{".git/index", fsnotify.Remove, true},
		{".git/index.lock", fsnotify.Create, true},
		{"grilling/run.sh", fsnotify.Chmod, true},
	} {
		if got := w.relevantEvent(fsnotify.Event{Name: filepath.Join(hub, tc.path), Op: tc.op}); got != tc.want {
			t.Errorf("%s %s: relevant=%v, want %v", tc.path, tc.op, got, tc.want)
		}
	}
}

func TestAutomaticRefreshKeepsChromeStableAndOperationsBlocked(t *testing.T) {
	for _, query := range []string{"", "grilling"} {
		t.Run(query, func(t *testing.T) {
			_, _, m := tuiEnv(t)
			m.filterText = query
			before := m.View()
			next, cmd := m.Update(hubChangedMsg{})
			m = next.(Model)
			if !m.busy || cmd == nil {
				t.Fatal("automatic refresh did not keep operation ownership")
			}
			if m.View() != before {
				t.Fatal("automatic scan flashed the busy header/footer or hid the filter summary")
			}
			blocked, operation := key(t, m, " ")
			if operation != nil || !blocked.busy {
				t.Fatal("automatic refresh allowed a concurrent toggle")
			}
			m = apply(t, m, refreshCmd(m.hub, m.targets)())
			if m.busy || m.refreshing || m.View() != before {
				t.Fatal("automatic refresh did not settle back to the same view")
			}
		})
	}
}
