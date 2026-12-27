package webui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BubbleBubbleIce/skillsend/core"
)

func TestSkillOperationGuards(t *testing.T) {
	handler := New(t.TempDir(), nil).Handler()
	for _, path := range []string{
		"/api/backups/restore", "/api/backups/delete", "/api/hub/update-stream",
		"/api/skill/update", "/api/skill/delete", "/api/hub/prune-manifest",
		"/api/discover/refresh", "/api/discover/preview", "/api/discover/import",
	} {
		for _, tc := range []struct {
			host, header, content string
			want                  int
		}{
			{"localhost", "", "application/json", 403}, {"evil.example", "1", "application/json", 403}, {"localhost", "1", "text/plain", 415},
		} {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}"))
			req.Host = tc.host
			req.Header.Set("X-Skillberth-Request", tc.header)
			req.Header.Set("Content-Type", tc.content)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("%s got %d want %d", path, w.Code, tc.want)
			}
		}
	}
}

func TestSkillOperations(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	f := newWebFixture(t)
	remote := t.TempDir()
	initTestRepo(t, remote)
	writeTestFile(t, filepath.Join(remote, "part", "SKILL.md"), "remote")
	if _, err := core.CommitAll(remote, "initial"); err != nil {
		t.Fatal(err)
	}
	old := core.CacheRootOverride
	core.CacheRootOverride = t.TempDir()
	t.Cleanup(func() { core.CacheRootOverride = old })
	const preview = "/api/skill/upstream-preview?rel=grilling"
	if code, _ := f.get(t, preview); code != 409 {
		t.Fatal(code)
	}
	post := func(path string, body any, want int) opResponse {
		code, data := f.post(t, path, body)
		if code != want {
			t.Fatalf("%s: %d %s", path, code, data)
		}
		return decodeJSON[opResponse](t, data)
	}
	post("/api/upstream", map[string]any{"skill": "grilling", "source": remote, "ref": "main", "path": "part"}, 200)
	saved := post("/api/upstream", map[string]any{"skill": "grilling", "ref": "main"}, 200)
	sk, _ := findSnapshotSkill(*saved.State, "grilling")
	if sk.Upstream.Path != "part" || sk.Upstream.Source != remote || sk.Upstream.Ref != "main" {
		t.Fatal(sk)
	}
	payload := map[string]any{"skill": "grilling"}
	post("/api/skill/update", payload, 409)
	post("/api/skill/update", map[string]any{"skill": "grilling", "force": true}, 200)
	writeTestFile(t, filepath.Join(remote, "part", "SKILL.md"), "advance")
	if _, err := core.CommitAll(remote, "advance"); err != nil {
		t.Fatal(err)
	}
	code, data := f.get(t, preview)
	p := decodeJSON[core.UpstreamPreview](t, data)
	if code != 200 || len(p.Commits) != 1 || len(p.ChangedFiles) != 1 || !p.FastForward {
		t.Fatalf("%d %+v", code, p)
	}
	diffURL := "/api/skill/upstream-diff?rel=grilling&targetSha=" + p.TargetSha + "&path="
	code, data = f.get(t, diffURL+"SKILL.md")
	if code != 200 || !strings.Contains(decodeJSON[DiffResponse](t, data).Diff, "+advance") {
		t.Fatal(code, string(data))
	}
	for _, path := range []string{"", "../escape", ".DS_Store"} {
		if code, _ := f.get(t, diffURL+path); code != 400 {
			t.Fatal(path, code)
		}
	}
	code, data = f.get(t, "/api/skill/delete-plan?rel=grilling")
	d := decodeJSON[core.DeletePlan](t, data)
	if code != 200 || len(d.LinkedTargets) != 1 || len(d.DirtyFiles) != 1 {
		t.Fatal(code, d)
	}
	post("/api/skill/delete", payload, 409)
	// Whichever request acquires the lock first, the removed record must stay gone.
	t.Run("concurrent", func(t *testing.T) {
		t.Run("update", func(t *testing.T) {
			t.Parallel()
			code, data := f.post(t, "/api/skill/update", payload)
			if code != 200 && code != 409 {
				t.Fatal(code, string(data))
			}
		})
		t.Run("delete", func(t *testing.T) {
			t.Parallel()
			code, data := f.post(t, "/api/skill/delete", map[string]any{"skill": "grilling", "allowDirty": true})
			res := decodeJSON[opResponse](t, data)
			if code != 200 || len(res.State.Skills) != 1 || res.State.Targets[0].HubLinks != 0 {
				t.Fatal(code, string(data))
			}
		})
	})
	if _, err := os.Lstat(filepath.Join(f.targets[0], "grilling")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if m, err := core.LoadManifest(f.hub); err != nil || len(m.Skills) != 0 {
		t.Fatal(m, err)
	}
	post("/api/hub/prune-manifest", map[string]any{}, 200)
}

func TestUpdateStreamAndCancellation(t *testing.T) {
	f := newWebFixture(t)
	if err := core.SetUpstream(f.hub, "grilling", "grilling", core.UpstreamInput{Source: filepath.Join(t.TempDir(), "missing")}); err != nil {
		t.Fatal(err)
	}
	old := core.CacheRootOverride
	core.CacheRootOverride = t.TempDir()
	t.Cleanup(func() { core.CacheRootOverride = old })
	handler := New(f.hub, f.targets).Handler()
	request := func(ctx context.Context, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, "POST", "http://localhost/api/hub/"+path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Skillberth-Request", "1")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	w := request(t.Context(), "update-stream")
	if !w.Flushed || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/x-ndjson") {
		t.Fatal(w.Header())
	}
	dec := json.NewDecoder(w.Body)
	for _, stage := range []string{"hub", "updating", "saving", "done"} {
		var e struct {
			Type, Stage, Name string
			Report            *UpdateReport
			State             *Snapshot
		}
		if err := dec.Decode(&e); err != nil {
			t.Fatal(err)
		}
		if stage == "done" {
			if e.Type != "done" || e.State == nil || e.Report.Counts.Failed != 1 {
				t.Fatal(e)
			}
		} else if e.Type != "progress" || e.Stage != stage || stage == "updating" && e.Name != "grilling" {
			t.Fatal(e)
		}
	}
	// Make git clone signal that it has started before cancelling the request.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(`#!/bin/sh
[ "$1" = clone ] || exit 1
echo running > "$STARTED"
exec /bin/sleep 10
`), 0755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"update", "update-stream", "staleness"} {
		t.Run(path, func(t *testing.T) {
			started := filepath.Join(t.TempDir(), "started")
			t.Setenv("STARTED", started)
			t.Setenv("PATH", bin)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			finished := make(chan *httptest.ResponseRecorder, 1)
			go func() { finished <- request(ctx, path) }()
			deadline := time.After(3 * time.Second)
			for {
				if _, err := os.Stat(started); err == nil {
					break
				}
				select {
				case <-deadline:
					t.Fatal("git clone did not start")
				case <-time.After(10 * time.Millisecond):
				}
			}
			cancel()
			select {
			case got := <-finished:
				if strings.Contains(got.Body.String(), `"done"`) || path != "update-stream" && got.Code != 499 {
					t.Fatal(path, got.Code, got.Body.String())
				}
			case <-deadline:
				t.Fatal("cancelled request did not finish")
			}
		})
	}
	w = request(t.Context(), "update")
	if w.Code != 200 || decodeJSON[opResponse](t, w.Body.Bytes()).Report.Counts.Failed != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestBackupAPI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	f := newWebFixture(t)
	if code, data := f.post(t, "/api/skill/delete", map[string]any{"skill": "grilling", "allowDirty": true}); code != 200 {
		t.Fatal(code, string(data))
	}
	code, data := f.get(t, "/api/backups")
	list := decodeJSON[[]core.Backup](t, data)
	if code != 200 || len(list) != 1 || list[0].SkillRel != "grilling" {
		t.Fatal(code, string(data))
	}
	payload := map[string]string{"id": list[0].ID}
	code, data = f.get(t, "/api/backups/files?id="+list[0].ID)
	if code != 200 || !strings.Contains(string(data), "SKILL.md") {
		t.Fatal(code, string(data))
	}
	code, data = f.post(t, "/api/backups/restore", payload)
	if code != 200 || len(decodeJSON[opResponse](t, data).State.Skills) != 2 {
		t.Fatal(code, string(data))
	}
	if code, data := f.post(t, "/api/backups/restore", payload); code != 409 {
		t.Fatal(code, string(data))
	}
	if code, data := f.post(t, "/api/backups/delete", payload); code != 200 {
		t.Fatal(code, string(data))
	}
	if code, data := f.get(t, "/api/backups"); code != 200 || len(decodeJSON[[]core.Backup](t, data)) != 0 {
		t.Fatal(code, string(data))
	}
}
