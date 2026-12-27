package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepositoryScanAndReview(t *testing.T) {
	hub := t.TempDir()
	remote := importFixture(t, map[string]string{
		"SKILL.md":                            "collection",
		"skills/.curated/demo/SKILL.md":       "demo body",
		"skills/.curated/demo/scripts/run.py": "pass",
		"skills/.curated/demo/scripts/[x]":    "literal",
		"skills/.curated/demo/scripts/x":      "other",
		"skills/.curated/demo/large":          strings.Repeat("a", (1<<20)+1),
		"skills/.curated/demo/.gitattributes": "large2 export-ignore",
		"skills/.curated/demo/large2":         "hidden",
		"other/skill.md":                      "wrong case",
		"other/child/SKILL.md":                "child",
	})
	if err := os.Symlink("../../SKILL.md", filepath.Join(remote, "other", "child", "link")); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, remote, "add", ".")
	gitCmd(t, remote, "commit", "-m", "link")
	gitCmd(t, remote, "tag", "v1")
	ctx := t.Context()
	head, entries, err := ScanRepository(ctx, hub, importURL, "v1")
	if err != nil || len(entries) != 3 || entries[0].Name != "collection" || entries[2].Path != "skills/.curated/demo" {
		t.Fatalf("scan %+v: %v", entries, err)
	}
	req := ImportSkillRequest{Source: importURL, Ref: "v1", Path: "other/child", TargetSha: head}
	if _, err := PreviewRepositorySkill(ctx, hub, req); err == nil {
		t.Fatal("accepted symlink")
	}
	if _, err := ReadRemoteSkillFile(ctx, hub, req, "link"); err == nil {
		t.Fatal("read symlink")
	}
	req.Path = entries[2].Path
	t.Setenv("GIT_ALLOW_PROTOCOL", "none")
	p, err := PreviewRepositorySkill(ctx, hub, req)
	if err != nil || p.Body != "demo body" || p.Head != head {
		t.Fatalf("offline preview %+v: %v", p, err)
	}
	if b, err := ReadRemoteSkillFile(ctx, hub, req, "scripts/run.py"); err != nil || string(b) != "pass" {
		t.Fatalf("offline file: %q %v", b, err)
	}
	if b, err := ReadRemoteSkillFile(ctx, hub, req, "scripts/[x]"); err != nil || string(b) != "literal" {
		t.Fatalf("literal file: %q %v", b, err)
	}
	for _, file := range []string{"../SKILL.md", "/etc/passwd", "large2", "scripts"} {
		if _, err := ReadRemoteSkillFile(ctx, hub, req, file); err == nil {
			t.Errorf("read unsafe or unlisted %s", file)
		}
	}
	if _, err := ReadRemoteSkillFile(ctx, hub, req, "large"); !errors.Is(err, ErrFileTooLarge) {
		t.Errorf("large file: %v", err)
	}
	req.TargetSha = head[:7]
	if _, err := PreviewRepositorySkill(ctx, hub, req); !errors.Is(err, ErrInvalidPreview) {
		t.Errorf("abbreviated commit: %v", err)
	}
	if files, err := os.ReadDir(hub); err != nil || len(files) > 0 {
		t.Fatalf("scan modified Hub: %v %v", files, err)
	}
}

func TestRepositoryBatchFetch(t *testing.T) {
	hub := t.TempDir()
	remote := importFixture(t, map[string]string{"a/SKILL.md": "A", "b/SKILL.md": "B", "c/SKILL.md": "C"})
	ctx := t.Context()
	head, _, err := ScanRepository(ctx, hub, importURL, "main")
	if err != nil {
		t.Fatal(err)
	}
	var batch UpstreamBatch
	req := ImportSkillRequest{Source: importURL, Ref: "main", TargetSha: head, Path: "a"}
	if _, err := batch.ImportSkill(ctx, hub, req); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_ALLOW_PROTOCOL", "none")
	req.Path = "b"
	if _, err := batch.ImportSkill(ctx, hub, req); err != nil {
		t.Fatalf("unexpected second fetch: %v", err)
	}
	req.Path = "c"
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := batch.ImportSkill(canceled, hub, req); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	commitFile(t, remote, "c/SKILL.md", "different", "upstream")
	if _, err := ImportSkill(ctx, hub, req); !errors.Is(err, ErrPreviewExpired) {
		t.Fatalf("did not re-check commit: %v", err)
	}
	if _, err := os.Stat(filepath.Join(hub, "c")); !os.IsNotExist(err) {
		t.Fatal("unexpected import")
	}
}
