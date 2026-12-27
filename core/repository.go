package core

import (
	"archive/tar"
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
)

var ErrFileTooLarge = errors.New("文件超过 1 MiB，无法预览")

// ScanRepository reads Git metadata only. The selected directory is exported
// later, at the exact commit the user is reviewing.
func ScanRepository(ctx context.Context, hub, source, ref string) (string, []CatalogSkill, error) {
	req := ImportSkillRequest{Source: source, Ref: ref, Name: "repository"}
	if err := req.validate(hub); err != nil {
		return "", nil, err
	}
	cache, err := ensureBareClone(ctx, source)
	if err != nil {
		return "", nil, err
	}
	head, err := resolveUpstreamHead(ctx, cache, ref)
	if err != nil {
		return "", nil, err
	}
	var items []CatalogSkill
	err = streamRepository(ctx, cache, func(out io.Reader) error {
		reader := bufio.NewReader(out)
		for {
			record, err := reader.ReadString(0)
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			meta, file, ok := strings.Cut(strings.TrimSuffix(record, "\x00"), "\t")
			if !ok || !strings.HasPrefix(meta, "100") || path.Base(file) != "SKILL.md" {
				continue
			}
			dir, _ := path.Split(file)
			dir = strings.TrimSuffix(dir, "/")
			name := path.Base(dir)
			if dir == "" {
				name, err = cloneRepoName(source)
				if err != nil {
					return err
				}
			}
			if validateSkillLocation(name, source, ref, dir) != nil {
				continue
			}
			items = append(items, CatalogSkill{ID: file, Source: source, Ref: ref, Name: name, Path: dir})
		}
	}, "ls-tree", "-rz", head)
	return head, items, err
}

// Stream unbounded repository output instead of retaining unrelated file
// names or full archives in memory. Close the pipe early on a rejected entry.
func streamRepository(ctx context.Context, cache string, read func(io.Reader) error, args ...string) error {
	cmd := commandCtx(ctx, "git", args...)
	cmd.Dir = cache
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	err = read(out)
	if err == nil {
		_, err = io.Copy(io.Discard, out)
	}
	out.Close()
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	return waitErr
}

// PreviewRepositorySkill uses only the repository cache populated by the scan.
// ImportSkill refreshes and checks the ref again before publishing.
func PreviewRepositorySkill(ctx context.Context, hub string, req ImportSkillRequest) (RemoteSkillPreview, error) {
	if !fullCommit(req.TargetSha) {
		return RemoteSkillPreview{}, ErrInvalidPreview
	}
	if err := req.validate(hub); err != nil {
		return RemoteSkillPreview{}, err
	}
	cache, err := upstreamCacheDir(req.Source)
	if err != nil {
		return RemoteSkillPreview{}, err
	}
	dir, err := os.MkdirTemp("", "skillsend-preview-")
	if err != nil {
		return RemoteSkillPreview{}, err
	}
	defer os.RemoveAll(dir)
	return req.extract(ctx, dir, cache)
}

// ReadRemoteSkillFile reads a single member from the reviewed commit. Use the
// same archive root as materialize so Git honors export-ignore and export-subst.
func ReadRemoteSkillFile(ctx context.Context, hub string, req ImportSkillRequest, file string) ([]byte, error) {
	if !fullCommit(req.TargetSha) || !fs.ValidPath(file) || file == "." {
		return nil, ErrInvalidPreview
	}
	if err := req.validate(hub); err != nil {
		return nil, err
	}
	cache, err := upstreamCacheDir(req.Source)
	if err != nil {
		return nil, err
	}
	tree := req.TargetSha
	if req.Path != "" {
		tree += ":" + req.Path
	}
	var data []byte
	err = streamRepository(ctx, cache, func(out io.Reader) error {
		tr := tar.NewReader(out)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				return fs.ErrNotExist
			}
			if err != nil {
				return err
			}
			if h.Typeflag == tar.TypeDir && strings.HasPrefix(file, h.Name) {
				continue
			}
			if h.Name != file || h.Typeflag != tar.TypeReg {
				return ErrInvalidPreview
			}
			if h.Size > 1<<20 {
				return ErrFileTooLarge
			}
			data, err = io.ReadAll(tr)
			return err
		}
	}, "--literal-pathspecs", "archive", "--format=tar", "--", tree, file)
	return data, err
}
