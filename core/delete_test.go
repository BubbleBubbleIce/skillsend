package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDeleteImpactAndProtection(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_, hub, m := fixture(t)
	m.Set("orphan", SkillMeta{Source: "gone"})
	if err := m.Save(hub); err != nil {
		t.Fatal(err)
	}
	targets := []string{t.TempDir(), t.TempDir()}
	first := filepath.Join(targets[0], "alias")
	second := filepath.Join(targets[1], "chain")
	dir := filepath.Join(hub, "grilling")
	outside := t.TempDir()
	foreign := filepath.Join(targets[0], "grilling")
	real := filepath.Join(targets[1], "grilling", "SKILL.md")
	writeFile(t, real, "external")
	for name, dest := range map[string]string{first: dir, second: first, foreign: outside} {
		if err := os.Symlink(dest, name); err != nil {
			t.Fatal(err)
		}
	}
	p, err := PlanDeleteSkill(hub, targets, "grilling")
	if err != nil || len(p.LinkedTargets) != 2 || len(p.DirtyFiles) != 0 || !p.HasManifestEntry || p.WillRemoveEmptyParent {
		t.Fatalf("%+v %v", p, err)
	}
	for _, name := range []string{"extra.txt", "private.txt"} {
		writeFile(t, filepath.Join(dir, name), "changed")
		p, err = DeleteSkill(hub, targets, "grilling", DeleteOptions{})
		if !errors.Is(err, ErrDirtySkill) || p.HasUntracked != (name == "private.txt") {
			t.Fatalf("%+v %v", p, err)
		}
		if _, err := os.Stat(second); err != nil {
			t.Fatal(err)
		}
		if saved, err := LoadManifest(hub); err != nil || len(saved.Skills) != 2 {
			t.Fatal(saved, err)
		}
	}
	removed, err := PruneManifest(hub)
	if err != nil || len(removed) != 1 || removed[0] != "orphan" {
		t.Fatal(removed, err)
	}
	if err := os.Symlink("private.txt", filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	deleted, err := DeleteSkill(hub, targets, "grilling", DeleteOptions{AllowDirty: true})
	if err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(deleted.BackupDir, "hub", "grilling")
	if got, err := os.ReadFile(filepath.Join(backup, "private.txt")); err != nil || string(got) != "changed" {
		t.Fatal(string(got), err)
	}
	if got, err := os.Readlink(filepath.Join(backup, "alias")); err != nil || got != "private.txt" {
		t.Fatal(got, err)
	}
	if saved, err := LoadManifest(deleted.BackupDir); err != nil || saved.Skills["grilling"] != m.Skills["grilling"] {
		t.Fatal(saved, err)
	}
	data, err := os.ReadFile(filepath.Join(deleted.BackupDir, "deletion.json"))
	var plan DeletePlan
	if err != nil || json.Unmarshal(data, &plan) != nil || len(plan.LinkedTargets) != 2 || plan.AbsPath != deleted.AbsPath {
		t.Fatal(plan, err)
	}
	for _, path := range []string{first, second, dir} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("remains %s %v", path, err)
		}
	}
	for _, path := range []string{foreign, real} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
	if saved, err := LoadManifest(hub); err != nil || len(saved.Skills) != 0 {
		t.Fatal(saved, err)
	}
	if len(gitCmd(t, hub, "status", "--porcelain")) == 0 {
		t.Fatal("expected uncommitted deletion")
	}
}

func TestDeleteParent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, other := range []string{"", ".DS_Store", "README.md", "another/SKILL.md"} {
		t.Run(other, func(t *testing.T) {
			hub := t.TempDir()
			initRepo(t, hub)
			if other != "" {
				writeFile(t, filepath.Join(hub, "pack", other), "keep")
			}
			commitFile(t, hub, "pack/demo/SKILL.md", "demo", "init")
			p, err := DeleteSkill(hub, nil, "pack/demo", DeleteOptions{})
			want := other == "" || other == ".DS_Store"
			if err != nil || p.WillRemoveEmptyParent != want {
				t.Fatal(p, err)
			}
			if _, err := os.Stat(filepath.Join(hub, "pack")); os.IsNotExist(err) != want {
				t.Fatal(other, err)
			}
		})
	}
}

func TestDeleteInvalid(t *testing.T) {
	hub := t.TempDir()
	outside := t.TempDir()
	writeFile(t, filepath.Join(hub, ".git", "SKILL.md"), "keep")
	writeFile(t, filepath.Join(outside, "demo", "SKILL.md"), "keep")
	if err := os.Symlink(outside, filepath.Join(hub, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"", ".", "../other", "a/../b", ".git", ".git/hooks", "ordinary", "alias/demo", outside} {
		if _, err := DeleteSkill(hub, nil, rel, DeleteOptions{AllowDirty: true}); !errors.Is(err, ErrInvalidSkill) {
			t.Fatal(rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "demo", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
}

func TestPruneOnlyMissingDirectories(t *testing.T) {
	hub := t.TempDir()
	m := new(Manifest)
	for _, name := range []string{"removed", "present", "editing"} {
		writeFile(t, filepath.Join(hub, "pack", name, "SKILL.md"), "demo")
		m.Set(name, SkillMeta{Source: "remote"})
	}
	if err := m.Save(hub); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(hub, "pack", "removed")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(hub, "pack", "editing", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	removed, err := PruneManifest(hub)
	if err != nil || len(removed) != 1 || removed[0] != "removed" {
		t.Fatal(removed, err)
	}
}

func TestDeleteBackupFailure(t *testing.T) {
	home, hub, target := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	writeFile(t, filepath.Join(home, ".config", "skillsend", "backups"), "blocked")
	dir := filepath.Join(hub, "demo")
	writeFile(t, filepath.Join(dir, "SKILL.md"), "original")
	link := filepath.Join(target, "demo")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if _, err := DeleteSkill(hub, []string{target}, "demo", DeleteOptions{AllowDirty: true}); err == nil {
		t.Fatal("expected backup failure")
	}
	if data, err := os.ReadFile(filepath.Join(link, "SKILL.md")); err != nil || string(data) != "original" {
		t.Fatal(string(data), err)
	}
}
