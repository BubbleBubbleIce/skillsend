package webui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BubbleBubbleIce/skillsend/core"
)

func filePost(t *testing.T, srv *Server, payload fileRequest, want int) []byte {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "http://localhost/api/skill/files", bytes.NewReader(body))
	r.Header.Set("X-Skillberth-Request", "1")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%+v: got %d, want %d: %.256s", payload, w.Code, want, w.Body)
	}
	return w.Body.Bytes()
}

func TestLocalSkillFiles(t *testing.T) {
	hub := t.TempDir()
	const rel = "collection/demo"
	dir := filepath.Join(hub, rel)
	const md = "---\nname: Demo\n---\n# Demo\n\n![cover](https://example.com/image) [link](/api/state) <https://example.com>\n\n<script>alert(1)</script>"
	writeTestFile(t, filepath.Join(dir, "SKILL.md"), md)
	writeTestFile(t, filepath.Join(dir, "scripts/demo.py"), "print(1)")
	writeTestFile(t, filepath.Join(dir, ".git/config"), "private")
	writeTestFile(t, filepath.Join(dir, "large.txt"), strings.Repeat("A", 1<<20+1))
	writeTestFile(t, filepath.Join(dir, "binary.bin"), "abc\x00def")
	writeTestFile(t, filepath.Join(dir, "control.bin"), "\x01\x02")
	writeTestFile(t, filepath.Join(dir, "invalid.bin"), "\xff")
	writeTestFile(t, filepath.Join(dir, "limit.txt"), strings.Repeat("A", 1<<20))
	writeTestFile(t, filepath.Join(hub, "secret"), "private")
	testSymlink(t, filepath.Join(hub, "secret"), filepath.Join(dir, "secret"))
	testSymlink(t, filepath.Join(dir, "scripts"), filepath.Join(dir, "alias"))
	testSymlink(t, dir, filepath.Join(hub, "link"))
	writeTestFile(t, filepath.Join(hub, "external", "hidden"), "private")
	testSymlink(t, filepath.Join(hub, "secret"), filepath.Join(hub, "external", "SKILL.md"))
	srv := New(hub, nil)
	req := fileRequest{Rel: rel}
	files := decodeJSON[[]fileInfo](t, filePost(t, srv, req, 200))
	if len(files) != 7 || files[6].Path != "scripts/demo.py" {
		t.Fatalf("file list included hidden paths or skipped regular files: %+v", files)
	}
	read := func(name string) fileView {
		req.File = name
		return decodeJSON[fileView](t, filePost(t, srv, req, 200))
	}
	v := read("SKILL.md")
	if v.Content != md || !strings.Contains(v.HTML, "<h1>Demo</h1>") || !strings.Contains(v.HTML, "cover") {
		t.Fatalf("rendered Markdown: %+v", v)
	}
	for _, fragment := range []string{"<img", "<script", "href=", "src=", "name: Demo"} {
		if strings.Contains(v.HTML, fragment) {
			t.Fatalf("unexpected %q in %s", fragment, v.HTML)
		}
	}
	if v := read("scripts/demo.py"); v.Content != "print(1)" || v.HTML != "" {
		t.Fatalf("script: %+v", v)
	}
	if len(read("limit.txt").Content) != 1<<20 {
		t.Fatal("1 MiB plaintext failed")
	}
	for _, file := range []string{"large.txt", "binary.bin", "control.bin", "invalid.bin"} {
		if v := read(file); v.Unavailable == "" || v.Content != "" || v.HTML != "" {
			t.Fatalf("%s: expected metadata only", file)
		}
	}
	for _, file := range []string{"../secret", "/etc/passwd", ".git/config", ".GiT/config", "secret", "scripts", "alias/demo.py"} {
		filePost(t, srv, fileRequest{Rel: rel, File: file}, 400)
	}
	for _, bad := range []string{"link", "../demo", "collection", "collection/demo/scripts", "external"} {
		filePost(t, srv, fileRequest{Rel: bad, File: "SKILL.md"}, 409)
	}
	filePost(t, New("", nil), fileRequest{Rel: rel}, 409)
}

func TestRemoteSkillFiles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	hub, remote := t.TempDir(), t.TempDir()
	initTestRepo(t, remote)
	const source = "https://example.org/group/skills"
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+remote+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", source)
	writeTestFile(t, filepath.Join(remote, "skills/demo/SKILL.md"), "# Demo")
	writeTestFile(t, filepath.Join(remote, "skills/demo/scripts/demo.py"), "print(42)")
	if _, err := core.CommitAll(remote, "initial"); err != nil {
		t.Fatal(err)
	}
	entry := core.ImportSkillRequest{Name: "demo", Path: "skills/demo", Source: source}
	preview, err := core.PreviewRemoteSkill(t.Context(), hub, entry)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(reviewedFiles(entry, preview))
	if err != nil {
		t.Fatal(err)
	}
	var proof struct{ FileToken string }
	if err := json.Unmarshal(raw, &proof); err != nil {
		t.Fatal(err)
	}
	entry.TargetSha = preview.Head
	req := fileRequest{Entry: &entry, FileToken: proof.FileToken, File: "scripts/demo.py"}
	srv := New(hub, nil)
	t.Setenv("GIT_ALLOW_PROTOCOL", "")
	if got := decodeJSON[fileView](t, filePost(t, srv, req, 200)); got.Content != "print(42)" {
		t.Fatalf("expected cached script, got %+v", got)
	}
	req.File = "../other/SKILL.md"
	filePost(t, srv, req, 400)
	req.File = "SKILL.md"
	entry.TargetSha = strings.Repeat("1", 40)
	filePost(t, srv, req, 409)
	entry.TargetSha = preview.Head
	entry.Path = "skills/other"
	filePost(t, srv, req, 409)
	entry.Path = "skills/demo"
	entry.Source = "/local"
	filePost(t, srv, req, 409)
	entry.Source = source
	req.FileToken = ""
	filePost(t, srv, req, 409)
}
