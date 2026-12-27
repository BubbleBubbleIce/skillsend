package core

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFeedEditing(t *testing.T) {
	hub := catalogHub(t)
	path := filepath.Join(hub, "feeds.toml")
	get := func() FeedList {
		t.Helper()
		list, err := ListFeeds(t.Context(), hub, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		return list
	}
	save := func(change FeedChange) {
		t.Helper()
		change.Revision = get().Revision
		if err := SaveFeed(hub, change); err != nil {
			t.Fatal(err)
		}
	}
	before := get()
	if len(before.Feeds) != 1 || !before.Feeds[0].Enabled || before.Feeds[0].Count == 0 {
		t.Fatalf("initial feeds %+v", before)
	}
	save(FeedChange{Action: "add", Name: "team", URL: "https://example.com/catalog"})
	if err := SaveFeed(hub, FeedChange{Revision: before.Revision, Action: "remove", Index: 1}); !errors.Is(err, ErrFeedsChanged) {
		t.Fatalf("stale add: %v", err)
	}
	save(FeedChange{Action: "remove", Index: 1})
	if len(get().Feeds) != 1 {
		t.Fatal("removed feed still visible")
	}
	const original = "# root\r\nopt = 1\r\n  [[feeds]]  # team\r\nname = 'team' # preserved\r\nurl='https://example.org/index#x'\r\ncustom = [1,2]\r\n# next\r\n[[feeds]]\r\nname = 'two'\r\nurl='https://example.org/2'\r\nenabled = false # disabled\r\n[other]\r\nkeep = 9"
	writeFile(t, path, original)
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	save(FeedChange{Action: "toggle"})
	save(FeedChange{Action: "toggle", Index: 1})
	save(FeedChange{Action: "toggle", Index: 2})
	save(FeedChange{Action: "edit", Index: 1, Name: "end \" # 测试", URL: "https://example.org/new"})
	got := get()
	if got.Feeds[0].Enabled || got.Feeds[1].Enabled || !got.Feeds[2].Enabled || got.Feeds[1].Name != "end \" # 测试" {
		t.Fatalf("toggles/edit %+v", got)
	}
	show := func(parts ...string) {
		t.Helper()
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range parts {
			if !strings.Contains(string(body), p) {
				t.Fatalf("lost %q in %s", p, body)
			}
		}
		if !strings.Contains(string(body), "\r\n") || strings.Contains(strings.ReplaceAll(string(body), "\r\n", ""), "\n") {
			t.Fatalf("changed newline style %q", body)
		}
	}
	show("# root", "opt = 1", " # preserved", "# next", "custom = [1,2]", "enabled = true # disabled", "[other]\r\nkeep = 9")
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0600 {
		t.Errorf("lost mode %v, %v", fi, err)
	}
	for _, bad := range []FeedChange{
		{Action: "add", Name: "two", URL: "https://example.org"},
		{Action: "add", Name: "builtin", URL: "https://example.org"},
		{Action: "add", Name: "", URL: "https://example.org"},
		{Action: "add", Name: "foo", URL: "file:///tmp/test"},
		{Action: "edit", Index: 1, Name: "another", URL: "https://bad:user@example.org"},
		{Action: "remove", Index: 0},
		{Action: "toggle", Index: -1},
		{Action: "toggle", Index: 3},
		{Action: "other"},
	} {
		bad.Revision = got.Revision
		if err := SaveFeed(hub, bad); err == nil || get().Revision != got.Revision {
			t.Errorf("unexpected save %+v %v", bad, err)
		}
	}
	save(FeedChange{Action: "remove", Index: 1})
	show("# root", "# next", "name = 'two'", "[other]\r\nkeep = 9")
	writeFile(t, path, original)
	if err := SaveFeed(hub, FeedChange{Action: "toggle", Revision: got.Revision}); !errors.Is(err, ErrFeedsChanged) {
		t.Fatal(err)
	}
	show(original)
}

func TestFeedSingleRefresh(t *testing.T) {
	hub := catalogHub(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/one" {
			t.Error("wrong feed fetched")
		}
		if calls.Add(1) > 2 {
			fmt.Fprint(w, `{"version":2}`)
		} else {
			fmt.Fprint(w, catalogJSON)
		}
	}))
	defer srv.Close()
	writeFile(t, filepath.Join(hub, "feeds.toml"), fmt.Sprintf("[[feeds]]\nname='one'\nurl='%s/one'\n[[feeds]]\nname='two'\nurl='%s/two'\n", srv.URL, srv.URL))
	list, err := ListFeeds(t.Context(), hub, "", 0)
	if err != nil || calls.Load() != 0 {
		t.Fatal(err)
	}
	if count, err := TestFeed(t.Context(), srv.URL+"/one"); err != nil || count != 1 {
		t.Fatalf("test %d %v", count, err)
	}
	local, err := Discover(t.Context(), hub, false)
	if err != nil || local.Feeds[1].FetchedAt != "" {
		t.Fatalf("test touched cache %v %+v", err, local)
	}
	if _, err := ListFeeds(t.Context(), hub, "bad", 1); !errors.Is(err, ErrFeedsChanged) {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		list, err = ListFeeds(t.Context(), hub, list.Revision, 1)
		if err != nil || list.Feeds[1].Count != 1 || list.Feeds[1].FetchedAt == "" || (list.Feeds[1].LastError != "") != (i == 1) {
			t.Fatalf("refresh %d: %+v %v", i, list, err)
		}
	}
	if calls.Load() != 3 {
		t.Fatalf("requests: %d", calls.Load())
	}
	if err := SaveFeed(hub, FeedChange{Action: "toggle", Index: 1, Revision: list.Revision}); err != nil {
		t.Fatal(err)
	}
	list, err = ListFeeds(t.Context(), hub, "", 0)
	if err != nil || list.Feeds[1].Enabled || list.Feeds[1].Count != 1 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if _, err = ListFeeds(t.Context(), hub, list.Revision, 1); err == nil {
		t.Fatal("refreshed disabled feed")
	}
}

func TestFeedPreservesUnsupportedFiles(t *testing.T) {
	hub := catalogHub(t)
	path := filepath.Join(hub, "feeds.toml")
	target := filepath.Join(t.TempDir(), "target")
	writeFile(t, target, "# external")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := ListFeeds(t.Context(), hub, "", 0); err == nil {
		t.Fatal("read through symlink")
	}
	if err := SaveFeed(hub, FeedChange{Revision: "missing", Action: "toggle"}); err == nil {
		t.Fatal("overwrote symlink")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	const original = "feeds = [{name='team',url='https://example.com'}]"
	writeFile(t, path, original)
	list, err := ListFeeds(t.Context(), hub, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveFeed(hub, FeedChange{Revision: list.Revision, Action: "toggle", Index: 1}); err == nil {
		t.Fatal("corrupted inline syntax")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != original {
		t.Errorf("changed %s", got)
	}
}
