package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type UpstreamInput struct{ Source, Ref, Path string }

func SetUpstream(hub, name, rel string, in UpstreamInput) error {
	dir, err := SkillDirectory(hub, rel)
	if err != nil || name != filepath.Base(rel) {
		return ErrInvalidSkill
	}
	m, err := LoadManifest(hub)
	if err != nil {
		return err
	}
	old, ok := m.Get(name)
	source, ref, sub := strings.TrimSpace(in.Source), strings.TrimSpace(in.Ref), strings.TrimSpace(in.Path)
	if source == "" {
		if !ok {
			return nil
		}
		m.Remove(name)
	} else {
		if sub != "" && (!fs.ValidPath(sub) || sub == ".") {
			return fmtErr("invalid upstream path %q", sub)
		}
		if old.Source == source && old.Ref == ref && old.Path == sub {
			return nil
		}
		sig, err := DirSignature(dir)
		if err != nil {
			return err
		}
		m.Set(name, SkillMeta{Source: source, Ref: ref, Path: sub, Tree: sig})
	}
	return m.Save(hub)
}

var ErrNoUpstream = errors.New("skill has no upstream")

func SkillUpstream(hub, rel string) (SkillMeta, error) {
	m, err := LoadManifest(hub)
	if err != nil {
		return SkillMeta{}, err
	}
	meta := m.Skills[filepath.Base(rel)]
	if meta.Source == "" {
		return meta, ErrNoUpstream
	}
	return meta, nil
}

// SyncSkill persists a single successful update, leaving the Hub uncommitted.
func SyncSkill(ctx context.Context, hub, rel string, opts UpdateOptions) error {
	m, err := LoadManifest(hub)
	if err != nil {
		return err
	}
	name := filepath.Base(rel)
	old := m.Skills[name]
	if old.Source == "" {
		return ErrNoUpstream
	}
	meta, err := UpdateSkillWithOptions(ctx, hub, rel, old, opts)
	if err != nil || meta == old {
		return err
	}
	m.Set(name, meta)
	return m.Save(hub)
}

type CommitSummary struct {
	Sha     string `json:"sha"`
	Subject string `json:"subject"`
}

type UpstreamPreview struct {
	CurrentSha   string          `json:"currentSha"`
	TargetSha    string          `json:"targetSha"`
	Behind       int             `json:"behind"`
	FastForward  bool            `json:"fastForward"`
	Diverged     bool            `json:"diverged"`
	Blocked      string          `json:"blocked,omitempty"`
	Commits      []CommitSummary `json:"commits"`
	ChangedFiles []FileChange    `json:"changedFiles"`
}

func IsUpdateBlocked(err error) bool {
	return errors.Is(err, ErrNoBaseline) || errors.Is(err, ErrNonFastForward) || errors.Is(err, ErrDiverged)
}

func PreviewUpstreamUpdate(ctx context.Context, hub, rel string, meta SkillMeta, batch *UpstreamBatch) (UpstreamPreview, error) {
	p := UpstreamPreview{CurrentSha: meta.Synced, Commits: []CommitSummary{}, ChangedFiles: []FileChange{}}
	dir, err := SkillDirectory(hub, rel)
	if err != nil {
		return p, err
	}
	if batch == nil {
		batch = new(UpstreamBatch)
	}
	cache, err := batch.repositoryCtx(ctx, meta.Source)
	if err != nil {
		return p, err
	}
	head, err := resolveUpstreamHead(ctx, cache, meta.Ref)
	if err != nil {
		return p, err
	}
	p.TargetSha = head
	p.Behind = behindCount(ctx, cache, meta.Synced, head)
	_, err = checkBaseline(ctx, dir, cache, head, meta)
	if err != nil {
		if !IsUpdateBlocked(err) {
			return p, err
		}
		p.Blocked = err.Error()
		p.Diverged = errors.Is(err, ErrDiverged)
	}
	if meta.Synced != "" && p.Behind >= 0 {
		p.FastForward = requireFastForward(ctx, cache, meta.Synced, head) == nil
		log, err := runGitCtx(ctx, cache, "log", "-20", "--format=%H %s", "--end-of-options", meta.Synced+".."+head, "--")
		if err != nil {
			return p, err
		}
		for line := range strings.SplitSeq(log, "\n") {
			if line != "" {
				sha, subject, _ := strings.Cut(line, " ")
				p.Commits = append(p.Commits, CommitSummary{sha, subject})
			}
		}
	}
	tmp, err := os.MkdirTemp("", "skillsend-preview-")
	if err != nil {
		return p, err
	}
	defer os.RemoveAll(tmp)
	if err := materialize(ctx, cache, head, meta.Path, tmp); err != nil {
		return p, err
	}
	if !hasSkillFile(tmp) {
		return p, ErrInvalidSkill
	}
	tmp = canonicalize(tmp)
	out, err := noIndexDiff(ctx, "", dir, tmp, true, 0)
	if err != nil {
		return p, err
	}
	fields := strings.Split(out, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		path := strings.TrimPrefix(strings.TrimPrefix(fields[i+1], dir+"/"), tmp+"/")
		if !isIgnoredTreePath(path) {
			p.ChangedFiles = append(p.ChangedFiles, FileChange{Status: fields[i], Path: path})
		}
	}
	sort.Slice(p.ChangedFiles, func(i, j int) bool { return p.ChangedFiles[i].Path < p.ChangedFiles[j].Path })
	return p, nil
}

type UpdateCounts struct {
	Updated int `json:"updated"`
	Current int `json:"current"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
}

type ReportLine struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

type UpdateReport struct {
	Summary string       `json:"summary"`
	Counts  UpdateCounts `json:"counts"`
	Lines   []ReportLine `json:"lines"`
}

type UpdateAllOptions struct{ SkipPull bool }

type UpdateProgress struct {
	Stage   string `json:"stage"`
	Index   int    `json:"index"`
	Total   int    `json:"total"`
	Name    string `json:"name,omitempty"`
	Message string `json:"message"`
}

func UpdateAll(ctx context.Context, hub string, opts UpdateAllOptions, onProgress func(UpdateProgress)) (report UpdateReport, first error) {
	c := &report.Counts
	defer func() {
		report.Summary = fmt.Sprintf("updated %d · current %d · skipped %d · failed %d", c.Updated, c.Current, c.Skipped, c.Failed)
		if ctx.Err() != nil {
			report.Lines = append(report.Lines, ReportLine{Status: "cancelled", Message: ctx.Err().Error()})
			first = ctx.Err()
		}
	}()
	record := func(name, status, msg string) { report.Lines = append(report.Lines, ReportLine{name, status, msg}) }
	fail := func(name string, err error) {
		c.Failed++
		record(name, "failed", err.Error())
		if first == nil {
			first = err
		}
	}
	if ctx.Err() != nil {
		return
	}
	if !opts.SkipPull && IsRepo(hub) {
		if _, err := runGitCtx(ctx, hub, "pull", "--ff-only"); err != nil {
			if ctx.Err() != nil {
				return
			}
			fail("Hub pull", err)
		} else {
			record("Hub", "pulled", "fast-forward")
		}
	}
	m, err := LoadManifest(hub)
	if err != nil {
		fail("Upstream metadata", err)
		return
	}
	names := sortedNames(m.Skills)
	if len(names) == 0 {
		record("", "info", "No upstream skills to update")
	}
	var batch UpstreamBatch
	changed := false
	for i, name := range names {
		if ctx.Err() != nil {
			break
		}
		if onProgress != nil {
			onProgress(UpdateProgress{Stage: "updating", Index: i, Total: len(names), Name: name, Message: fmt.Sprintf("(%d/%d) updating %s", i, len(names), name)})
		}
		if ctx.Err() != nil {
			break
		}
		rel, ok := FindSkillRel(hub, name)
		if !ok {
			c.Skipped++
			record(name, "skipped", "skill missing from Hub")
			continue
		}
		old := m.Skills[name]
		meta, err := batch.update(ctx, hub, rel, old, UpdateOptions{})
		if err != nil && ctx.Err() != nil {
			break
		}
		switch {
		case IsUpdateBlocked(err):
			c.Skipped++
			record(name, "skipped", err.Error())
		case err != nil:
			fail(name, err)
		default:
			if meta != old {
				m.Set(name, meta)
				changed = true
			}
			if meta.Synced == old.Synced {
				c.Current++
				record(name, "current", "up to date")
			} else {
				c.Updated++
				record(name, "updated", ShortSha(meta.Synced))
			}
		}
	}
	if onProgress != nil && ctx.Err() == nil {
		onProgress(UpdateProgress{Stage: "saving", Index: len(names), Total: len(names), Message: fmt.Sprintf("saving update results (%d/%d)", len(names), len(names))})
	}
	if changed {
		if err := m.Save(hub); err != nil {
			fail("Save metadata", err)
		}
	}
	return
}
