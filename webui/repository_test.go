package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BubbleBubbleIce/skillsend/core"
)

type cancelAfterItem struct {
	*httptest.ResponseRecorder
	cancel context.CancelFunc
}

func (w *cancelAfterItem) Flush() { w.cancel() }

func TestRepositoryAPI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	f := newWebFixture(t)
	const source = "https://example.org/my-collection"
	remote := t.TempDir()
	initTestRepo(t, remote)
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+remote+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", source)
	for _, name := range []string{"grilling", "second", "a", "b", "c", "d", "e"} {
		writeTestFile(t, filepath.Join(remote, "skills", ".curated", name, "SKILL.md"), name)
	}
	if _, err := core.CommitAll(remote, "collection"); err != nil {
		t.Fatal(err)
	}
	if err := core.SetUpstream(f.hub, "grilling", "grilling", core.UpstreamInput{Source: source + ".git", Path: "skills/.curated/grilling"}); err != nil {
		t.Fatal(err)
	}
	post := func(action string, req any, want int) []byte {
		t.Helper()
		code, data := f.post(t, "/api/repository/"+action, req)
		if code != want {
			t.Fatalf("%s: got %d expected %d: %s", action, code, want, data)
		}
		return data
	}
	post("scan", map[string]string{"source": "file:///tmp/repo"}, http.StatusBadRequest)
	scan := decodeJSON[struct {
		Head   string
		Skills []discoverItem
	}](t, post("scan", map[string]string{"source": source}, 200))
	if len(scan.Skills) != 7 || scan.Skills[0].Status != "available" || scan.Skills[5].Status != "installed" || scan.Skills[6].Status != "conflict" {
		t.Fatalf("bad statuses %+v", scan.Skills)
	}
	var selection []repositorySelection
	for _, item := range scan.Skills[:5] {
		req := core.ImportSkillRequest{Name: item.Name, Source: source, Path: item.Path, TargetSha: scan.Head}
		p := decodeJSON[struct{ FileToken, Head, Body string }](t, post("preview", req, 200))
		if p.Head != scan.Head || p.Body != item.Name || p.FileToken == "" {
			t.Fatalf("bad review %+v", p)
		}
		selection = append(selection, repositorySelection{item.Name, item.Path, p.FileToken})
	}
	batch := map[string]any{"source": source, "head": scan.Head, "skills": selection[:3]}
	selection[2].Path = "skills/.curated/d"
	post("import", batch, http.StatusConflict)
	if _, err := os.Stat(filepath.Join(f.hub, "a")); !os.IsNotExist(err) {
		t.Fatal("wrote a before preflight completed")
	}
	selection[2].Path = "skills/.curated/c"
	writeTestFile(t, filepath.Join(f.hub, "b"), "unaltered")
	got := string(post("import", batch, 200))
	if strings.Count(got, `"type":"progress"`) != 3 || !strings.Contains(got, `"type":"done"`) ||
		!strings.Contains(got, `"rel":"a"`) || !strings.Contains(got, `"rel":"c"`) || !strings.Contains(got, "未覆盖") {
		t.Fatalf("unexpected stream: %s", got)
	}
	if data, err := os.ReadFile(filepath.Join(f.hub, "b")); err != nil || string(data) != "unaltered" {
		t.Fatal("overwrote conflict")
	}
	if _, err := os.Stat(filepath.Join(f.hub, "d")); !os.IsNotExist(err) {
		t.Fatal("imported unselected skill")
	}

	// Disconnect immediately after the first streamed result. Completed
	// imports must stay published, and no further item may be started.
	batch["skills"] = selection[3:]
	payload, err := json.Marshal(batch)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := &cancelAfterItem{httptest.NewRecorder(), cancel}
	request := httptest.NewRequestWithContext(ctx, "POST", "/api/repository/import", bytes.NewReader(payload))
	New(f.hub, f.targets).handleRepositoryImport(w, request)
	if !strings.Contains(w.Body.String(), `"rel":"d"`) || strings.Contains(w.Body.String(), `"type":"done"`) {
		t.Fatalf("unexpected cancellation result: %s", w.Body)
	}
	if _, err := os.Stat(filepath.Join(f.hub, "e")); !os.IsNotExist(err) {
		t.Fatal("imported after cancellation")
	}
	writeTestFile(t, filepath.Join(remote, "skills", ".curated", "e", "SKILL.md"), "new")
	if _, err := core.CommitAll(remote, "changed"); err != nil {
		t.Fatal(err)
	}
	batch["skills"] = selection[4:]
	if body := string(post("import", batch, 200)); !strings.Contains(body, "上游提交已变化") {
		t.Fatalf("accepted stale review: %s", body)
	}
}
