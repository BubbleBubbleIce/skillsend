package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	ErrInvalidSkill = errors.New("invalid Hub skill directory")
	ErrDirtySkill   = errors.New("skill has uncommitted or untracked files")
)

type TargetLinkRef struct {
	Target string `json:"target"`
	Name   string `json:"name"`
}

type DeletePlan struct {
	BackupDir             string `json:"backupDir"`
	upstream              SkillMeta
	SkillRel              string          `json:"skillRel"`
	AbsPath               string          `json:"absPath"`
	LinkedTargets         []TargetLinkRef `json:"linkedTargets"`
	HasManifestEntry      bool            `json:"hasManifestEntry"`
	DirtyFiles            []string        `json:"dirtyFiles"`
	HasUntracked          bool            `json:"hasUntracked"`
	WillRemoveEmptyParent bool            `json:"willRemoveEmptyParent"`
}

type DeleteOptions struct{ AllowDirty bool }
type DeleteResult = DeletePlan

// SkillDirectory validates a real Skill directory in either supported Hub layout.
func SkillDirectory(hub, rel string) (string, error) {
	if hub == "" || !fs.ValidPath(rel) || !filepath.IsLocal(rel) || filepath.ToSlash(rel) != rel || rel == "." || strings.Count(rel, "/") > 1 {
		return "", ErrInvalidSkill
	}
	dir := canonicalize(mustAbs(hub))
	for index, part := range strings.Split(rel, "/") {
		if index > 0 && hasSkillFile(dir) {
			return "", ErrInvalidSkill
		}
		if strings.EqualFold(part, ".git") {
			return "", ErrInvalidSkill
		}
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() {
			return "", ErrInvalidSkill
		}
	}
	if !hasSkillFile(dir) {
		return "", ErrInvalidSkill
	}
	return dir, nil
}

func hasSkillFile(dir string) bool {
	fi, err := os.Lstat(filepath.Join(dir, "SKILL.md"))
	return err == nil && fi.Mode().IsRegular()
}

func PlanDeleteSkill(hub string, targets []string, rel string) (DeletePlan, error) {
	dir, err := SkillDirectory(hub, rel)
	p := DeletePlan{SkillRel: rel, AbsPath: dir, LinkedTargets: []TargetLinkRef{}, DirtyFiles: []string{}}
	if err != nil {
		return p, err
	}
	m, err := LoadManifest(hub)
	if err != nil {
		return p, err
	}
	p.BackupDir, err = backupRoot()
	if err != nil {
		return p, err
	}
	p.upstream, p.HasManifestEntry = m.Get(filepath.Base(rel))
	for _, target := range targets {
		entries, err := os.ReadDir(target)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return p, err
		}
		for _, e := range entries {
			if e.Type()&os.ModeSymlink == 0 || reservedTargetEntry(target, e.Name()) {
				continue
			}
			resolved, broken := resolveLink(filepath.Join(mustAbs(target), e.Name()))
			if !broken && resolved == dir {
				p.LinkedTargets = append(p.LinkedTargets, TargetLinkRef{target, e.Name()})
			}
		}
	}
	if strings.Contains(rel, "/") {
		entries, err := os.ReadDir(filepath.Dir(dir))
		if err != nil {
			return p, err
		}
		p.WillRemoveEmptyParent = true
		for _, e := range entries {
			if e.Name() != filepath.Base(dir) && !(e.Name() == ".DS_Store" && e.Type().IsRegular()) {
				p.WillRemoveEmptyParent = false
				break
			}
		}
	}
	if !IsRepo(hub) {
		p.HasUntracked = true
		err = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !e.IsDir() {
				p.DirtyFiles = append(p.DirtyFiles, rel+filepath.ToSlash(strings.TrimPrefix(path, dir)))
			}
			return nil
		})
		return p, err
	}
	// Ignored files are lost on deletion too. Literal paths keep wildcard names scoped.
	out, err := runGit(hub, "--no-optional-locks", "--literal-pathspecs", "status", "--porcelain=v1", "-z", "--no-renames", "--ignored", "--untracked-files=all", "--", rel)
	if err != nil {
		return p, err
	}
	for entry := range strings.SplitSeq(out, "\x00") {
		if entry == "" {
			continue
		}
		p.DirtyFiles = append(p.DirtyFiles, entry[3:])
		if entry[:2] == "??" || entry[:2] == "!!" {
			p.HasUntracked = true
		}
	}
	return p, nil
}

// Each backup is self-contained. Keep the original relative path under hub/
// so collection names cannot collide with the metadata files.
func backupSkill(hub string, p DeletePlan) (string, error) {
	if err := os.MkdirAll(p.BackupDir, 0700); err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(p.BackupDir)
	if err != nil {
		return "", err
	}
	if insideDir(root, canonicalize(mustAbs(hub))) {
		return "", errors.New("backup directory must be outside the Hub")
	}
	dir, err := os.MkdirTemp(root, time.Now().Format("20060102-150405-")+"*")
	if err != nil {
		return "", err
	}
	complete := false
	defer func() {
		if !complete {
			os.RemoveAll(dir)
		}
	}()
	if err := os.CopyFS(filepath.Join(dir, "hub", p.SkillRel), os.DirFS(p.AbsPath)); err != nil {
		return "", err
	}
	if p.HasManifestEntry {
		m := Manifest{Skills: map[string]SkillMeta{filepath.Base(p.SkillRel): p.upstream}}
		if err := m.Save(dir); err != nil {
			return "", err
		}
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "deletion.json"), data, 0600); err != nil {
		return "", err
	}
	complete = true
	return dir, nil
}

func DeleteSkill(hub string, targets []string, rel string, opts DeleteOptions) (DeleteResult, error) {
	p, err := PlanDeleteSkill(hub, targets, rel)
	if err != nil {
		return p, err
	}
	if len(p.DirtyFiles) > 0 && !opts.AllowDirty {
		return p, ErrDirtySkill
	}
	backup, err := backupSkill(hub, p)
	if err != nil {
		return p, fmt.Errorf("备份失败，未删除 Skill: %w", err)
	}
	p.BackupDir = backup
	// Resolve the entire chain before removing any of its segments.
	for _, link := range p.LinkedTargets {
		if err := RemoveLink(link.Target, link.Name); err != nil {
			return p, err
		}
	}
	if err := os.RemoveAll(p.AbsPath); err != nil {
		return p, err
	}
	if p.WillRemoveEmptyParent {
		parent := filepath.Dir(p.AbsPath)
		if err := os.Remove(filepath.Join(parent, ".DS_Store")); err != nil && !os.IsNotExist(err) {
			return p, err
		}
		if err := os.Remove(parent); err != nil {
			return p, err
		}
	}
	if p.HasManifestEntry {
		m, err := LoadManifest(hub)
		if err != nil {
			return p, err
		}
		m.Remove(filepath.Base(rel))
		return p, m.Save(hub)
	}
	return p, nil
}

func PruneManifest(hub string) ([]string, error) {
	m, err := LoadManifest(hub)
	if err != nil {
		return nil, err
	}
	// Only prune missing directories. A temporarily absent SKILL.md or an
	// unreadable collection must not cause a record to be discarded.
	if len(m.Skills) == 0 {
		return nil, nil
	}
	entries, err := os.ReadDir(hub)
	if err != nil {
		return nil, err
	}
	present := map[string]bool{}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == ".git" {
			continue
		}
		present[entry.Name()] = true
		if hasSkillFile(filepath.Join(hub, entry.Name())) {
			continue
		}
		children, err := os.ReadDir(filepath.Join(hub, entry.Name()))
		if err != nil {
			return nil, err
		}
		for _, child := range children {
			if child.IsDir() {
				present[child.Name()] = true
			}
		}
	}
	var removed []string
	for _, name := range sortedNames(m.Skills) {
		if !present[name] {
			m.Remove(name)
			removed = append(removed, name)
		}
	}
	if len(removed) > 0 {
		err = m.Save(hub)
	}
	return removed, err
}
