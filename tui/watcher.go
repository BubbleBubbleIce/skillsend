package tui

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/fsnotify/fsnotify"
)

const (
	watchDebounce = 75 * time.Millisecond
	watchRetry    = time.Second
)

type hubChangedMsg struct{}

type hubWatchErrorMsg struct {
	err error
}

type hubWatchClosedMsg struct{}
type hubWatchRetryMsg struct{}

var errHubWatcherClosed = errors.New("hub watcher is closed")

// hubWatcher turns filesystem changes into Bubble Tea messages. The watcher
// is shared by all model value copies; Bubble Tea models are passed by value,
// while the underlying fsnotify watcher must remain a single long-lived
// resource.
type hubWatcher struct {
	hub     string
	targets []string

	mu      sync.Mutex
	fs      *fsnotify.Watcher
	started bool
	closed  bool
}

func newHubWatcher(hub string, targets []string) *hubWatcher {
	absHub, err := filepath.Abs(hub)
	if err == nil {
		hub = absHub
	}
	absTargets := append([]string(nil), targets...)
	for i, target := range absTargets {
		if abs, err := filepath.Abs(target); err == nil {
			absTargets[i] = abs
		}
	}
	return &hubWatcher{hub: hub, targets: absTargets}
}

func (w *hubWatcher) cmd() tea.Cmd {
	return func() tea.Msg {
		if err := w.start(); err != nil {
			return hubWatchErrorMsg{err: err}
		}
		return w.waitForChange()
	}
}

func (w *hubWatcher) start() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return errHubWatcherClosed
	}
	if w.started {
		return nil
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("create filesystem watcher: %w", err)
	}
	if err := addWatchTree(watcher, w.hub); err != nil {
		_ = watcher.Close()
		return fmt.Errorf("watch hub: %w", err)
	}
	// Git index/HEAD changes can alter the Hub dirty-file view without
	// changing a tracked file, so watch the metadata directory itself too.
	if err := addGitMetadataWatch(watcher, w.hub); err != nil {
		_ = watcher.Close()
		return fmt.Errorf("watch hub metadata: %w", err)
	}
	for _, target := range w.targets {
		if err := addWatchPathOrParent(watcher, target); err != nil {
			_ = watcher.Close()
			return fmt.Errorf("watch target %s: %w", target, err)
		}
	}

	w.fs = watcher
	w.started = true
	return nil
}

func (w *hubWatcher) waitForChange() tea.Msg {
	w.mu.Lock()
	watcher := w.fs
	closed := w.closed
	w.mu.Unlock()
	if closed || watcher == nil {
		return hubWatchClosedMsg{}
	}

	for {
		select {
		case event, ok := <-watcher.Events:
			if !ok {
				return hubWatchClosedMsg{}
			}
			if !w.relevantEvent(event) {
				continue
			}
			w.addCreatedDir(watcher, event)
			return w.debounce(watcher)

		case err, ok := <-watcher.Errors:
			if !ok {
				return hubWatchClosedMsg{}
			}
			return hubWatchErrorMsg{err: err}
		}
	}
}

// debounce folds the burst of events produced by editors that write through a
// temporary file, and by git operations that update several files at once,
// into one scan.
func (w *hubWatcher) debounce(watcher *fsnotify.Watcher) tea.Msg {
	timer := time.NewTimer(watchDebounce)
	defer timer.Stop()

	for {
		select {
		case <-timer.C:
			return hubChangedMsg{}

		case event, ok := <-watcher.Events:
			if !ok {
				return hubWatchClosedMsg{}
			}
			if !w.relevantEvent(event) {
				continue
			}
			w.addCreatedDir(watcher, event)
			timer.Reset(watchDebounce)

		case err, ok := <-watcher.Errors:
			if !ok {
				return hubWatchClosedMsg{}
			}
			return hubWatchErrorMsg{err: err}
		}
	}
}

func (w *hubWatcher) relevantEvent(event fsnotify.Event) bool {
	if filepath.Base(event.Name) == ".DS_Store" {
		return false
	}
	const contentOps = fsnotify.Write | fsnotify.Create | fsnotify.Remove | fsnotify.Rename
	if event.Op&contentOps != 0 {
		return true
	}
	// On macOS, reading the Git index can produce attribute notifications.
	// Index permissions do not change our state; its content changes do.
	// Keep permission notifications for Skill files (Git tracks executability).
	return event.Op&fsnotify.Chmod != 0 && !insideOrEqual(filepath.Join(w.hub, ".git"), event.Name)
}

func (w *hubWatcher) addCreatedDir(watcher *fsnotify.Watcher, event fsnotify.Event) {
	if event.Op&fsnotify.Create == 0 {
		return
	}
	if !insideOrEqual(w.hub, event.Name) {
		for _, target := range w.targets {
			if insideOrEqual(event.Name, target) {
				_ = addWatchPathOrParent(watcher, target)
			}
		}

		return
	}
	info, err := os.Stat(event.Name)
	if err != nil || !info.IsDir() {
		return
	}
	// A newly created .git directory is handled by the hub-root event, but
	// its internals are deliberately not watched recursively.
	if filepath.Base(event.Name) == ".git" {
		_ = watcher.Add(event.Name)
		return
	}
	_ = addWatchTree(watcher, event.Name)
}

func addWatchTree(watcher *fsnotify.Watcher, root string) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		if path != root && entry.Name() == ".git" {
			return filepath.SkipDir
		}
		return watcher.Add(path)
	})
}

func addGitMetadataWatch(watcher *fsnotify.Watcher, hub string) error {
	gitPath := filepath.Join(hub, ".git")
	info, err := os.Stat(gitPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		return watcher.Add(gitPath)
	}
	// A worktree can represent .git as a file. The hub root is already
	// watched, so there is nothing extra to add in that layout.
	return nil
}

func addWatchPathOrParent(watcher *fsnotify.Watcher, path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	for {
		info, statErr := os.Stat(path)
		switch {
		case statErr == nil:
			if info.IsDir() {
				return watcher.Add(path)
			}
			return watcher.Add(filepath.Dir(path))
		case !os.IsNotExist(statErr):
			return statErr
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil
		}
		path = parent
	}
}

func insideOrEqual(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func (w *hubWatcher) close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	watcher := w.fs
	w.mu.Unlock()
	if watcher != nil {
		_ = watcher.Close()
	}
}

func retryWatchCmd() tea.Cmd {
	return tea.Tick(watchRetry, func(time.Time) tea.Msg { return hubWatchRetryMsg{} })
}
