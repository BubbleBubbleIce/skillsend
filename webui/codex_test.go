package webui

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BubbleBubbleIce/skillsend/core"
)

func TestCodexPlugins(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	f := newWebFixture(t)
	path := filepath.Join(home, "config.toml")
	original := "# config\r\n[plugins.\"demo@local\"]\r\nenabled = true # keep\r\n[other]\r\nenabled = true\r\n"
	writeTestFile(t, path, original)
	cache := filepath.Join(home, "plugins", "cache", "local")
	dir := filepath.Join(cache, "demo", "1")
	writeTestFile(t, filepath.Join(dir, ".codex-plugin", "plugin.json"), `{"skills":"./tools/"}`)
	writeTestFile(t, filepath.Join(dir, "tools", "first", "SKILL.md"), "---\nname: example\n---\n")
	writeTestFile(t, filepath.Join(dir, "unrelated", "second", "SKILL.md"), "ignored")
	writeTestFile(t, filepath.Join(cache, "remote", ".codex-remote-plugin-install.json"), "{}")
	const endpoint = "/api/codex/plugins"
	status, body := f.get(t, endpoint)
	list := decodeJSON[[]core.CodexPlugin](t, body)
	if status != 200 || len(list) != 2 || list[0].ID != "demo@local" || !*list[0].Enabled || strings.Join(list[0].Skills, ",") != "example" || list[1].Enabled != nil {
		t.Fatalf("%s", body)
	}
	for _, tc := range []struct {
		id     string
		on     bool
		status int
	}{
		{"remote@local", false, 409}, {"unknown@local", true, 409}, {"demo@local", false, 200}, {"demo@local", true, 200},
	} {
		status, body = f.post(t, endpoint, map[string]any{"id": tc.id, "enabled": tc.on})
		if status != tc.status {
			t.Fatalf("%d %s", status, body)
		}
		want := original
		if tc.status == 200 && !tc.on {
			want = strings.Replace(original, "true", "false", 1)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatalf("config %q %v", got, err)
		}
	}
}

func TestCodexTargetAndSourceGroup(t *testing.T) {
	f := newWebFixture(t)
	agents := f.targets[0]
	codex := filepath.Join(filepath.Dir(f.hub), ".codex", "skills")
	writeTestFile(t, filepath.Join(codex, ".system", "builtin", "SKILL.md"), "protected")
	writeTestFile(t, filepath.Join(codex, "personal", "SKILL.md"), "local")
	server := httptest.NewServer(New(f.hub, append(f.targets, codex)).Handler())
	defer server.Close()
	f.srv = server
	for _, name := range []string{"alpha", "beta", "other", "second"} {
		writeTestFile(t, filepath.Join(agents, name, "SKILL.md"), name)
	}
	writeTestFile(t, filepath.Join(filepath.Dir(agents), ".skill-lock.json"), `{"skills":{
 "alpha":{"sourceType":"github","source":"org/set","skillPath":"tools/alpha/SKILL.md","commit":"1234567890123456789012345678901234567890"},
 "beta":{"sourceType":"github","source":"org/set","skillPath":"beta/SKILL.md"},
 "other":{"sourceType":"github","source":"org/other","skillPath":"other/SKILL.md"},
 "second":{"sourceType":"github","source":"org/set","skillPath":"second/SKILL.md"},
 "foreign":{"sourceType":"github","source":"org/set","skillPath":"../SKILL.md"}
 }}`)
	_, body := f.get(t, "/api/state")
	snap := decodeJSON[Snapshot](t, body)
	if c := snap.Targets[2]; c.Label != "Codex" || len(c.Entries) != 1 || c.Entries[0].Name != "personal" {
		t.Fatalf("%+v", c)
	}
	const source = "https://github.com/org/set.git"
	var grouped []string
	for _, entry := range snap.Targets[0].Entries {
		if entry.Source == source && !entry.Conflict {
			grouped = append(grouped, entry.Name)
		}
	}
	if strings.Join(grouped, ",") != "alpha,beta" {
		t.Fatal(grouped)
	}
	for _, name := range []string{"other", "second", "../personal", "alpha", "foreign"} {
		code, _ := f.post(t, "/api/targets/adopt", map[string]any{"target": "0", "source": source, "entries": []string{"alpha", name}})
		if code != 409 {
			t.Fatalf("unexpected acceptance %s %d", name, code)
		}
		if _, err := os.Stat(filepath.Join(f.hub, "alpha")); !os.IsNotExist(err) {
			t.Fatal("partial adoption before preflight")
		}
	}
	code, body := f.post(t, "/api/targets/adopt", map[string]any{"target": "0", "source": source, "entries": grouped})
	if code != 200 {
		t.Fatal(string(body))
	}
	after := decodeJSON[opResponse](t, body)
	linked := 0
	for _, e := range after.State.Targets[0].Entries {
		if e.Source == source && e.Kind == "hub-link" {
			linked++
		}
	}
	if linked != 2 {
		t.Fatal("source group lost after adoption")
	}
	for _, name := range grouped {
		if _, err := os.Readlink(filepath.Join(agents, name)); err != nil {
			t.Fatal(err)
		}
		meta, err := core.SkillUpstream(f.hub, name)
		if err != nil || meta.Source != source || meta.Tree == "" || name == "alpha" && (meta.Path != "tools/alpha" || len(meta.Synced) != 40) {
			t.Fatalf("%+v %v", meta, err)
		}
	}
	for _, on := range []bool{true, false} {
		code, body = f.post(t, "/api/link", map[string]any{"target": "2", "skill": "alpha", "enabled": on})
		if code != 200 {
			t.Fatal(string(body))
		}
		if _, err := os.Readlink(filepath.Join(codex, "alpha")); (err == nil) != on {
			t.Fatal(err)
		}
	}
	if code, _ = f.post(t, "/api/targets/adopt", map[string]any{"target": "2", "entry": ".system"}); code != 404 {
		t.Fatal(code)
	}
}

func TestSourceGroupLinks(t *testing.T) {
	f := newWebFixture(t)
	agents := f.targets[0]
	agy := filepath.Join(filepath.Dir(f.hub), ".gemini", "config", "skills")
	writeTestFile(t, filepath.Join(agy, "second", "SKILL.md"), "external")
	server := httptest.NewServer(New(f.hub, []string{agents, agy}).Handler())
	defer server.Close()
	f.srv = server
	writeTestFile(t, filepath.Join(filepath.Dir(agents), ".skill-lock.json"), `{"skills":{
 "grilling":{"sourceType":"github","source":"org/set","skillPath":"grilling/SKILL.md"},
 "second":{"sourceType":"github","source":"org/set","skillPath":"second/SKILL.md"}
 }}`)
	const source = "https://github.com/org/set.git"
	group := []string{"grilling", "nested/second"}
	change := func(target string, rels []string, on bool, want int) *Snapshot {
		t.Helper()
		code, body := f.post(t, "/api/link", map[string]any{"target": target, "source": source, "group": rels, "enabled": on})
		if code != want {
			t.Fatalf("%d: %s", code, body)
		}
		if code != 200 {
			return nil
		}
		return decodeJSON[opResponse](t, body).State
	}
	change("1", group, true, 409)
	if _, err := os.Lstat(filepath.Join(agy, "grilling")); !os.IsNotExist(err) {
		t.Fatal("partial enable on conflict")
	}
	if err := os.Rename(filepath.Join(agy, "second"), filepath.Join(agy, "keep")); err != nil {
		t.Fatal(err)
	}
	change("1", group[:1], true, 409)
	snap := change("1", group, true, 200)
	if snap.Targets[1].Label != "Antigravity" || snap.Targets[1].HubLinks != 2 || snap.Targets[0].HubLinks != 1 {
		t.Fatal(snap.Targets)
	}
	change("1", group, true, 200)
	change("0", group, false, 200)
	snap = change("1", group, false, 200)
	if snap.Targets[1].HubLinks != 0 || snap.Targets[1].ForeignDirs != 1 || snap.Targets[0].HubLinks != 0 {
		t.Fatal(snap.Targets)
	}
	for _, sk := range snap.Skills {
		if sk.Source != source || sk.Upstream.Source != "" {
			t.Fatal(sk)
		}
	}
	snap = change("0", group, true, 200)
	if snap.Targets[0].HubLinks != 2 || snap.Targets[1].HubLinks != 0 {
		t.Fatal(snap.Targets)
	}
}
