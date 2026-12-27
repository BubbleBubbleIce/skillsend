package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func deletedBackup(t *testing.T) (string, []string, Backup) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	hub := t.TempDir()
	targets := []string{t.TempDir(), t.TempDir()}
	if list, err := ListBackups(hub); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	dir := filepath.Join(hub, "pack", "demo")
	writeFile(t, filepath.Join(dir, "SKILL.md"), "original")
	writeFile(t, filepath.Join(dir, "notes", "private"), "local")
	if err := os.Symlink("notes/private", filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(targets[0], "my-alias")
	if err := os.Symlink(dir, first); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(first, filepath.Join(targets[1], "demo")); err != nil {
		t.Fatal(err)
	}
	m := Manifest{Skills: map[string]SkillMeta{"demo": {Source: "remote", Path: "pack/demo", Ref: "main", Synced: "123", Tree: "abc"}, "other": {Source: "keep"}}}
	if err := m.Save(hub); err != nil {
		t.Fatal(err)
	}
	if _, err := DeleteSkill(hub, targets, "pack/demo", DeleteOptions{AllowDirty: true}); err != nil {
		t.Fatal(err)
	}
	list, err := ListBackups(hub)
	if err != nil || len(list) != 1 || list[0].Blocked != "" || len(list[0].LinkedTargets) != 2 {
		t.Fatal(list, err)
	}
	return hub, targets, list[0]
}

func TestBackupLifecycle(t *testing.T) {
	hub, targets, b := deletedBackup(t)
	contents, err := BackupFiles(hub, b.ID)
	if err != nil || !slices.Equal(contents.Files, []string{"SKILL.md", "alias", "notes/private"}) || contents.Bytes == 0 {
		t.Fatal(contents, err)
	}
	if err := RestoreBackup(hub, targets, b.ID); err != nil {
		t.Fatal(err)
	}
	for _, ref := range b.LinkedTargets {
		if got, err := os.Readlink(filepath.Join(ref.Target, ref.Name)); err != nil || got != b.AbsPath {
			t.Fatal(got, err)
		}
	}
	if got, err := os.Readlink(filepath.Join(b.AbsPath, "alias")); err != nil || got != "notes/private" {
		t.Fatal(got, err)
	}
	m, err := LoadManifest(hub)
	if err != nil || m.Skills["demo"] != (SkillMeta{Source: "remote", Path: "pack/demo", Ref: "main", Synced: "123", Tree: "abc"}) || m.Skills["other"].Source != "keep" {
		t.Fatal(m, err)
	}
	list, err := ListBackups(hub)
	if err != nil || len(list) != 1 || list[0].Blocked == "" {
		t.Fatal(list, err)
	}
	if err := RestoreBackup(hub, targets, b.ID); !errors.Is(err, ErrRestoreConflict) {
		t.Fatal(err)
	}
	if err := DeleteBackup(hub, b.ID); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(targets[0], "my-alias", "alias")); err != nil || string(data) != "local" {
		t.Fatal(string(data), err)
	}
	if list, err := ListBackups(hub); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}

func TestBackupBoundaries(t *testing.T) {
	hub, targets, b := deletedBackup(t)
	other := t.TempDir()
	if list, err := ListBackups(other); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	if err := DeleteBackup(other, b.ID); !errors.Is(err, ErrInvalidBackup) {
		t.Fatal(err)
	}
	root := filepath.Dir(b.BackupDir)
	alias := "20260101-123456-1234"
	if err := os.Symlink(b.BackupDir, filepath.Join(root, alias)); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", ".", "..", "../" + b.ID, b.BackupDir, alias} {
		if err := DeleteBackup(hub, id); !errors.Is(err, ErrInvalidBackup) {
			t.Fatal(id, err)
		}
		if err := RestoreBackup(hub, targets, id); !errors.Is(err, ErrInvalidBackup) {
			t.Fatal(id, err)
		}
	}
	if err := os.Symlink(other, filepath.Join(hub, "pack")); err != nil {
		t.Fatal(err)
	}
	if err := RestoreBackup(hub, targets, b.ID); !errors.Is(err, ErrRestoreConflict) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(other, "demo")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	b.LinkedTargets[0].Name = "../escape"
	data, err := json.Marshal(b.DeletePlan)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(b.BackupDir, "deletion.json"), string(data))
	if err := RestoreBackup(hub, targets, b.ID); !errors.Is(err, ErrInvalidBackup) {
		t.Fatal(err)
	}
}

func TestBackupRestoreConflicts(t *testing.T) {
	for _, conflict := range []string{"link", "directory", "manifest", "missing-target", "damaged"} {
		t.Run(conflict, func(t *testing.T) {
			hub, targets, b := deletedBackup(t)
			switch conflict {
			case "link":
				writeFile(t, filepath.Join(targets[1], "demo"), "keep")
			case "directory":
				writeFile(t, filepath.Join(b.AbsPath, "new"), "keep")
			case "manifest":
				m, _ := LoadManifest(hub)
				m.Set("demo", SkillMeta{Source: "keep"})
				if err := m.Save(hub); err != nil {
					t.Fatal(err)
				}
			case "missing-target":
				if err := os.Remove(targets[1]); err != nil {
					t.Fatal(err)
				}
			case "damaged":
				if err := os.Remove(filepath.Join(b.BackupDir, "hub", "pack", "demo", "SKILL.md")); err != nil {
					t.Fatal(err)
				}
			}
			if err := RestoreBackup(hub, targets, b.ID); err == nil {
				t.Fatal("expected failure")
			}
			for _, path := range []string{filepath.Join(targets[0], "my-alias"), filepath.Join(b.AbsPath, "SKILL.md")} {
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Fatal(path, err)
				}
			}
			if conflict == "missing-target" {
				if _, err := os.Stat(filepath.Dir(b.AbsPath)); !os.IsNotExist(err) {
					t.Fatal(err)
				}
			}
			if _, err := os.Stat(b.BackupDir); err != nil {
				t.Fatal(err)
			}
			m, err := LoadManifest(hub)
			if err != nil || (conflict == "manifest") != (m.Skills["demo"].Source == "keep") || m.Skills["other"].Source != "keep" {
				t.Fatal(m, err)
			}
		})
	}
}
