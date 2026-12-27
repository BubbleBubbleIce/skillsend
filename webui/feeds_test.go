package webui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/BubbleBubbleIce/skillsend/core"
)

func TestFeedsAPI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	f := newWebFixture(t)
	var calls atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/invalid" {
			fmt.Fprint(w, `{"skills":[]}`)
			return
		}
		fmt.Fprint(w, `{"version":1,"skills":[{"id":"k","name":"demo","source":"https://example.com/demo"}]}`)
	}))
	defer remote.Close()
	post := func(suffix string, body any, want int) []byte {
		t.Helper()
		status, data := f.post(t, "/api/feeds"+suffix, body)
		if status != want {
			t.Fatalf("%s %d, wanted %d: %s", suffix, status, want, data)
		}
		return data
	}
	status, data := f.get(t, "/api/feeds")
	if status != 200 {
		t.Fatalf("list: %d %s", status, data)
	}
	initial := decodeJSON[core.FeedList](t, data)
	post("/test", map[string]string{"url": "file:///tmp/file"}, 400)
	post("/test", map[string]string{"url": remote.URL + "/invalid"}, 400)
	if tested := decodeJSON[map[string]int](t, post("/test", map[string]string{"url": remote.URL}, 200)); tested["count"] != 1 {
		t.Fatalf("test count: %v", tested)
	}
	if _, err := os.Stat(filepath.Join(f.hub, "feeds.toml")); !os.IsNotExist(err) {
		t.Fatal("test saved configuration")
	}
	change := core.FeedChange{Action: "add", Name: "example", URL: remote.URL, Revision: initial.Revision}
	added := decodeJSON[core.FeedList](t, post("", change, 200))
	if len(added.Feeds) != 2 || !added.Feeds[1].Enabled || added.Feeds[1].Count != 0 || calls.Load() != 2 {
		t.Fatalf("add: %+v", added)
	}
	post("", change, 409)
	post("/refresh", map[string]any{"revision": added.Revision, "index": 1, "url": remote.URL}, 400)
	post("/refresh", map[string]any{"revision": initial.Revision, "index": 1}, 409)
	fresh := decodeJSON[core.FeedList](t, post("/refresh", map[string]any{"revision": added.Revision, "index": 1}, 200))
	if fresh.Feeds[1].Count != 1 || calls.Load() != 3 {
		t.Fatalf("refresh: %+v", fresh)
	}
	toggled := decodeJSON[core.FeedList](t, post("", core.FeedChange{Action: "toggle", Index: 1, Revision: fresh.Revision}, 200))
	if toggled.Feeds[1].Enabled || toggled.Feeds[1].Count != 1 {
		t.Fatalf("toggle: %+v", toggled)
	}
	_, data = f.get(t, "/api/discover")
	if got := decodeJSON[discoverResponse](t, data); len(got.Feeds) != 1 {
		t.Fatalf("disabled feed visible: %+v", got.Feeds)
	}
	writeTestFile(t, filepath.Join(f.hub, "demo", "SKILL.md"), "# Demo")
	removed := decodeJSON[core.FeedList](t, post("", core.FeedChange{Action: "remove", Index: 1, Revision: toggled.Revision}, 200))
	if len(removed.Feeds) != 1 || calls.Load() != 3 {
		t.Fatalf("remove: %+v", removed)
	}
	if body, err := os.ReadFile(filepath.Join(f.hub, "demo", "SKILL.md")); err != nil || string(body) != "# Demo" {
		t.Fatal("remove touched Hub Skill")
	}
}
