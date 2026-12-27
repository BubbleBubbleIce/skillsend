package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const importURL = "https://example.org/skills/collection.git"

func importFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	remote := makeCloneRemote(t, t.TempDir(), "collection", files)
	old := CacheRootOverride
	CacheRootOverride = t.TempDir()
	t.Cleanup(func() { CacheRootOverride = old })
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	gitCmd(t, remote, "config", "--global", "url."+remote+".insteadOf", importURL)
	return remote
}

func TestSkillLocation(t *testing.T) {
	if err := validateSkillLocation("test", importURL, "release/v1.2", "skills/.curated/test"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", ".", "..", ".Git", ".system", "skillsend.toml", "feeds.toml", "a/b", `a\b`, "abc\x00"} {
		if validateSkillLocation(name, importURL, "", "") == nil {
			t.Errorf("accepted name %q", name)
		}
	}
	for _, src := range []string{".", "file:///tmp/repo", "git@example.org:repo", "ssh://host/repo", "https:///repo", "https://user:pw@host/repo", importURL + "?", importURL + "#main"} {
		if validateSkillLocation("test", src, "", "") == nil {
			t.Errorf("accepted source %q", src)
		}
	}
	for _, ref := range []string{"-t", "main~1", "main^{tree}", "main@{0}", "main..other", "main:sub", "x\n", ".hidden", "x.lock"} {
		if validateSkillLocation("test", importURL, ref, "") == nil {
			t.Errorf("accepted ref %q", ref)
		}
	}
	for _, sub := range []string{".", "skills/../other", "/abs", `..\outside`, "foo//bar", "a\x00b"} {
		if validateSkillLocation("test", importURL, "", sub) == nil {
			t.Errorf("accepted path %q", sub)
		}
	}
}

func TestImportSkillCacheOutsideHub(t *testing.T) {
	hub := t.TempDir()
	t.Setenv("HOME", hub)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(hub, "cache"))
	t.Setenv("LOCALAPPDATA", filepath.Join(hub, "cache"))
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	old := CacheRootOverride
	t.Cleanup(func() { CacheRootOverride = old })
	req := ImportSkillRequest{Source: importURL, TargetSha: strings.Repeat("a", 40)}
	check := func() {
		t.Helper()
		if _, err := PreviewRemoteSkill(t.Context(), hub, req); err == nil || !strings.Contains(err.Error(), "Hub") {
			t.Fatalf("preview with cache in Hub: %v", err)
		}
		if _, err := ImportSkill(t.Context(), hub, req); err == nil || !strings.Contains(err.Error(), "Hub") {
			t.Fatalf("import with cache in Hub: %v", err)
		}
		if entries, err := os.ReadDir(hub); err != nil || len(entries) != 0 {
			t.Fatalf("cache wrote to Hub: %v %v", entries, err)
		}
	}
	CacheRootOverride = ""
	check()
	CacheRootOverride = filepath.Join(t.TempDir(), "upstreams")
	if err := os.Symlink(hub, CacheRootOverride); err != nil {
		t.Fatal(err)
	}
	check()
	CacheRootOverride = t.TempDir()
	repo, err := upstreamCacheDir(importURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(hub, repo); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestImportSkillPreviewAndUpdate(t *testing.T) {
	const md = "---\nname: Sample\ndescription: A demo\n---\n# Demo\n"
	remote := importFixture(t, map[string]string{
		"skills/.curated/demo/SKILL.md":    md,
		"skills/.curated/demo/run.py":      "pass",
		"skills/.curated/demo/scripts/job": "echo",
		"skills/.curated/other/SKILL.md":   "skip",
	})
	hub, target := t.TempDir(), t.TempDir()
	initRepo(t, hub)
	start := commitFile(t, hub, "README.md", "Hub", "init")
	req := ImportSkillRequest{Source: importURL, Path: "skills/.curated/demo", Ref: "main", Name: "custom"}
	ctx := t.Context()
	p, err := PreviewRemoteSkill(ctx, hub, req)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Sample" || p.Description != "A demo" || p.Body != md || p.TotalFiles != 3 ||
		p.TotalBytes != int64(len(md)+8) || p.Files[0].IsScript || !p.Files[1].IsScript || !p.Files[2].IsScript {
		t.Fatalf("preview %+v", p)
	}
	if diff, err := HubChanges(hub); err != nil || len(diff) != 0 {
		t.Fatalf("preview touched Hub: %+v %v", diff, err)
	}
	req.TargetSha = p.Head
	rel, err := ImportSkill(ctx, hub, req)
	if err != nil || rel != "custom" {
		t.Fatalf("import %q: %v", rel, err)
	}
	st, err := Scan(hub, []string{target})
	if err != nil || len(st.Skills) != 1 || st.Skills[0].Rel != rel || len(st.Targets[0].Entries) != 0 {
		t.Fatalf("scan %+v: %v", st, err)
	}
	if got, err := HeadSha(hub); err != nil || got != start {
		t.Fatalf("Hub head changed: %q %v", got, err)
	}
	tree, err := DirSignature(filepath.Join(hub, rel))
	if err != nil {
		t.Fatal(err)
	}
	meta, err := SkillUpstream(hub, rel)
	want := SkillMeta{Source: importURL, Ref: "main", Path: req.Path, Synced: p.Head, Tree: tree}
	if err != nil || meta != want {
		t.Fatalf("upstream %+v: %v", meta, err)
	}
	next := commitFile(t, remote, req.Path+"/SKILL.md", "new", "update")
	diff, err := PreviewUpstreamUpdate(ctx, hub, rel, meta, nil)
	if err != nil || diff.TargetSha != next || !diff.FastForward || diff.Diverged {
		t.Fatalf("update preview %+v: %v", diff, err)
	}
	if err := SyncSkill(ctx, hub, rel, UpdateOptions{TargetSha: next}); err != nil {
		t.Fatal(err)
	}
	if got := readSkillFile(t, hub, rel, "SKILL.md"); got != "new" {
		t.Fatal(got)
	}
}

func TestImportSkillRootAndGuards(t *testing.T) {
	remote := importFixture(t, map[string]string{
		"SKILL.md":         "# Root",
		"child/SKILL.md":   "# Child",
		"chil[d]/SKILL.md": "# Literal",
	})
	req := ImportSkillRequest{Source: importURL}
	ctx := t.Context()
	hub := t.TempDir()
	p, err := PreviewRemoteSkill(ctx, hub, req)
	if err != nil || p.Name != "collection" {
		t.Fatalf("%+v %v", p, err)
	}
	for _, sha := range []string{"", p.Head[:7], strings.Repeat("x", 40)} {
		req.TargetSha = sha
		if _, err := ImportSkill(ctx, hub, req); !errors.Is(err, ErrInvalidPreview) {
			t.Fatalf("invalid preview %q: %v", sha, err)
		}
	}
	req.TargetSha = p.Head
	if rel, err := ImportSkill(ctx, hub, req); err != nil || rel != "collection" {
		t.Fatalf("imported %q: %v", rel, err)
	}
	if _, err := ImportSkill(ctx, hub, req); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	req.Name, req.Path = "skill", "chil[d]"
	if _, err := ImportSkill(ctx, hub, req); err != nil || readSkillFile(t, hub, "skill", "SKILL.md") != "# Literal" {
		t.Fatalf("literal path import under staged directory name: %v", err)
	}
	hub = t.TempDir()
	writeFile(t, filepath.Join(hub, "group", "child", "SKILL.md"), "keep")
	req.Name, req.Path = "", "child"
	if _, err := ImportSkill(ctx, hub, req); !errors.Is(err, ErrConflict) {
		t.Fatalf("nested name conflict: %v", err)
	}
	hub = t.TempDir()
	commitFile(t, remote, "child/SKILL.md", "changed", "update")
	if _, err := ImportSkill(ctx, hub, req); !errors.Is(err, ErrPreviewExpired) {
		t.Fatalf("stale preview: %v", err)
	}
	if entries, err := os.ReadDir(hub); err != nil || len(entries) != 0 {
		t.Fatalf("failed import left files behind: %v %v", entries, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := PreviewRemoteSkill(canceled, hub, req); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestImportSkillRollbackOnManifestPublishFailure(t *testing.T) {
	hub := t.TempDir()
	stage := filepath.Join(hub, "stage")
	dst := filepath.Join(hub, "demo")
	writeFile(t, filepath.Join(stage, "skill", "SKILL.md"), "new")
	writeFile(t, filepath.Join(stage, manifestFileName), "[skills.demo]")
	// Simulate a conflicting directory appearing after the import preflight.
	writeFile(t, filepath.Join(hub, manifestFileName, "keep"), "existing")
	if err := publishRestore(hub, stage, dst, nil, true); err == nil {
		t.Fatal("published manifest over a directory")
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) || readSkillFile(t, hub, manifestFileName, "keep") != "existing" {
		t.Fatalf("failed to restore Hub contents: %v", err)
	}
}

func TestImportSkillRejectsUnsafeTreeAndManifest(t *testing.T) {
	remote := importFixture(t, map[string]string{
		"invalid/README.md":  "no skill",
		"case/skill.md":      "wrong filename case",
		"oversized/SKILL.md": strings.Repeat("x", 1<<20+1),
		"linked/SKILL.md":    "bad link",
		"valid/SKILL.md":     "ok",
	})
	if err := os.Symlink("../../other", filepath.Join(remote, "linked", "escape")); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, remote, "add", "linked")
	gitCmd(t, remote, "commit", "-m", "link")
	sha, err := HeadSha(remote)
	if err != nil {
		t.Fatal(err)
	}
	hub := t.TempDir()
	for _, sub := range []string{"invalid", "case", "oversized", "linked"} {
		req := ImportSkillRequest{Source: importURL, Path: sub, TargetSha: sha}
		if _, err := PreviewRemoteSkill(t.Context(), hub, req); err == nil {
			t.Errorf("accepted %q preview", sub)
		}
		if _, err := ImportSkill(t.Context(), hub, req); err == nil {
			t.Errorf("accepted %q import", sub)
		}
	}
	req := ImportSkillRequest{Source: importURL, Path: "valid", TargetSha: sha}
	for _, data := range []string{"invalid toml", "[skills.valid]\nsource = 'other'\n"} {
		writeFile(t, filepath.Join(hub, manifestFileName), data)
		if _, err := ImportSkill(t.Context(), hub, req); err == nil {
			t.Fatal("replaced invalid or conflicting manifest")
		}
		if entries, err := os.ReadDir(hub); err != nil || len(entries) != 1 || readSkillFile(t, hub, "", manifestFileName) != data {
			t.Fatalf("Hub changed: %v %v", entries, err)
		}
	}
}
