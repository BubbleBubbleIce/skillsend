package webui

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BubbleBubbleIce/skillsend/core"
)

type webFixture struct {
	hub     string
	targets []string
	srv     *httptest.Server
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func testSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func newWebFixture(t *testing.T) *webFixture {
	t.Helper()
	root := t.TempDir()
	hub := filepath.Join(root, "hub")
	agents := filepath.Join(root, ".agents", "skills")
	claude := filepath.Join(root, ".claude", "skills")
	for _, dir := range []string{hub, agents, claude} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(hub, "grilling", "SKILL.md"),
		"---\nname: Grilling\ndescription: Stress-test a plan before committing.\n---\n\n# Grilling\n\nBe **bold** and ask the smallest question.\n\n<script>alert('xss')</script>\n")
	writeTestFile(t, filepath.Join(hub, "nested", "second", "SKILL.md"),
		"---\nname: Second\ndescription: A nested skill.\n---\n\n# Second\n")
	writeTestFile(t, filepath.Join(agents, "foreign", "SKILL.md"), "# Foreign\n")
	testSymlink(t, filepath.Join(hub, "grilling"), filepath.Join(agents, "grilling"))
	testSymlink(t, filepath.Join(root, "gone"), filepath.Join(claude, "old-link"))

	srv := httptest.NewServer(New(hub, []string{agents, claude}).Handler())
	t.Cleanup(srv.Close)
	return &webFixture{hub: hub, targets: []string{agents, claude}, srv: srv}
}

func (f *webFixture) get(t *testing.T, path string) (int, []byte) {
	t.Helper()
	resp, err := f.srv.Client().Get(f.srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

func (f *webFixture) post(t *testing.T, path string, payload any) (int, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(payload); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, f.srv.URL+path, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Skillberth-Request", "1")
	resp, err := f.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

func decodeJSON[T any](t *testing.T, body []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode JSON: %v\n%s", err, body)
	}
	return out
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func findSnapshotSkill(snap Snapshot, rel string) (SkillView, bool) {
	for _, skill := range snap.Skills {
		if skill.Rel == rel {
			return skill, true
		}
	}
	return SkillView{}, false
}

func TestStateEndpointProjectsCoreState(t *testing.T) {
	f := newWebFixture(t)
	status, body := f.get(t, "/api/state")
	if status != http.StatusOK {
		t.Fatalf("status = %d: %s", status, body)
	}
	snap := decodeJSON[Snapshot](t, body)
	if len(snap.Skills) != 2 || len(snap.Targets) != 2 {
		t.Fatalf("unexpected snapshot: %d skills, %d targets", len(snap.Skills), len(snap.Targets))
	}
	if snap.Targets[0].Label != "Agents" || snap.Targets[1].Label != "Claude" {
		t.Fatalf("target labels = %q, %q", snap.Targets[0].Label, snap.Targets[1].Label)
	}
	grilling, ok := findSnapshotSkill(snap, "grilling")
	if !ok {
		t.Fatal("grilling missing")
	}
	if grilling.Label != "Grilling" || !strings.Contains(grilling.Description, "Stress-test") {
		t.Fatalf("skill metadata = %+v", grilling)
	}
	if !containsString(grilling.Enabled, "0") || containsString(grilling.Enabled, "1") {
		t.Fatalf("enabled = %v", grilling.Enabled)
	}
	if snap.Targets[0].HubLinks != 1 || snap.Targets[0].ForeignDirs != 1 || snap.Targets[1].Broken != 1 {
		t.Fatalf("target counts = %+v / %+v", snap.Targets[0], snap.Targets[1])
	}
}

func TestSkillDetailRendersMarkdownAndStripsFrontmatter(t *testing.T) {
	f := newWebFixture(t)
	status, body := f.get(t, "/api/skill?rel=grilling")
	if status != http.StatusOK {
		t.Fatalf("status = %d: %s", status, body)
	}
	detail := decodeJSON[DetailResponse](t, body)
	if !strings.Contains(detail.HTML, "<h1>Grilling</h1>") {
		t.Fatalf("heading missing from rendered HTML: %s", detail.HTML)
	}
	if !strings.Contains(detail.HTML, "<strong>bold</strong>") {
		t.Fatalf("bold missing from rendered HTML: %s", detail.HTML)
	}
	if strings.Contains(detail.HTML, "<script") {
		t.Fatalf("raw HTML must not pass through: %s", detail.HTML)
	}
	if strings.Contains(detail.HTML, "description: Stress-test") {
		t.Fatalf("frontmatter should not render as document text: %s", detail.HTML)
	}
	if !strings.Contains(detail.Content, "description: Stress-test") {
		t.Fatal("raw content should stay intact for copy/debug purposes")
	}
	if detail.Bytes == 0 {
		t.Fatal("bytes should be reported")
	}

	status, _ = f.get(t, "/api/skill?rel=missing")
	if status != http.StatusNotFound {
		t.Fatalf("missing skill status = %d", status)
	}
}

func TestLinkEndpointEnablesAndDisables(t *testing.T) {
	f := newWebFixture(t)
	status, body := f.post(t, "/api/link", map[string]any{
		"skill": "nested/second", "target": "1", "enabled": true,
	})
	if status != http.StatusOK {
		t.Fatalf("enable: %d %s", status, body)
	}
	var res opResponse
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatal(err)
	}
	second, ok := findSnapshotSkill(*res.State, "nested/second")
	if !ok || !containsString(second.Enabled, "1") {
		t.Fatalf("skill not enabled in response: %+v", second)
	}
	link := filepath.Join(f.targets[1], "second")
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("link was not created as a symlink")
	}
	if got, _ := os.Readlink(link); got != filepath.Join(mustEval(t, f.hub), "nested", "second") {
		t.Fatalf("link target = %q", got)
	}

	status, body = f.post(t, "/api/link", map[string]any{
		"skill": "nested/second", "target": "1", "enabled": false,
	})
	if status != http.StatusOK {
		t.Fatalf("disable: %d %s", status, body)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("link should be gone after disable, err=%v", err)
	}

	// A real directory at the destination is never overwritten.
	if err := os.MkdirAll(filepath.Join(f.targets[1], "grilling"), 0o755); err != nil {
		t.Fatal(err)
	}
	status, body = f.post(t, "/api/link", map[string]any{
		"skill": "grilling", "target": "1", "enabled": true,
	})
	if status != http.StatusConflict {
		t.Fatalf("conflict status = %d: %s", status, body)
	}
	if info, err := os.Lstat(filepath.Join(f.targets[1], "grilling")); err != nil || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("foreign directory was touched: %v %v", info, err)
	}
}

func mustEval(t *testing.T, path string) string {
	t.Helper()
	out, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAdoptAndRemoveLinkEndpoints(t *testing.T) {
	f := newWebFixture(t)

	status, body := f.post(t, "/api/targets/adopt", map[string]any{
		"target": "0", "entry": "foreign",
	})
	if status != http.StatusOK {
		t.Fatalf("adopt: %d %s", status, body)
	}
	if _, err := os.Stat(filepath.Join(f.hub, "foreign", "SKILL.md")); err != nil {
		t.Fatalf("skill was not moved into hub: %v", err)
	}
	if info, err := os.Lstat(filepath.Join(f.targets[0], "foreign")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("adopted entry should become a symlink: %v %v", info, err)
	}
	var res opResponse
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatal(err)
	}
	if _, ok := findSnapshotSkill(*res.State, "foreign"); !ok {
		t.Fatal("adopted skill missing from response state")
	}

	status, body = f.post(t, "/api/targets/remove-link", map[string]any{
		"target": "1", "entry": "old-link",
	})
	if status != http.StatusOK {
		t.Fatalf("remove broken link: %d %s", status, body)
	}
	if _, err := os.Lstat(filepath.Join(f.targets[1], "old-link")); !os.IsNotExist(err) {
		t.Fatal("broken link should be removed")
	}

	// Hub links may not be removed through the foreign-link endpoint.
	before, _ := os.Readlink(filepath.Join(f.targets[0], "grilling"))
	status, body = f.post(t, "/api/targets/remove-link", map[string]any{
		"target": "0", "entry": "grilling",
	})
	if status != http.StatusConflict {
		t.Fatalf("removing hub link status = %d: %s", status, body)
	}
	after, _ := os.Readlink(filepath.Join(f.targets[0], "grilling"))
	if before != after {
		t.Fatal("refused removal changed the hub link")
	}
}

func TestSafetyGuards(t *testing.T) {
	f := newWebFixture(t)
	req, err := http.NewRequest(http.MethodGet, f.srv.URL+"/api/state", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "evil.example"
	resp, err := f.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Host status = %d", resp.StatusCode)
	}

	req, err = http.NewRequest(http.MethodPost, f.srv.URL+"/api/link", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err = f.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing local request header status = %d", resp.StatusCode)
	}
}

func TestSetupModeAndPersistenceAdapter(t *testing.T) {
	root := t.TempDir()
	hubDir := filepath.Join(root, "new-hub")
	if err := os.MkdirAll(hubDir, 0o755); err != nil {
		t.Fatal(err)
	}
	var saved string
	server := NewWithSetup("", []string{filepath.Join(root, ".agents", "skills")}, SetupOptions{
		SuggestedHub: hubDir,
		Reason:       "no hub configured",
		Save: func(path string) error {
			saved = path
			return nil
		},
	})
	srv := httptest.NewServer(server.Handler())
	t.Cleanup(srv.Close)

	resp, err := srv.Client().Get(srv.URL + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("unconfigured state status = %d: %s", resp.StatusCode, body)
	}
	payload := decodeJSON[errorResponse](t, body)
	if !payload.NeedsSetup || payload.SuggestedHub != hubDir || payload.SetupReason != "no hub configured" {
		t.Fatalf("setup payload = %+v", payload)
	}

	post := func(payload any) (int, []byte) {
		var buf bytes.Buffer
		if err := json.NewEncoder(&buf).Encode(payload); err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/setup", &buf)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Skillberth-Request", "1")
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, body
	}

	status, body := post(map[string]any{"hub": filepath.Join(root, "missing")})
	if status != http.StatusBadRequest {
		t.Fatalf("missing path status = %d: %s", status, body)
	}
	if saved != "" {
		t.Fatal("Save must not be called for an invalid path")
	}

	status, body = post(map[string]any{"hub": hubDir})
	if status != http.StatusOK {
		t.Fatalf("setup status = %d: %s", status, body)
	}
	if saved != hubDir {
		t.Fatalf("saved = %q, want %q", saved, hubDir)
	}
	configured := decodeJSON[opResponse](t, body)
	if configured.State == nil || len(configured.State.Skills) != 0 {
		t.Fatalf("setup response state missing: %s", body)
	}
	status, _ = post(map[string]any{"hub": hubDir})
	if status != http.StatusConflict {
		t.Fatalf("second setup status = %d", status)
	}
}

func initTestRepo(t *testing.T, dir string) {
	t.Helper()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-b", "main")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
}

func TestCommitScopeIsReviewedBeforeCommit(t *testing.T) {
	root := t.TempDir()
	hub := filepath.Join(root, "hub")
	targets := []string{filepath.Join(root, ".agents", "skills"), filepath.Join(root, ".claude", "skills")}
	for _, dir := range append([]string{hub}, targets...) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTestFile(t, filepath.Join(hub, "demo", "SKILL.md"), "---\nname: Demo\n---\n\n# Demo\n")
	initTestRepo(t, hub)
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-m", "initial"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = hub
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	writeTestFile(t, filepath.Join(hub, "demo", "SKILL.md"), "---\nname: Demo\n---\n\n# Demo\n\nchanged\n")
	writeTestFile(t, filepath.Join(hub, "notes.md"), "new file\n")

	srv := httptest.NewServer(New(hub, targets).Handler())
	t.Cleanup(srv.Close)
	get := func(path string) (int, []byte) {
		resp, err := srv.Client().Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, body
	}
	post := func(payload any) (int, []byte) {
		var buf bytes.Buffer
		if err := json.NewEncoder(&buf).Encode(payload); err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/hub/commit", &buf)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Skillberth-Request", "1")
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, body
	}

	status, body := get("/api/hub/scope")
	if status != http.StatusOK {
		t.Fatalf("scope: %d %s", status, body)
	}
	var scopeRes struct {
		Scope []ChangeView `json:"scope"`
	}
	if err := json.Unmarshal(body, &scopeRes); err != nil {
		t.Fatal(err)
	}
	if len(scopeRes.Scope) != 2 {
		t.Fatalf("scope = %+v", scopeRes.Scope)
	}
	before, _ := core.HeadSha(hub)

	status, body = post(map[string]any{"message": "wrong scope", "scope": []ChangeView{}})
	if status != http.StatusConflict {
		t.Fatalf("stale scope status = %d: %s", status, body)
	}
	var changed errorResponse
	if err := json.Unmarshal(body, &changed); err != nil {
		t.Fatal(err)
	}
	if len(changed.Scope) != 2 {
		t.Fatalf("409 should return the current scope, got %+v", changed)
	}
	if head, _ := core.HeadSha(hub); head != before {
		t.Fatal("commit happened despite a stale reviewed scope")
	}

	status, body = post(map[string]any{"message": "update demo", "scope": scopeRes.Scope})
	if status != http.StatusOK {
		t.Fatalf("commit: %d %s", status, body)
	}
	after, _ := core.HeadSha(hub)
	if after == before {
		t.Fatal("commit did not advance HEAD")
	}
	status, body = get("/api/state")
	if status != http.StatusOK {
		t.Fatalf("state after commit: %d", status)
	}
	snap := decodeJSON[Snapshot](t, body)
	if len(snap.Changes) != 0 {
		t.Fatalf("changes after commit = %d", len(snap.Changes))
	}
}
