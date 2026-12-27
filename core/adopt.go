package core

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// Adopt moves a foreign real-directory skill into the hub and replaces its
// original location with a direct link — an explicit, user-confirmed operation.
// When the source lived in (or was) a git repo with an origin remote, the
// upstream provenance is recorded in the manifest so the skill becomes updatable.
func Adopt(srcPath, hub string, m *Manifest) (SkillMeta, error) {
	return adopt(srcPath, hub, m, lockedSkills(filepath.Dir(srcPath))[filepath.Base(srcPath)])
}

func adopt(srcPath, hub string, m *Manifest, locked SkillMeta) (SkillMeta, error) {
	hub = canonicalize(mustAbs(hub))
	// Canonicalize only the parent: resolving src itself would hide the
	// symlink-ness we must reject, and /tmp-style parent symlinks must still go.
	parent := canonicalize(filepath.Dir(mustAbs(srcPath)))
	src := filepath.Join(parent, filepath.Base(mustAbs(srcPath)))
	fi, err := os.Lstat(src)
	if err != nil {
		return SkillMeta{}, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return SkillMeta{}, ErrNotLink
	}
	leaf := filepath.Base(src)
	if reservedTargetEntry(parent, leaf) || strings.EqualFold(leaf, ".git") || !hasSkillFile(src) {
		return SkillMeta{}, ErrInvalidSkill
	}
	dest := filepath.Join(hub, leaf)
	if _, err := os.Lstat(dest); err == nil {
		return SkillMeta{}, ErrConflict
	} else if !os.IsNotExist(err) {
		return SkillMeta{}, err
	}

	// Capture provenance before moving: origin repo + the skill's path inside it.
	// The baseline must describe the upstream commit, rather than the current
	// working tree, because the directory may contain local edits at adoption
	// time.
	root, meta, err := upstreamProvenance(src)
	if err != nil {
		return SkillMeta{}, err
	}
	if meta.Source != "" && meta.Synced != "" {
		sig, exists, err := upstreamTreeSignature(context.Background(), root, meta.Synced, meta.Path)
		if err != nil {
			return SkillMeta{}, err
		}
		if exists {
			meta.Tree = sig
		}
	}

	if meta.Source == "" && locked.Source != "" {
		meta = locked
		// As with SetUpstream, updates verify this against Git before overwriting.
		meta.Tree, err = DirSignature(src)
		if err != nil {
			return SkillMeta{}, err
		}
	}
	if err := os.Rename(src, dest); err != nil {
		if !errors.Is(err, syscall.EXDEV) {
			return SkillMeta{}, err
		}
		// cross-device: copy then remove
		if err := copyTree(src, dest); err != nil {
			return SkillMeta{}, err
		}
		if err := os.RemoveAll(src); err != nil {
			return SkillMeta{}, err
		}
	}

	previous, hadPrevious := m.Get(leaf)
	rollback := func(cause error) (SkillMeta, error) {
		if rbErr := os.Rename(dest, src); rbErr != nil {
			if !errors.Is(rbErr, syscall.EXDEV) {
				return meta, fmtErr("%v; rollback: %w", cause, rbErr)
			}
			if cpErr := copyTree(dest, src); cpErr != nil {
				return meta, fmtErr("%v; rollback: %w", cause, cpErr)
			}
			if err := os.RemoveAll(dest); err != nil {
				return meta, fmtErr("%v; rollback: %w", cause, err)
			}
		}
		return meta, cause
	}
	if meta.Source != "" {
		m.Set(leaf, meta)
		if err := m.Save(hub); err != nil {
			return rollback(err)
		}
	}
	if err := os.Symlink(dest, src); err != nil {
		if meta.Source != "" {
			if hadPrevious {
				m.Set(leaf, previous)
			} else {
				m.Remove(leaf)
			}
			err = errors.Join(err, m.Save(hub))
		}
		return rollback(err)
	}
	// Keep the original repo intact until the link and provenance are in place.
	if err := os.RemoveAll(filepath.Join(dest, ".git")); err != nil {
		return meta, err
	}
	return meta, nil
}

// upstreamProvenance inspects the git context around src to build a manifest
// entry: the skill's own repo (root layout) or a parent collection repo
// (subdirectory layout). Returns the repo root and the meta (Source empty when
// no git provenance exists).
func upstreamProvenance(src string) (string, SkillMeta, error) {
	var meta SkillMeta
	rootOut, err := exec.Command("git", "-C", src, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", meta, nil // not inside a git repo — a personal skill, no provenance
	}
	root := canonicalize(strings.TrimSpace(string(rootOut)))
	urlOut, err := exec.Command("git", "-C", root, "config", "--get", "remote.origin.url").Output()
	if err != nil || strings.TrimSpace(string(urlOut)) == "" {
		return root, meta, nil // repo but no origin — nothing to pull from later
	}
	meta.Source = strings.TrimSpace(string(urlOut))
	rel, err := filepath.Rel(root, src)
	if err != nil {
		return root, meta, nil
	}
	if rel != "." {
		meta.Path = filepath.ToSlash(rel)
	}
	sha, err := HeadSha(root)
	if err == nil {
		meta.Synced = sha
	}
	return root, meta, nil
}

// AdoptGroup rechecks the confirmed names before moving anything. Completed
// entries remain linked if a later filesystem operation fails.
func AdoptGroup(hub, target, source string, names []string) error {
	if source == "" || len(names) == 0 {
		return ErrInvalidSkill
	}
	locked := lockedSkills(target)
	seen := map[string]bool{}
	for _, name := range names {
		if filepath.Base(name) != name || reservedTargetEntry(target, name) || seen[name] || locked[name].Source != source {
			return ErrInvalidSkill
		}
		seen[name] = true
		if _, err := SkillDirectory(target, name); err != nil {
			return fmtErr("%s: %w", name, ErrInvalidSkill)
		}
		if _, err := os.Lstat(filepath.Join(hub, name)); !os.IsNotExist(err) {
			return fmtErr("%s: %w", name, ErrConflict)
		}
	}
	for _, sk := range scanHubSkills(hub) {
		if seen[sk.Name] {
			return fmtErr("%s: %w", sk.Name, ErrConflict)
		}
	}
	m, err := LoadManifest(hub)
	if err != nil {
		return err
	}
	for i, name := range names {
		if _, err := adopt(filepath.Join(target, name), hub, m, locked[name]); err != nil {
			return fmtErr("已收编 %d/%d，处理 %s 时停止：%w", i, len(names), name, err)
		}
	}
	return nil
}
