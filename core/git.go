package core

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// CacheRootOverride lets tests point the upstream clone cache at a temp dir.
var CacheRootOverride string

func runGit(dir string, args ...string) (string, error) {
	return runGitCtx(context.Background(), dir, args...)
}

func commandCtx(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	return cmd
}

func runGitCtx(ctx context.Context, dir string, args ...string) (string, error) {
	switch args[0] {
	case "clone", "fetch", "pull", "push":
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Minute)
		defer cancel()
	}
	cmd := commandCtx(ctx, "git", args...)
	cmd.Dir = dir
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		msg := strings.TrimSpace(errOut.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if msg != "" {
			return out.String(), fmtErr("git %s: %s", strings.Join(args, " "), msg)
		}
		return out.String(), fmtErr("git %s: %w", strings.Join(args, " "), err)
	}
	return out.String(), nil
}

// IsRepo reports whether dir is inside a git work tree.
func IsRepo(dir string) bool {
	_, err := runGit(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil
}

// StatusPorcelain returns hub-relative changed paths ("XY path" lines).
func StatusPorcelain(dir string) ([]string, error) {
	// A scan is read-only: status's optional index refresh would notify the
	// Hub watcher and cause the next scan to refresh the index again.
	out, err := runGit(dir, "--no-optional-locks", "status", "--porcelain")
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	return lines, nil
}

// porcelainPaths extracts just the path column from porcelain output.
// Renames/copies are reported as "old -> new"; only the new path is kept.
func porcelainPaths(lines []string) []string {
	var paths []string
	for _, l := range lines {
		if len(l) <= 3 {
			continue
		}
		p := l[3:]
		if i := strings.Index(p, " -> "); i >= 0 {
			p = p[i+4:]
		}
		paths = append(paths, unquoteGitPath(p))
	}
	return paths
}

// unquoteGitPath decodes a path as emitted by `git status --porcelain` with
// core.quotePath on: double-quoted and C-escaped. Returns the input unchanged
// when it isn't quoted.
func unquoteGitPath(p string) string {
	if len(p) < 2 || p[0] != '"' {
		return p
	}
	p = p[1 : len(p)-1]
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c != '\\' || i+1 >= len(p) {
			b.WriteByte(c)
			continue
		}
		i++
		switch p[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case '\\':
			b.WriteByte('\\')
		case '"':
			b.WriteByte('"')
		default:
			// octal escape \ooo (up to 3 digits)
			if p[i] >= '0' && p[i] <= '7' {
				val, n := 0, 0
				for i < len(p) && n < 3 && p[i] >= '0' && p[i] <= '7' {
					val = val*8 + int(p[i]-'0')
					i++
					n++
				}
				i--
				b.WriteByte(byte(val))
			} else {
				b.WriteByte('\\')
				b.WriteByte(p[i])
			}
		}
	}
	return b.String()
}

// PullFF fast-forwards the hub repo; refuses to merge.
func PullFF(dir string) error {
	_, err := runGit(dir, "pull", "--ff-only")
	return err
}

// Push pushes the current branch to origin.
func Push(dir string) error {
	_, err := runGit(dir, "push")
	return err
}

// CommitAll stages everything and commits; returns false when there was nothing to commit.
func CommitAll(dir, message string) (bool, error) {
	if _, err := runGit(dir, "add", "-A"); err != nil {
		return false, err
	}
	if _, err := runGit(dir, "diff", "--cached", "--quiet"); err == nil {
		return false, nil
	}
	_, err := runGit(dir, "commit", "-m", message)
	if err != nil {
		return false, err
	}
	return true, nil
}

// HeadSha returns the current HEAD commit sha of a repo.
func HeadSha(dir string) (string, error) {
	out, err := runGit(dir, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// HasLocalChanges reports whether a skill directory's current content differs
// from the upstream commit recorded in Synced. The upstream snapshot is used
// instead of Tree so records created by older versions cannot turn local edits
// into an apparently clean baseline.
func HasLocalChanges(hub, rel string, meta SkillMeta, cacheDir string) (bool, error) {
	return hasLocalChanges(context.Background(), hub, rel, meta, cacheDir)
}

func hasLocalChanges(ctx context.Context, hub, rel string, meta SkillMeta, cacheDir string) (bool, error) {
	if meta.Tree == "" || meta.Synced == "" {
		return true, nil
	}
	_, err := checkBaseline(ctx, filepath.Join(hub, filepath.FromSlash(rel)), cacheDir, meta.Synced, meta)
	if errors.Is(err, ErrDiverged) {
		return true, nil
	}
	return false, err
}

func cacheRoot() (string, error) {
	if CacheRootOverride != "" {
		return CacheRootOverride, nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "skillsend", "upstreams"), nil
}

// EnsureBareClone returns a bare clone cache of the upstream URL, refreshed.
func EnsureBareClone(url string) (string, error) {
	return ensureBareClone(context.Background(), url)
}

func upstreamCacheDir(url string) (string, error) {
	root, err := cacheRoot()
	if err != nil {
		return "", err
	}
	sum := sha1.Sum([]byte(url))
	return filepath.Join(root, hex.EncodeToString(sum[:])+".git"), nil
}

func ensureBareClone(ctx context.Context, url string) (string, error) {
	dir, err := upstreamCacheDir(url)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return "", err
		}
		// Concurrent previews must never fetch from a partially cloned repository.
		stage, err := os.MkdirTemp(filepath.Dir(dir), ".clone-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(stage)
		if _, err := runGitCtx(ctx, "", "clone", "--bare", "--", url, stage); err != nil {
			return "", err
		}
		if err := os.Rename(stage, dir); err != nil {
			if _, statErr := os.Stat(filepath.Join(dir, "HEAD")); statErr != nil {
				return "", err
			}
		}
		return dir, nil // a new bare clone already contains the upstream branches
	} else if err != nil {
		return "", err
	}
	if _, err := runGitCtx(ctx, dir, "fetch", "origin", "+refs/heads/*:refs/heads/*", "+refs/tags/*:refs/tags/*", "--prune"); err != nil {
		return "", err
	}
	return dir, nil
}

// resolveUpstreamHead resolves the head sha of an upstream ref inside a bare cache.
func resolveUpstreamHead(ctx context.Context, cacheDir, ref string) (string, error) {
	specs := []string{"HEAD"}
	if ref != "" {
		specs = []string{"refs/heads/" + ref, "refs/tags/" + ref}
		if len(ref) >= 4 && strings.Trim(ref, "abcdefABCDEF0123456789") == "" {
			specs = append(specs, ref)
		}
	}
	for _, spec := range specs {
		out, err := runGitCtx(ctx, cacheDir, "rev-parse", "--verify", "--end-of-options", spec+"^{commit}")
		if err == nil {
			return strings.TrimSpace(out), nil
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return "", fmtErr("unknown upstream branch, tag or commit %q", ref)
}

// requireFastForward verifies that head descends from synced. A direct
// ancestry check keeps update semantics explicit and avoids relying on the
// wording or exit status formatting of a higher-level git command.
func requireFastForward(ctx context.Context, repoDir, synced, head string) error {
	cmd := commandCtx(ctx, "git", "-C", repoDir, "merge-base", "--is-ancestor", synced, head)
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	if err := cmd.Run(); err == nil {
		return nil
	} else {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return ErrNonFastForward
		}
		msg := strings.TrimSpace(errOut.String())
		if msg != "" {
			return fmtErr("check upstream history: %s", msg)
		}
		return fmtErr("check upstream history: %w", err)
	}
}

// BehindCount counts upstream commits since the synced snapshot; -1 when unknown
// (e.g. the cached clone predates the synced sha).
func BehindCount(cacheDir, synced, head string) int {
	return behindCount(context.Background(), cacheDir, synced, head)
}
func behindCount(ctx context.Context, cacheDir, synced, head string) int {
	if synced == "" || synced == head {
		return 0
	}
	out, err := runGitCtx(ctx, cacheDir, "rev-list", "--count", synced+".."+head)
	if err != nil {
		return -1
	}
	var n int
	if _, err := fmt.Sscan(strings.TrimSpace(out), &n); err != nil {
		return -1
	}
	return n
}

// UpdateUpstreamSkill fast-forwards a skill directory to its upstream head.
// It refuses when the local content diverged from the synced snapshot. Returns
// the updated meta (new Synced sha + new Tree signature) for the caller to
// persist in the manifest. The resulting changes stay uncommitted in the hub
// for the user to review and commit.
//
// Safety: the upstream tree is fully materialized into a staging directory
// before the current one is replaced (rename swap with rollback), so a failure
// mid-extract never leaves the skill half-written.
func UpdateUpstreamSkill(hub, rel string, meta SkillMeta) (SkillMeta, error) {
	var batch UpstreamBatch
	return batch.UpdateSkill(hub, rel, meta)
}

// UpdateSkill applies the same fast-forward and local-content checks as
// UpdateUpstreamSkill, sharing the upstream fetch with other skills in this batch.
func (b *UpstreamBatch) UpdateSkill(hub, rel string, meta SkillMeta) (SkillMeta, error) {
	return b.update(context.Background(), hub, rel, meta, UpdateOptions{})
}

type UpdateOptions struct {
	Force     bool
	TargetSha string
}

func UpdateSkillWithOptions(ctx context.Context, hub, rel string, meta SkillMeta, opts UpdateOptions) (SkillMeta, error) {
	return new(UpstreamBatch).update(ctx, hub, rel, meta, opts)
}

func checkBaseline(ctx context.Context, skillDir, cacheDir, head string, meta SkillMeta) (SkillMeta, error) {
	if meta.Tree == "" {
		return meta, ErrNoBaseline
	}
	base := meta.Synced
	if base == "" {
		base = head
	}
	baseline, exists, err := upstreamTreeSignature(ctx, cacheDir, base, meta.Path)
	if err != nil {
		return meta, err
	}
	if !exists {
		return meta, ErrNoBaseline
	}
	local, err := dirSignature(ctx, skillDir)
	if err != nil {
		return meta, err
	}
	if local != baseline {
		return meta, ErrDiverged
	}
	if base != head {
		if err := requireFastForward(ctx, cacheDir, base, head); err != nil {
			return meta, err
		}
	}
	meta.Tree = baseline
	meta.Synced = base
	return meta, nil
}

func (b *UpstreamBatch) update(ctx context.Context, hub, rel string, meta SkillMeta, opts UpdateOptions) (SkillMeta, error) {
	if err := ctx.Err(); err != nil {
		return meta, err
	}
	if meta.Tree == "" && !opts.Force {
		return meta, ErrNoBaseline
	}
	skillDir, err := skillDirectory(hub, rel)
	if err != nil {
		return meta, err
	}
	cacheDir, err := b.repositoryCtx(ctx, meta.Source)
	if err != nil {
		return meta, err
	}
	head, err := resolveUpstreamHead(ctx, cacheDir, meta.Ref)
	if err != nil {
		return meta, err
	}
	if opts.TargetSha != "" && opts.TargetSha != head {
		return meta, fmtErr("upstream changed, preview again")
	}
	if !opts.Force {
		checked, err := checkBaseline(ctx, skillDir, cacheDir, head, meta)
		if err != nil || checked.Synced == head {
			return checked, err
		}
	}
	// Materialize the replacement into staging first — nothing is touched
	// inside the hub until the new tree is complete.
	staging, err := os.MkdirTemp(hub, ".skillsend-stage-")
	if err != nil {
		return meta, err
	}
	defer os.RemoveAll(staging)
	stageSkill := filepath.Join(staging, "skill")
	if err := os.MkdirAll(stageSkill, 0o755); err != nil {
		return meta, err
	}
	if err := materialize(ctx, cacheDir, head, meta.Path, stageSkill); err != nil {
		return meta, err
	}
	if !hasSkillFile(stageSkill) {
		return meta, ErrInvalidSkill
	}
	if err := ctx.Err(); err != nil {
		return meta, err
	}
	sig, err := dirSignature(ctx, stageSkill)
	if err != nil {
		return meta, err
	}

	if err := ctx.Err(); err != nil {
		return meta, err
	}
	// Swap: current → backup, staged → current; roll back on any failure.
	backup, err := os.MkdirTemp(hub, ".skillsend-back-")
	if err != nil {
		return meta, err
	}
	defer os.Remove(backup)
	backupSkill := filepath.Join(backup, "skill")
	if err := os.Rename(skillDir, backupSkill); err != nil {
		return meta, err
	}
	if err := os.Rename(stageSkill, skillDir); err != nil {
		if rollback := os.Rename(backupSkill, skillDir); rollback != nil {
			return meta, errors.Join(err, rollback)
		}
		return meta, err
	}
	if err := os.RemoveAll(backupSkill); err != nil {
		return meta, err
	}
	meta.Synced = head
	meta.Tree = sig
	return meta, nil
}

// upstreamTreeSignature returns the content signature of a directory at an
// upstream commit. exists is false when a non-empty sub path is absent from
// that commit; this is a valid state during adoption of an untracked skill.
func upstreamTreeSignature(ctx context.Context, repoDir, sha, sub string) (signature string, exists bool, err error) {
	if _, err := runGitCtx(ctx, repoDir, "cat-file", "-e", sha+"^{commit}"); err != nil {
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		return "", false, fmtErr("%w: %v", ErrNoBaseline, err)
	}
	if sub != "" {
		out, err := runGitCtx(ctx, repoDir, "cat-file", "-t", sha+":"+sub)
		if err != nil || strings.TrimSpace(out) != "tree" {
			return "", false, ctx.Err()
		}
	}
	signature, err = signatureOfUpstreamTree(ctx, repoDir, sha, sub)
	return signature, true, err
}

// signatureOfUpstreamTree materializes an upstream tree into a temp dir and
// returns its content signature.
func signatureOfUpstreamTree(ctx context.Context, cacheDir, head, sub string) (string, error) {
	tmp, err := os.MkdirTemp("", "skillsend-sig-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if err := materialize(ctx, cacheDir, head, sub, tmp); err != nil {
		return "", err
	}
	return dirSignature(ctx, tmp)
}

// materialize extracts a commit's tree (optionally limited to a subdirectory,
// stripping its prefix) into dst via git archive | tar.
func materialize(ctx context.Context, cacheDir, sha, sub, dst string) error {
	tmp, err := os.MkdirTemp("", "skillsend-extract-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	if sub != "" {
		if !fs.ValidPath(sub) || sub == "." {
			return fmtErr("invalid upstream path %q", sub)
		}
		sha += ":" + sub
	}
	args := []string{"-C", cacheDir, "archive", "--format=tar", "--", sha}
	archive := commandCtx(ctx, "git", args...)
	var archiveErr bytes.Buffer
	archive.Stderr = &archiveErr
	tar := commandCtx(ctx, "tar", "-x", "-C", tmp)
	pipe, err := archive.StdoutPipe()
	if err != nil {
		return err
	}
	tar.Stdin = pipe
	var errOut bytes.Buffer
	tar.Stderr = &errOut
	if err := archive.Start(); err != nil {
		return err
	}
	if err := tar.Run(); err != nil {
		pipe.Close()
		archive.Wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmtErr("extract upstream tree: %s", strings.TrimSpace(errOut.String()))
	}
	if err := archive.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmtErr("archive upstream %q: %w: %s", sub, err, strings.TrimSpace(archiveErr.String()))
	}

	return moveContents(ctx, tmp, dst)
}

// moveContents moves every entry of src into dst (cross-device safe).
func moveContents(ctx context.Context, src, dst string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		from := filepath.Join(src, e.Name())
		to := filepath.Join(dst, e.Name())
		if err := os.Rename(from, to); err != nil {
			if err := copyTree(from, to); err != nil {
				return err
			}
			if err := os.RemoveAll(from); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyTree(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		if err := os.MkdirAll(dst, fi.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyTree(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	if !fi.Mode().IsRegular() {
		return nil // skip symlinks/special files during cross-device fallback
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, fi.Mode().Perm())
}

func head7(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// Staleness is the update outlook for one upstream-backed skill.
type Staleness struct {
	Name     string
	Behind   int // -1 unknown
	UpToDate bool
	Diverged bool
	Err      error
}

// CheckStaleness fetches each distinct upstream once and reports how far
// behind each skill is and whether local changes block a fast-forward.
func CheckStaleness(hub string, m *Manifest) []Staleness {
	out, _ := CheckStalenessCtx(context.Background(), hub, m)
	return out
}

func CheckStalenessCtx(ctx context.Context, hub string, m *Manifest) ([]Staleness, error) {
	var out []Staleness
	var batch UpstreamBatch
	names := sortedNames(m.Skills)
	for _, name := range names {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		meta := m.Skills[name]
		st := Staleness{Name: name}
		skill, ok := FindSkillRel(hub, name)
		if !ok {
			st.Err = fmtErr("skill %q not found in hub", name)
			out = append(out, st)
			continue
		}
		cacheDir, err := batch.repositoryCtx(ctx, meta.Source)
		if err == nil {
			var head string
			head, err = resolveUpstreamHead(ctx, cacheDir, meta.Ref)
			if err == nil {
				st.Behind = behindCount(ctx, cacheDir, meta.Synced, head)
				st.UpToDate = head == meta.Synced
				st.Diverged, err = hasLocalChanges(ctx, hub, skill, meta, cacheDir)
			}
		}
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		st.Err = err
		out = append(out, st)
	}
	return out, ctx.Err()
}

// ShortSha abbreviates a commit sha for display.
func ShortSha(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// FindSkillRel locates a skill's hub-relative path by leaf name (top or nested one level).
func FindSkillRel(hub, leaf string) (string, bool) {
	direct := filepath.Join(hub, leaf)
	if fi, err := os.Stat(filepath.Join(direct, "SKILL.md")); err == nil && !fi.IsDir() {
		return leaf, true
	}
	entries, err := os.ReadDir(hub)
	if err != nil {
		return "", false
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		nested := filepath.Join(hub, e.Name(), leaf)
		if fi, err := os.Stat(filepath.Join(nested, "SKILL.md")); err == nil && !fi.IsDir() {
			return e.Name() + "/" + leaf, true
		}
	}
	return "", false
}
