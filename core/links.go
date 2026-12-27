package core

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
)

func reservedTargetEntry(target, name string) bool {
	if name != ".system" {
		return false
	}
	home, err := CodexHome()
	return filepath.Base(filepath.Dir(target)) == ".codex" || (err == nil && target == filepath.Join(home, "skills"))
}

// Enable creates the per-skill direct link target/<leaf> → hub/<rel>.
// Idempotent when the link already resolves to the same skill (chained links
// count: resolution goes through any number of hops); refuses to overwrite
// anything else (ErrConflict).
func Enable(hub, targetPath, rel string) error {
	leaf := filepath.Base(rel)
	if reservedTargetEntry(targetPath, leaf) {
		return ErrConflict
	}
	skillDir := filepath.Join(hub, filepath.FromSlash(rel))
	linkPath := filepath.Join(targetPath, leaf)

	if fi, err := os.Lstat(linkPath); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			resolved, dangling := resolveLink(linkPath)
			if !dangling && resolved == skillDir {
				return nil // already enabled
			}
			return ErrConflict
		}
		return ErrConflict // real dir/file occupies the name
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Symlink(skillDir, linkPath)
}

// Disable removes the link for one skill in one target. Only links resolving
// into the hub are touched (chained links included — the single link segment
// in this target is removed, leaving any intermediate hops alone); real
// directories are never removed.
func Disable(hub, targetPath, leaf string) error {
	if reservedTargetEntry(targetPath, leaf) {
		return ErrConflict
	}
	linkPath := filepath.Join(targetPath, leaf)
	fi, err := os.Lstat(linkPath)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		return ErrNotLink
	}
	resolved, dangling := resolveLink(linkPath)
	if !dangling && !insideDir(resolved, hub) {
		return ErrOutsideHub
	}
	return os.Remove(linkPath)
}

// RemoveLink deletes any symlink entry (foreign or broken). Real directories
// are always refused. The TUI confirms with the user before calling this.
func RemoveLink(targetPath, leaf string) error {
	if reservedTargetEntry(targetPath, leaf) {
		return ErrConflict
	}
	linkPath := filepath.Join(targetPath, leaf)
	fi, err := os.Lstat(linkPath)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		return ErrNotLink
	}
	return os.Remove(linkPath)
}

// GroupRels returns the complete source group, independent of UI filters.
func (s *State) GroupRels(source string) []string {
	var rels []string
	for _, sk := range s.Skills {
		if source != "" && sk.Source == source {
			rels = append(rels, sk.Rel)
		}
	}
	return rels
}

// SetGroupLinks compares the displayed group with a fresh scan before touching links.
func (s *State) SetGroupLinks(target Target, source string, rels []string, enabled bool) (int, error) {
	if len(rels) == 0 || !slices.Equal(s.GroupRels(source), rels) {
		return 0, errors.New("来源分组已变化，请刷新后重试")
	}
	if target.Missing {
		return 0, os.ErrNotExist
	}
	members := make(map[string]bool, len(rels))
	occupied := map[string]bool{}
	var changes []string
	for _, sk := range s.Skills {
		if sk.Source != source {
			continue
		}
		members[sk.Rel] = true
		if enabled && !sk.Enabled[target.Path] {
			if occupied[sk.Name] || reservedTargetEntry(target.Path, sk.Name) {
				return 0, fmtErr("%s: %w", sk.Name, ErrConflict)
			}
			if _, err := os.Lstat(filepath.Join(target.Path, sk.Name)); err == nil {
				return 0, fmtErr("%s: %w", sk.Name, ErrConflict)
			} else if !os.IsNotExist(err) {
				return 0, err
			}
			occupied[sk.Name] = true
			changes = append(changes, sk.Rel)
		}
	}
	if !enabled {
		for _, entry := range target.Entries {
			if entry.Kind == KindHubLink && members[entry.HubSkill] {
				changes = append(changes, entry.Name)
			}
		}
	}
	for i, item := range changes {
		var err error
		if enabled {
			err = Enable(s.Hub, target.Path, item)
		} else {
			err = Disable(s.Hub, target.Path, item)
		}
		if err != nil {
			return i, fmtErr("已处理 %d/%d，%s: %w", i, len(changes), item, err)
		}
	}
	return len(changes), nil
}
