package webui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/BubbleBubbleIce/skillsend/core"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

func (s *Server) registerFiles(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/skill/files", s.handleFiles)
}

type fileRequest struct {
	Rel       string                   `json:"rel,omitempty"`
	Entry     *core.ImportSkillRequest `json:"entry,omitempty"`
	FileToken string                   `json:"fileToken,omitempty"`
	File      string                   `json:"file,omitempty"`
}

type fileInfo struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

type fileView struct {
	Content     string `json:"content,omitempty"`
	HTML        string `json:"html,omitempty"`
	Unavailable string `json:"unavailable,omitempty"`
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	var req fileRequest
	if !readJSON(w, r, &req) {
		return
	}
	if s.hub == "" {
		writeError(w, http.StatusConflict, "请先设置 Hub")
		return
	}
	if (req.Rel == "") == (req.Entry == nil) || req.File != "" && !validFilePath(req.File) {
		writeError(w, http.StatusBadRequest, "无效的文件路径")
		return
	}
	var data []byte
	var err error
	if req.Entry != nil {
		if req.File == "" || !verifyReviewed(*req.Entry, req.Entry.TargetSha, req.FileToken) {
			writeError(w, http.StatusConflict, "请重新预览此 Skill")
			return
		}
		data, err = core.ReadRemoteSkillFile(r.Context(), s.hub, *req.Entry, req.File)
	} else {
		root, openErr := openSkillRoot(s.hub, req.Rel)
		if openErr != nil {
			failOperation(w, openErr)
			return
		}
		defer root.Close()
		if req.File == "" {
			files, err := listSkillFiles(r.Context(), root)
			if err != nil {
				failOperation(w, err)
				return
			}
			writeJSON(w, http.StatusOK, files)
			return
		}
		data, err = readSkillFile(root, req.File)
	}
	view, err := previewFile(req.File, data, err)
	if err != nil {
		failOperation(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func previewFile(name string, data []byte, err error) (fileView, error) {
	var view fileView
	switch {
	case errors.Is(err, core.ErrFileTooLarge):
		view.Unavailable = "超过 1 MiB，仅显示文件信息"
	case err != nil:
		return fileView{}, err
	case !utf8.Valid(data) || bytes.IndexFunc(data, func(r rune) bool {
		return r < ' ' && r != '\t' && r != '\r' && r != '\n' && r != '\f'
	}) >= 0:
		view.Unavailable = "二进制或非 UTF-8 文件，仅显示文件信息"
	default:
		view.Content = string(data)
		switch strings.ToLower(filepath.Ext(name)) {
		case ".md", ".markdown":
			var buf bytes.Buffer
			if err := fileMarkdown.Convert([]byte(stripFrontmatter(view.Content)), &buf); err != nil {
				return fileView{}, err
			}
			view.HTML = buf.String()
		}
	}
	return view, nil
}

func validFilePath(name string) bool {
	if !fs.ValidPath(name) || name == "." || strings.ContainsRune(name, '\\') || !filepath.IsLocal(name) {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

func openSkillRoot(hub, rel string) (*os.Root, error) {
	if _, err := core.SkillDirectory(hub, rel); err != nil {
		return nil, err
	}
	parent, err := os.OpenRoot(hub)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	return parent.OpenRoot(filepath.FromSlash(rel))
}

func listSkillFiles(ctx context.Context, root *os.Root) ([]fileInfo, error) {
	files := []fileInfo{}
	err := fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path != "." && !validFilePath(path) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			if info.Mode().IsRegular() {
				files = append(files, fileInfo{path, info.Size()})
			}
		}
		return nil
	})
	return files, err
}

func readSkillFile(root *os.Root, name string) ([]byte, error) {
	// Reject links even within the Skill. Root confines the open if a path
	// component is replaced after this check.
	var prefix string
	var info fs.FileInfo
	var err error
	for part := range strings.SplitSeq(name, "/") {
		prefix = filepath.Join(prefix, part)
		info, err = root.Lstat(prefix)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return nil, core.ErrInvalidPreview
		}
	}
	if !info.Mode().IsRegular() {
		return nil, core.ErrInvalidPreview
	}
	const limit = 1 << 20
	if info.Size() > limit {
		return nil, core.ErrFileTooLarge
	}
	f, err := root.Open(prefix)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if len(data) > limit {
		return nil, core.ErrFileTooLarge
	}
	return data, err
}

// Keep labels, never emit a navigation target or load a Markdown resource.
type inertLinks struct{}

func (inertLinks) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	text := func(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if link, ok := n.(*ast.AutoLink); ok && entering {
			_, err := w.Write(util.EscapeHTML(link.Label(source)))
			return ast.WalkContinue, err
		}
		return ast.WalkContinue, nil
	}
	reg.Register(ast.KindAutoLink, text)
	reg.Register(ast.KindLink, text)
	reg.Register(ast.KindImage, text)
}

var fileMarkdown = goldmark.New(goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(inertLinks{}, 100))))
