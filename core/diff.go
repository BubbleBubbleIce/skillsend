package core

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// FileChange keeps Git's status and both paths of a rename together.
type FileChange struct {
	Status  string `json:"status"`
	Path    string `json:"path"`
	OldPath string `json:"oldPath,omitempty"`
}

// HubChanges includes individual untracked files, without refreshing the index.
func HubChanges(dir string) ([]FileChange, error) {
	out, err := runGit(dir, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	var changes []FileChange
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i < len(fields); i++ {
		field := fields[i]
		if len(field) < 4 {
			continue
		}
		change := FileChange{Status: field[:2], Path: field[3:]}
		if strings.ContainsAny(change.Status, "RC") && i+1 < len(fields) {
			i++
			change.OldPath = fields[i]
		}
		changes = append(changes, change)
	}
	return changes, nil
}

// CommitScope previews the final working tree that CommitAll will stage.
// Renames appear as a deletion and addition, matching the per-path scope.
func CommitScope(dir string) ([]FileChange, error) {
	changes, err := HubChanges(dir)
	if err != nil {
		return nil, err
	}
	var scope []FileChange
	if _, err := runGit(dir, "rev-parse", "--verify", "HEAD"); err == nil {
		out, err := runGit(dir, "diff", "--no-ext-diff", "--no-renames", "--name-status", "-z", "HEAD", "--")
		if err != nil {
			return nil, err
		}
		fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
		for i := 0; i+1 < len(fields); i += 2 {
			scope = append(scope, FileChange{Status: fields[i], Path: fields[i+1]})
		}
		for _, change := range changes {
			if change.Status == "??" {
				scope = append(scope, FileChange{Status: "A", Path: change.Path})
			}
		}
	} else {
		// A new Hub has no HEAD yet. Only files still present will be staged.
		for _, change := range changes {
			if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(change.Path))); err == nil {
				scope = append(scope, FileChange{Status: "A", Path: change.Path})
			} else if !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	sort.Slice(scope, func(i, j int) bool { return scope[i].Path < scope[j].Path })
	return scope, nil
}

// FileDiff is read-only and shows the net change CommitAll would commit.
func FileDiff(dir string, change FileChange) (string, error) {
	if change.Status == "??" {
		return addedFileDiff(dir, change.Path)
	}
	if _, err := runGit(dir, "rev-parse", "--verify", "HEAD"); err != nil {
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(change.Path))); os.IsNotExist(err) {
			return "No file remains. Staging all will not include this file.\n", nil
		}
		return addedFileDiff(dir, change.Path)
	}
	args := []string{"--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--no-color", "HEAD", "--", change.Path}
	if change.OldPath != "" {
		args = append(args, change.OldPath)
	}
	out, err := runGit(dir, args...)
	if err == nil && out == "" && change.Status == "A" {
		return addedFileDiff(dir, change.Path)
	}
	if err == nil && out == "" {
		out = "No net change from HEAD. Staging all will not include this file.\n"
	}
	return out, err
}

func addedFileDiff(dir, path string) (string, error) {
	out, err := noIndexDiff(context.Background(), dir, os.DevNull, path, false, 0)
	if err == nil && out == "" {
		return "New empty file (0 bytes).\n", nil
	}
	return out, err
}

// Git exits with 1 for differences. Limit only on-demand previews, never Hub commit diffs.
func noIndexDiff(ctx context.Context, dir, left, right string, namesOnly bool, limit int64) (string, error) {
	args := []string{"diff", "--no-index", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames"}
	if namesOnly {
		args = append(args, "--name-status", "-z")
	}
	cmd := commandCtx(ctx, "git", append(args, "--", left, right)...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err = cmd.Start(); err != nil {
		return "", err
	}
	var reader io.Reader = pipe
	if limit > 0 {
		reader = io.LimitReader(pipe, limit+1)
	}
	data, readErr := io.ReadAll(reader)
	pipe.Close()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if readErr != nil {
		return "", readErr
	}
	if limit > 0 && int64(len(data)) > limit {
		return string(data[:limit]) + "\n… Diff truncated at 256 KiB.\n", nil
	}
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
			return "", fmtErr("git diff: %s: %w", strings.TrimSpace(stderr.String()), err)
		}
	}
	return string(data), nil
}

var ErrInvalidPreview = errors.New("invalid preview path or target commit")
var ErrPreviewExpired = errors.New("upstream commit unavailable in cache, preview again")

// PreviewUpstreamFileDiff compares against the exact cached commit without refreshing the remote.
func PreviewUpstreamFileDiff(ctx context.Context, hub, rel, targetSha, filePath string) (string, error) {
	if !fs.ValidPath(filePath) || filePath == "." || !filepath.IsLocal(filePath) || filepath.ToSlash(filePath) != filePath || isIgnoredTreePath(filePath) {
		return "", ErrInvalidPreview
	}
	if len(targetSha) != 40 && len(targetSha) != 64 {
		return "", ErrInvalidPreview
	}
	if _, err := hex.DecodeString(targetSha); err != nil {
		return "", ErrInvalidPreview
	}
	dir, err := SkillDirectory(hub, rel)
	if err != nil {
		return "", err
	}
	meta, err := SkillUpstream(hub, rel)
	if err != nil {
		return "", err
	}
	cache, err := upstreamCacheDir(meta.Source)
	if err != nil {
		return "", err
	}
	if _, err := runGitCtx(ctx, cache, "cat-file", "-e", targetSha+"^{commit}"); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", ErrPreviewExpired
	}
	tmp, err := os.MkdirTemp("", "skillsend-diff-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if err := materialize(ctx, cache, targetSha, meta.Path, tmp); err != nil {
		return "", err
	}
	// A symlink in a parent component must never expose a file outside either tree.
	tmp = canonicalize(tmp)
	paths := [2]string{dir, tmp}
	for i, base := range paths {
		path := filepath.Join(base, filepath.FromSlash(filePath))
		if canonicalize(filepath.Dir(path)) != filepath.Dir(path) {
			return "", ErrInvalidPreview
		}
		info, err := os.Lstat(path)
		switch {
		case os.IsNotExist(err):
			paths[i] = os.DevNull
		case err != nil:
			return "", err
		case !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0:
			return "", ErrInvalidPreview
		default:
			paths[i] = path
		}
	}
	if paths[0] == os.DevNull && paths[1] == os.DevNull {
		return "", ErrInvalidPreview
	}
	diff, err := noIndexDiff(ctx, "", paths[0], paths[1], false, 256<<10)
	if err != nil {
		return "", err
	}
	// Strip machine-specific prefixes only from Git's headers, never from file contents.
	end := strings.Index(diff, "\n@@")
	if end < 0 {
		end = len(diff)
	}
	header := diff[:end]
	for _, base := range []string{dir, tmp} {
		header = strings.ReplaceAll(header, strings.TrimPrefix(filepath.ToSlash(base), "/")+"/", "")
	}
	return header + diff[end:], nil
}
