package core

import (
	"context"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
)

type ImportSkillRequest struct {
	Name      string `json:"name"`
	Source    string `json:"source"`
	Ref       string `json:"ref"`
	Path      string `json:"path"`
	TargetSha string `json:"targetSha"`
}

type RemoteSkillFile struct {
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	IsScript bool   `json:"isScript"`
}

type RemoteSkillPreview struct {
	Head        string            `json:"head"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Body        string            `json:"body"`
	Files       []RemoteSkillFile `json:"files"`
	TotalFiles  int               `json:"totalFiles"`
	TotalBytes  int64             `json:"totalBytes"`
}

// Catalog entries originate outside the Hub. Never accept local Git paths,
// credentials or a revision expression in place of a branch, tag or commit.
func validateSkillLocation(name, source, ref, sub string) error {
	if !fs.ValidPath(name) || !filepath.IsLocal(name) || strings.HasPrefix(name, ".") ||
		strings.ContainsAny(name, "/\\:") || strings.TrimSpace(name) != name || strings.IndexFunc(name, unicode.IsControl) >= 0 ||
		strings.EqualFold(name, manifestFileName) || strings.EqualFold(name, "feeds.toml") || strings.EqualFold(name, "SKILL.md") {
		return errors.New("无效的 Skill 目录名")
	}
	u, err := url.Parse(source)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		u.User != nil || strings.Trim(u.Path, "/") == "" || strings.ContainsAny(source, "?#\\") {
		return errors.New("请使用不含凭据、查询参数或片段的 HTTP(S) Git 仓库地址")
	}
	if ref != "" && (!fs.ValidPath(ref) || strings.HasPrefix(ref, "-") || strings.HasSuffix(ref, ".") ||
		strings.ContainsAny(ref, " ~^:?*[\\") || strings.IndexFunc(ref, unicode.IsControl) >= 0 ||
		strings.Contains(ref, "..") || strings.Contains(ref, "@{") || ref == "@") {
		return errors.New("无效的 Git 分支、标签或提交")
	}
	for part := range strings.SplitSeq(ref, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return errors.New("无效的 Git 分支、标签或提交")
		}
	}
	if sub != "" && (sub == "." || !fs.ValidPath(sub) || !filepath.IsLocal(sub) ||
		strings.ContainsAny(sub, "\\:") || strings.IndexFunc(sub, unicode.IsControl) >= 0) {
		return errors.New("无效的上游子目录")
	}
	return nil
}

func (r *ImportSkillRequest) validate(hub string) error {
	if hub == "" {
		return errors.New("请先选择 Hub")
	}
	if r.Name == "" {
		if r.Path != "" {
			r.Name = path.Base(r.Path)
		} else {
			name, err := cloneRepoName(r.Source)
			if err != nil {
				return err
			}
			r.Name = name
		}
	}
	if err := validateSkillLocation(r.Name, r.Source, r.Ref, r.Path); err != nil {
		return err
	}
	dir, err := upstreamCacheDir(r.Source)
	if err != nil {
		return err
	}
	return checkCacheOutsideHub(hub, dir)
}

func isScriptFile(file string, mode fs.FileMode) bool {
	if mode&0111 != 0 || strings.Contains("/"+file, "/scripts/") {
		return true
	}
	switch strings.ToLower(path.Ext(file)) {
	case ".sh", ".bash", ".zsh", ".fish", ".py", ".js", ".mjs", ".cjs", ".ts", ".rb", ".ps1", ".bat", ".cmd":
		return true
	}
	return false
}

// Inspect the same exported tree that updates use, including export-ignore rules.
func (r ImportSkillRequest) extract(ctx context.Context, dir, cache string) (RemoteSkillPreview, error) {
	var p RemoteSkillPreview
	var err error
	p.Head, err = resolveUpstreamHead(ctx, cache, r.Ref)
	if err != nil {
		return p, err
	}
	if r.TargetSha != "" && !strings.EqualFold(p.Head, r.TargetSha) {
		return p, ErrPreviewExpired
	}
	if err := materialize(ctx, cache, p.Head, r.Path, dir); err != nil {
		return p, err
	}
	var found bool
	err = fs.WalkDir(os.DirFS(dir), ".", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if strings.EqualFold(entry.Name(), ".git") {
			return ErrInvalidSkill
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmtErr("不支持导入符号链接或特殊文件 %q", rel)
		}
		if rel == "SKILL.md" {
			found = true
			if info.Size() > 1<<20 {
				return errors.New("SKILL.md 超过 1 MiB，无法完整预览")
			}
		}
		p.Files = append(p.Files, RemoteSkillFile{Path: rel, Bytes: info.Size(), IsScript: isScriptFile(rel, info.Mode())})
		p.TotalBytes += info.Size()
		return nil
	})
	if err != nil {
		return p, err
	}
	if !found {
		return p, ErrInvalidSkill
	}
	data, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return p, err
	}
	p.Body = string(data)
	p.Name, p.Description = ParseFrontmatter(p.Body)
	p.Name = firstNonEmpty(p.Name, r.Name)
	p.TotalFiles = len(p.Files)
	return p, nil
}

func PreviewRemoteSkill(ctx context.Context, hub string, req ImportSkillRequest) (RemoteSkillPreview, error) {
	if err := req.validate(hub); err != nil {
		return RemoteSkillPreview{}, err
	}
	cache, err := ensureBareClone(ctx, req.Source)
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

func checkImportDestination(hub, name string) error {
	if _, err := os.Lstat(filepath.Join(hub, name)); err == nil {
		return ErrConflict
	} else if !os.IsNotExist(err) {
		return err
	}
	for _, sk := range scanHubSkills(hub) {
		if sk.Name == name {
			return ErrConflict
		}
	}
	return nil
}

// ImportSkill publishes one reviewed snapshot and its Upstream without
// modifying Target links or committing the Hub.
func ImportSkill(ctx context.Context, hub string, req ImportSkillRequest) (string, error) {
	return new(UpstreamBatch).ImportSkill(ctx, hub, req)
}

func fullCommit(sha string) bool {
	if len(sha) != 40 && len(sha) != 64 {
		return false
	}
	_, err := hex.DecodeString(sha)
	return err == nil
}

// ImportSkill refreshes the selected repository once per batch. Each item
// still checks the reviewed commit and publishes its own manifest change.
func (b *UpstreamBatch) ImportSkill(ctx context.Context, hub string, req ImportSkillRequest) (string, error) {
	if !fullCommit(req.TargetSha) {
		return "", ErrInvalidPreview
	}
	if err := req.validate(hub); err != nil {
		return "", err
	}
	hub = canonicalize(mustAbs(hub))
	if err := checkImportDestination(hub, req.Name); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(hub, ".skillsend-import-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	// Keep the staged skill below the two levels visible to concurrent scans.
	stage := filepath.Join(tmp, "stage")
	dir := filepath.Join(stage, "skill")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	cache, err := b.repositoryCtx(ctx, req.Source)
	if err != nil {
		return "", err
	}
	p, err := req.extract(ctx, dir, cache)
	if err != nil {
		return "", err
	}
	tree, err := dirSignature(ctx, dir)
	if err != nil {
		return "", err
	}
	if err := checkImportDestination(hub, req.Name); err != nil {
		return "", err
	}
	if info, err := os.Lstat(filepath.Join(hub, manifestFileName)); err == nil && !info.Mode().IsRegular() {
		return "", ErrConflict
	}
	m, err := LoadManifest(hub)
	if err != nil {
		return "", err
	}
	if _, exists := m.Get(req.Name); exists {
		return "", ErrConflict
	}
	m.Set(req.Name, SkillMeta{Source: req.Source, Ref: req.Ref, Path: req.Path, Synced: p.Head, Tree: tree})
	if err := m.Save(stage); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := publishRestore(hub, stage, filepath.Join(hub, req.Name), nil, true); err != nil {
		return "", err
	}
	return req.Name, nil
}
