package webui

import (
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDesktopScope(t *testing.T) {
	f := newWebFixture(t)
	if code, _ := f.post(t, "/api/desktop", map[string]string{"action": "choose"}); code != http.StatusNotFound {
		t.Fatalf("browser exposes desktop actions: %d", code)
	}
	testSymlink(t, filepath.Join(f.hub, "nested"), filepath.Join(f.hub, "alias"))
	for _, rel := range []string{"", ".", "nested", "../grilling", "alias/second", "/tmp", ".git"} {
		if _, err := desktopOpenArgs(f.hub, "document", rel); err == nil {
			t.Fatalf("accepted invalid Skill %q", rel)
		}
	}
	dir, err := filepath.EvalSymlinks(filepath.Join(f.hub, "nested", "second"))
	if err != nil {
		t.Fatal(err)
	}
	for action, want := range map[string][]string{
		"reveal":   {"-R", dir},
		"document": {filepath.Join(dir, "SKILL.md")},
	} {
		got, err := desktopOpenArgs(f.hub, action, "nested/second")
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("%s: got %q, %v", action, got, err)
		}
	}
	if got, err := desktopOpenArgs(f.hub, "hub", ""); err != nil || !slices.Equal(got, []string{"-a", "Finder", f.hub}) {
		t.Fatalf("open hub: %q, %v", got, err)
	}
}

func TestInspectorIgnoresRemoteResources(t *testing.T) {
	f := newWebFixture(t)
	md := "![external](https://example.org/image.png) [link](/api/state)"
	writeTestFile(t, filepath.Join(f.hub, "grilling", "SKILL.md"), md)
	code, data := f.get(t, "/api/skill?rel=grilling")
	detail := decodeJSON[DetailResponse](t, data)
	if code != 200 || detail.Content != md || !strings.Contains(detail.HTML, "external") || strings.Contains(detail.HTML, "<img") || strings.Contains(detail.HTML, "href=") {
		t.Fatalf("unexpected preview: %d %s", code, data)
	}
}
