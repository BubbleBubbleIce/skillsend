package webui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/BubbleBubbleIce/skillsend/core"
)

func TestDiscover(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	f := newWebFixture(t)
	const source = "https://example.org/team/skills"
	remote := t.TempDir()
	initTestRepo(t, remote)
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+remote+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", source)
	const body = "---\nname: demo\n---\n# Demo\n<script>alert(1)</script>"
	writeTestFile(t, filepath.Join(remote, "collection", "demo", "SKILL.md"), body)
	writeTestFile(t, filepath.Join(remote, "collection", "demo", "script.py"), "pass")
	if _, err := core.CommitAll(remote, "initial"); err != nil {
		t.Fatal(err)
	}
	var changed atomic.Bool
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := "collection/demo"
		if changed.Load() {
			path = "collection/other"
		}
		json.NewEncoder(w).Encode(map[string]any{"version": 1, "skills": []core.CatalogSkill{
			{ID: "1", Name: "demo", Source: source, Path: path},
			{ID: "2", Name: "second", Source: source},
			{ID: "3", Name: "grilling", Source: source, Path: "tools/grilling"},
			{ID: "4", Name: "taken", Source: source},
			{ID: "5", Name: "grilling", Source: source, Path: "tools/grilling", Ref: "release"},
		}})
	}))
	defer feed.Close()
	writeTestFile(t, filepath.Join(f.hub, "feeds.toml"), fmt.Sprintf("builtin=false\n[[feeds]]\nname='team'\nurl='%s'\n", feed.URL))
	writeTestFile(t, filepath.Join(f.hub, "taken"), "untouched")
	if err := core.SetUpstream(f.hub, "grilling", "grilling", core.UpstreamInput{Source: source + ".git", Path: "tools/grilling"}); err != nil {
		t.Fatal(err)
	}
	post := func(action string, data any, want int) []byte {
		t.Helper()
		status, got := f.post(t, "/api/discover/"+action, data)
		if status != want {
			t.Fatalf("%s: got %d, want %d: %s", action, status, want, got)
		}
		return got
	}
	read := func() discoverResponse {
		t.Helper()
		code, data := f.get(t, "/api/discover")
		if code != 200 {
			t.Fatalf("discover: %d %s", code, data)
		}
		return decodeJSON[discoverResponse](t, data)
	}
	if len(read().Skills) != 0 {
		t.Fatal("custom feed fetched before refresh")
	}
	post("refresh", map[string]string{"url": feed.URL}, 400)
	post("preview", map[string]string{"source": source}, 400)
	post("preview", map[string]string{"key": "unknown"}, 409)
	items := decodeJSON[discoverResponse](t, post("refresh", struct{}{}, 200)).Skills
	if len(items) != 5 || items[0].Status != "available" || items[1].Status != "conflict" ||
		items[2].Status != "installed" || items[2].Rel != "grilling" || !containsString(items[2].Enabled, "0") ||
		items[3].Status != "conflict" || items[4].Status != "conflict" {
		t.Fatalf("Hub status: %+v", items)
	}
	req := map[string]string{"key": items[0].Key}
	post("import", req, 400)
	preview := decodeJSON[core.RemoteSkillPreview](t, post("preview", req, 200))
	if preview.Body != body || len(preview.Files) != 2 || !preview.Files[1].IsScript {
		t.Fatalf("preview: %+v", preview)
	}
	req["head"] = preview.Head
	changed.Store(true)
	post("refresh", struct{}{}, 200)
	post("import", req, 409)
	changed.Store(false)
	post("refresh", struct{}{}, 200)
	writeTestFile(t, filepath.Join(remote, "README"), "new head")
	if _, err := core.CommitAll(remote, "advance"); err != nil {
		t.Fatal(err)
	}
	post("import", req, 409)
	if _, err := os.Lstat(filepath.Join(f.hub, "demo")); !os.IsNotExist(err) {
		t.Fatal("stale preview wrote to the Hub")
	}
	delete(req, "head")
	req["head"] = decodeJSON[core.RemoteSkillPreview](t, post("preview", req, 200)).Head
	result := decodeJSON[opResponse](t, post("import", req, 200))
	sk, ok := findSnapshotSkill(*result.State, "demo")
	if !ok || len(sk.Enabled) != 0 || sk.Upstream.Synced != req["head"] || result.Rel != "demo" || read().Skills[0].Status != "installed" {
		t.Fatalf("unexpected import: %+v", result)
	}
	post("import", req, 409)
}

func TestDiscoverSetupAndRefreshGuards(t *testing.T) {
	s := New("", nil)
	h := s.Handler()
	check := func(method, path, body string, want int) {
		t.Helper()
		req := httptest.NewRequest(method, "http://localhost/api/discover"+path, strings.NewReader(body))
		req.Header.Set("X-Skillberth-Request", "1")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want || !strings.Contains(w.Header().Get("Content-Security-Policy"), "connect-src 'self'") {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
	}
	check("GET", "", "", 409)
	check("GET", "/preview", "", 405)
	check("POST", "/refresh", "{}", 409)
	check("POST", "/preview", `{"key":"unknown"}`, 409)
	check("POST", "/import", `{"head":"abc","key":"unknown"}`, 409)
	s.hub = t.TempDir()
	s.refreshFeeds.Lock()
	defer s.refreshFeeds.Unlock()
	check("POST", "/refresh", "{}", 409)
	check("GET", "", "", 200)
}
