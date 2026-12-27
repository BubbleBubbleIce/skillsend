package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPreviewAndForce(t *testing.T) {
	up, hub, m := fixture(t)
	if err := m.Save(hub); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, up, "rm", "grilling/extra.txt")
	head := commitFile(t, up, "grilling/new", "new", "advance")
	writeFile(t, filepath.Join(hub, "grilling", "SKILL.md"), "mine")
	before, _ := DirSignature(hub)
	p, err := PreviewUpstreamUpdate(t.Context(), hub, "grilling", m.Skills["grilling"], nil)
	if err != nil || !p.Diverged || !p.FastForward || p.Behind != 1 || len(p.Commits) != 1 || p.Commits[0].Subject != "advance" || len(p.ChangedFiles) != 3 {
		t.Fatalf("%+v %v", p, err)
	}
	for _, f := range p.ChangedFiles {
		if map[string]string{"SKILL.md": "M", "extra.txt": "D", "new": "A"}[f.Path] != f.Status {
			t.Fatal(f)
		}
	}
	if err := SyncSkill(t.Context(), hub, "grilling", UpdateOptions{}); !errors.Is(err, ErrDiverged) {
		t.Fatal(err)
	}
	after, _ := DirSignature(hub)
	if after != before {
		t.Fatal("preview or refused update changed Hub")
	}
	if err := SyncSkill(t.Context(), hub, "grilling", UpdateOptions{Force: true, TargetSha: head}); err != nil {
		t.Fatal(err)
	}
	saved, _ := LoadManifest(hub)
	sig, _ := DirSignature(filepath.Join(hub, "grilling"))
	if saved.Skills["grilling"].Synced != head || saved.Skills["grilling"].Tree != sig {
		t.Fatal(saved)
	}
	meta := SkillMeta{Source: up, Path: "grilling"}
	if _, err := UpdateSkillWithOptions(t.Context(), hub, "grilling", meta, UpdateOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	before, _ = DirSignature(hub)
	gitCmd(t, up, "rm", "-r", "grilling")
	gitCmd(t, up, "commit", "-m", "remove")
	if err := SyncSkill(t.Context(), hub, "grilling", UpdateOptions{Force: true}); err == nil {
		t.Fatal("missing path accepted")
	}
	after, _ = DirSignature(hub)
	left, _ := filepath.Glob(filepath.Join(hub, ".skillsend-*"))
	if after != before || len(left) > 0 {
		t.Fatal("failed staging changed hub", left)
	}
}

func TestRefsAndEdit(t *testing.T) {
	up, hub, m := fixture(t)
	if err := m.Save(hub); err != nil {
		t.Fatal(err)
	}
	cache, err := EnsureBareClone(up)
	if err != nil {
		t.Fatal(err)
	}
	old := m.Skills["grilling"].Synced
	gitCmd(t, up, "branch", "stable")
	gitCmd(t, up, "tag", "light")
	gitCmd(t, up, "tag", "-a", "annotated", "-m", "version")
	head := commitFile(t, up, "file", "data", "new")
	if _, err := EnsureBareClone(up); err != nil {
		t.Fatal(err)
	}
	for ref, want := range map[string]string{"": head, "stable": old, "light": old, "annotated": old, old: old} {
		if got, err := resolveUpstreamHead(t.Context(), cache, ref); err != nil || got != want {
			t.Fatal(ref, got, err)
		}
	}
	if _, err := resolveUpstreamHead(t.Context(), cache, "missing"); err == nil {
		t.Fatal("invalid ref")
	}
	in := UpstreamInput{Source: up, Path: "grilling"}
	file := filepath.Join(hub, "skillsend.toml")
	before, _ := os.Stat(file)
	if err := SetUpstream(hub, "grilling", "grilling", in); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(file)
	if before.ModTime() != after.ModTime() {
		t.Fatal("no-op wrote manifest")
	}
	in.Ref = "stable"
	if err := SetUpstream(hub, "grilling", "grilling", in); err != nil {
		t.Fatal(err)
	}
	got, _ := SkillUpstream(hub, "grilling")
	if got.Synced != "" || got.Ref != "stable" || got.Path != "grilling" || got.Tree == "" {
		t.Fatal(got)
	}
	if err := SetUpstream(hub, "grilling", "grilling", UpstreamInput{}); err != nil {
		t.Fatal(err)
	}
	if _, err := SkillUpstream(hub, "grilling"); !errors.Is(err, ErrNoUpstream) {
		t.Fatal(err)
	}
}

func TestCancelUpdate(t *testing.T) {
	_, hub, m := fixture(t)
	if err := m.Save(hub); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	_, err := UpdateAll(ctx, hub, UpdateAllOptions{SkipPull: true}, func(UpdateProgress) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := runGitCtx(ctx, hub, "fetch"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestGitDeadline(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\nexec /bin/sleep 10\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := runGitCtx(ctx, dir, "fetch"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestCachedPreviewDiff(t *testing.T) {
	up, hub, m := fixture(t)
	if err := m.Save(hub); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{".DS_Store", "sub/.DS_Store", "sub/.git/config"} {
		writeFile(t, filepath.Join(hub, "grilling", path), "noise")
	}
	meta := m.Skills["grilling"]
	p, err := PreviewUpstreamUpdate(t.Context(), hub, "grilling", meta, nil)
	if err != nil || len(p.ChangedFiles) != 0 || p.Diverged {
		t.Fatalf("%+v %v", p, err)
	}
	gitCmd(t, up, "rm", "grilling/extra.txt")
	writeFile(t, filepath.Join(up, "grilling", "SKILL.md"), "changed\n")
	writeFile(t, filepath.Join(up, "grilling", "sub/added.txt"), "added\n")
	writeFile(t, filepath.Join(up, "grilling", "bin"), "\x00x\x00y")
	writeFile(t, filepath.Join(up, "grilling", "large"), strings.Repeat("a", 300<<10))
	if _, err := CommitAll(up, "updates"); err != nil {
		t.Fatal(err)
	}
	before, _ := DirSignature(hub)
	p, err = PreviewUpstreamUpdate(t.Context(), hub, "grilling", meta, nil)
	if err != nil || len(p.ChangedFiles) != 5 {
		t.Fatalf("%+v %v", p, err)
	}
	transfers := traceUpstreamTransfers(t)
	for i, tc := range []struct{ path, match string }{{"SKILL.md", "+changed"}, {"bin", "Binary files"}, {"extra.txt", "-e"}, {"large", "truncated"}, {"sub/added.txt", "+added"}} {
		if p.ChangedFiles[i].Path != tc.path {
			t.Fatal(p.ChangedFiles)
		}
		diff, err := PreviewUpstreamFileDiff(t.Context(), hub, "grilling", p.TargetSha, tc.path)
		if err != nil || !strings.Contains(diff, tc.match) || strings.Contains(diff, "skillsend-diff-") || !strings.Contains(diff, tc.path) || len(diff) > 256<<10+100 {
			t.Fatalf("%s: %.250s %v", tc.path, diff, err)
		}
	}
	if err := os.Symlink(up, filepath.Join(hub, "grilling", "escape")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../x", "/tmp/file", ".DS_Store", "sub/.git/config", "escape/grilling/SKILL.md", "missing"} {
		if _, err := PreviewUpstreamFileDiff(t.Context(), hub, "grilling", p.TargetSha, path); !errors.Is(err, ErrInvalidPreview) {
			t.Fatal(path, err)
		}
	}
	if _, err := PreviewUpstreamFileDiff(t.Context(), hub, "grilling", strings.Repeat("f", 40), "SKILL.md"); !errors.Is(err, ErrPreviewExpired) {
		t.Fatal(err)
	}
	if c, f := transfers(); c+f != 0 {
		t.Fatalf("diff fetched %d %d", c, f)
	}
	if after, _ := DirSignature(hub); after != before {
		t.Fatal("preview changed Hub")
	}
}

func TestCancelledBatchCanRetry(t *testing.T) {
	up, hub, m := fixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var batch UpstreamBatch
	if _, err := batch.repositoryCtx(ctx, up); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := CheckStalenessCtx(ctx, hub, m); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(batch.repositories) != 0 {
		t.Fatal("cancelled transfer was cached")
	}
	if _, err := batch.repositoryCtx(t.Context(), up); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateCancelPreservesCompleted(t *testing.T) {
	up, hub, m := fixture(t)
	writeFile(t, filepath.Join(hub, "second", "SKILL.md"), "original")
	m.Set("second", SkillMeta{Source: filepath.Join(hub, "missing"), Tree: "unknown"})
	if err := m.Save(hub); err != nil {
		t.Fatal(err)
	}
	head := commitFile(t, up, "grilling/SKILL.md", "next", "advance")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	report, err := UpdateAll(ctx, hub, UpdateAllOptions{SkipPull: true}, func(p UpdateProgress) {
		if p.Name == "second" {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || report.Counts.Updated != 1 || report.Counts.Failed != 0 || report.Lines[len(report.Lines)-1].Status != "cancelled" {
		t.Fatal(report, err)
	}
	saved, err := LoadManifest(hub)
	if err != nil || saved.Skills["grilling"].Synced != head || saved.Skills["second"] != m.Skills["second"] || readSkillFile(t, hub, "grilling", "SKILL.md") != "next" || readSkillFile(t, hub, "second", "SKILL.md") != "original" {
		t.Fatal(saved, err)
	}
}
