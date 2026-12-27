package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const catalogEntry = `{"feed":"builtin","id":"example/skill","name":"skill","source":"https://example.org/repo","path":"skills/skill"}`
const catalogJSON = `{"version":1,"skills":[` + catalogEntry + `]}`

func TestCatalogValidation(t *testing.T) {
	for name, invalid := range map[string]string{
		"version":      strings.Replace(catalogJSON, `"version":1`, `"version":2`, 1),
		"missing list": `{"version":1}`,
		"missing id":   strings.Replace(catalogJSON, "example/skill", "", 1),
		"duplicate id": `{"version":1,"skills":[` + catalogEntry + "," + catalogEntry + `]}`,
		"invalid name": strings.Replace(catalogJSON, `"skill"`, `"../skill"`, 1),
		"local source": strings.Replace(catalogJSON, "https://example.org/repo", "file:///tmp/repo", 1),
		"invalid path": strings.Replace(catalogJSON, "skills/skill", "skills/../skill", 1),
	} {
		if _, err := parseCatalog([]byte(invalid), "team"); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func catalogHub(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	return t.TempDir()
}

func TestCatalogConfig(t *testing.T) {
	hub := catalogHub(t)
	c, err := Discover(t.Context(), hub, false)
	if err != nil || len(c.Feeds) != 1 || c.Feeds[0].Name != "builtin" || len(c.Skills) == 0 {
		t.Fatalf("builtin: %+v, %v", c, err)
	}
	if entries, err := os.ReadDir(hub); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected Hub files: %v, %v", entries, err)
	}
	cfg := filepath.Join(hub, "feeds.toml")
	for _, invalid := range []string{"[[feeds]", "[[feeds]]", "[[feeds]]\nname='builtin'", "[[feeds]]\nname='a'\n[[feeds]]\nname='a'"} {
		writeFile(t, cfg, invalid)
		if _, err := Discover(t.Context(), hub, false); err == nil {
			t.Errorf("accepted config %s", invalid)
		}
	}
	writeFile(t, cfg, "builtin=false\n[[feeds]]\nname='bad'\nurl='file:///tmp/catalog.json'\n[[feeds]]\nname='off'\nenabled=false")
	c, err = Discover(t.Context(), hub, true)
	if err != nil || len(c.Skills) != 0 || len(c.Feeds) != 1 || c.Feeds[0].LastError == "" {
		t.Fatalf("disabled and invalid feeds: %+v, %v", c, err)
	}
}

func TestCatalogCacheOutsideHub(t *testing.T) {
	hub := catalogHub(t)
	root, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(hub, filepath.Join(root, "skillsend")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(hub, "feeds.toml"), "builtin=false\n[[feeds]]\nname='team'\nurl='https://example.invalid/feed'")
	c, err := Discover(t.Context(), hub, true)
	if err != nil || len(c.Feeds) != 1 || !strings.Contains(c.Feeds[0].LastError, "Hub") {
		t.Fatalf("unsafe cache: %+v, %v", c, err)
	}
	if _, err := os.Stat(filepath.Join(hub, "discover")); !os.IsNotExist(err) {
		t.Fatalf("unexpected cache inside Hub: %v", err)
	}
}

func TestCatalogExplicitRefreshAndFallback(t *testing.T) {
	hub := catalogHub(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oversize" {
			fmt.Fprint(w, catalogJSON, strings.Repeat(" ", 2<<20))
			return
		}
		switch requests.Add(1) {
		case 1:
			w.Header().Set("ETag", `"v1"`)
			fmt.Fprint(w, catalogJSON)
		case 2:
			fmt.Fprint(w, `{"version":2,"skills":[]}`)
		case 3:
			if r.Header.Get("If-None-Match") != `"v1"` {
				t.Error("lost ETag")
			}
			w.WriteHeader(http.StatusNotModified)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	writeFile(t, filepath.Join(hub, "feeds.toml"), fmt.Sprintf(`builtin=false
[[feeds]]
name="team"
url="%s"
[[feeds]]
name="large"
url="%s/oversize"
enabled=true
`, server.URL, server.URL))

	load := func(refresh bool) Catalog {
		t.Helper()
		c, err := Discover(t.Context(), hub, refresh)
		if err != nil || len(c.Feeds) != 2 {
			t.Fatalf("discover: %+v, %v", c, err)
		}
		return c
	}
	if _, err := Scan(hub, nil); err != nil {
		t.Fatal(err)
	}
	if c := load(false); len(c.Skills) != 0 || requests.Load() != 0 || c.Feeds[0].FetchedAt != "" {
		t.Fatalf("unexpected initial load: %+v", c)
	}
	for i, step := range []struct {
		refresh bool
		wantErr string
	}{
		{true, ""}, {true, "version"}, {false, "version"}, {true, ""}, {true, "503"}, {false, "503"},
	} {
		c := load(step.refresh)
		if len(c.Skills) != 1 || c.Skills[0].Feed != "team" || c.Skills[0].ID != "example/skill" {
			t.Fatalf("step %d: expected cached skill, got %+v", i, c)
		}
		if _, err := time.Parse(time.RFC3339, c.Feeds[0].FetchedAt); err != nil {
			t.Fatal(err)
		}
		got := c.Feeds[0].LastError
		if (step.wantErr == "" && got != "") || !strings.Contains(got, step.wantErr) || !strings.Contains(c.Feeds[1].LastError, "2 MiB") {
			t.Fatalf("step %d: %+v", i, c.Feeds)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Discover(ctx, hub, true); !errors.Is(err, context.Canceled) || requests.Load() != 4 {
		t.Fatalf("cancellation: %v, requests %d", err, requests.Load())
	}
	if entries, err := os.ReadDir(hub); err != nil || len(entries) != 1 || entries[0].Name() != "feeds.toml" {
		t.Fatalf("cache must remain outside the Hub: %v, %v", entries, err)
	}
}
