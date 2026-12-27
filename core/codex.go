package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

type CodexPlugin struct {
	ID      string   `json:"id"`
	Enabled *bool    `json:"enabled"`
	Version string   `json:"version"`
	Skills  []string `json:"skills"`
	Warning string   `json:"warning,omitempty"`
}

func CodexHome() (string, error) {
	if home := os.Getenv("CODEX_HOME"); home != "" {
		return home, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".codex"), err
}

func CodexPlugins() ([]CodexPlugin, error) {
	home, err := CodexHome()
	if err != nil {
		return nil, err
	}
	var cfg struct {
		Plugins map[string]struct{ Enabled *bool }
	}
	_, err = toml.DecodeFile(filepath.Join(home, "config.toml"), &cfg)
	if err != nil && !os.IsNotExist(err) {
		return nil, errors.New("无法读取 Codex config.toml，请检查格式及权限")
	}
	cache := filepath.Join(home, "plugins", "cache")
	ids := map[string]*bool{}
	for id, p := range cfg.Plugins {
		ids[id] = p.Enabled
	}
	// Remote installs may have no local enabled setting.
	markets, err := os.ReadDir(cache)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, market := range markets {
		if !market.IsDir() {
			continue
		}
		entries, _ := os.ReadDir(filepath.Join(cache, market.Name()))
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			id := entry.Name() + "@" + market.Name()
			if _, ok := ids[id]; ok {
				continue
			}
			if _, err := os.Stat(filepath.Join(cache, market.Name(), entry.Name(), ".codex-remote-plugin-install.json")); err == nil {
				ids[id] = nil
			}
		}
	}
	result := make([]CodexPlugin, 0, len(ids))
	for id, on := range ids {
		name, market, ok := strings.Cut(id, "@")
		if !ok || !filepath.IsLocal(name) || !filepath.IsLocal(market) || filepath.Base(name) != name || filepath.Base(market) != market || name == "." || market == "." {
			continue
		}
		p := CodexPlugin{ID: id, Enabled: on}
		p.loadSkills(filepath.Join(cache, market, name))
		result = append(result, p)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result, nil
}

func (p *CodexPlugin) loadSkills(dir string) {
	p.Warning = "未找到可读的插件清单"
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, err := root.Stat(filepath.Join(entry.Name(), ".codex-plugin", "plugin.json")); err != nil {
			continue
		}
		if p.Version != "" {
			p.Version = ""
			p.Warning = "存在多个缓存版本，无法确定当前 Skills"
			return
		}
		p.Version = entry.Name()
	}
	if p.Version == "" {
		return
	}
	pkg, err := root.OpenRoot(p.Version)
	if err != nil {
		return
	}
	defer pkg.Close()
	data, err := pkg.ReadFile(".codex-plugin/plugin.json")
	var manifest struct{ Skills string }
	if err != nil || json.Unmarshal(data, &manifest) != nil {
		return
	}
	p.Warning = ""
	if manifest.Skills == "" {
		manifest.Skills = "skills"
	}
	skills, err := pkg.OpenRoot(manifest.Skills)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		p.Warning = "无法读取 Skills 目录"
		return
	}
	defer skills.Close()
	dirs, err := fs.ReadDir(skills.FS(), ".")
	if err != nil {
		p.Warning = "无法读取 Skills 目录"
		return
	}
	for _, d := range dirs {
		if !d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			continue
		}
		data, err := skills.ReadFile(filepath.Join(d.Name(), "SKILL.md"))
		if err != nil {
			continue
		}
		name, _ := ParseFrontmatter(string(data))
		p.Skills = append(p.Skills, firstNonEmpty(name, d.Name()))
	}
}

var pluginHeader = regexp.MustCompile(`^\s*\[\s*plugins\s*\.\s*("[^"]+"|'[^']+')\s*\](\s*#.*)?\s*$`)
var enabledLine = regexp.MustCompile(`^\s*enabled\s*=\s*(true|false)(\s*#.*)?\s*$`)

func SetCodexPlugin(id string, on bool) error {
	home, err := CodexHome()
	if err != nil {
		return err
	}
	path, err := filepath.EvalSymlinks(filepath.Join(home, "config.toml"))
	if err != nil {
		return err
	}
	original, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var cfg map[string]any
	invalid := errors.New("无法安全修改该插件，请检查 Codex 配置并重新打开插件列表")
	if toml.Unmarshal(original, &cfg) != nil {
		return invalid
	}
	plugins, _ := cfg["plugins"].(map[string]any)
	plugin, _ := plugins[id].(map[string]any)
	old, ok := plugin["enabled"].(bool)
	if !ok || !strings.Contains(id, "@") {
		return invalid
	}
	if old == on {
		return nil
	}
	plugin["enabled"] = on
	// Preserve comments and formatting, then verify the entire parsed document.
	active := false
	offset := 0
	for line := range bytes.SplitAfterSeq(original, []byte("\n")) {
		if bytes.HasPrefix(bytes.TrimSpace(line), []byte("[")) {
			match := pluginHeader.FindSubmatch(line)
			active = match != nil && string(match[1][1:len(match[1])-1]) == id
		} else if active {
			if loc := enabledLine.FindSubmatchIndex(line); loc != nil {
				updated := bytes.Clone(original[:offset+loc[2]])
				updated = fmt.Append(updated, on)
				updated = append(updated, original[offset+loc[3]:]...)
				var check map[string]any
				if toml.Unmarshal(updated, &check) == nil && reflect.DeepEqual(check, cfg) {
					return replaceCodexConfig(path, original, updated)
				}
			}
		}
		offset += len(line)
	}
	return invalid
}

func replaceCodexConfig(path string, original, updated []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".skillberth-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(updated)
	if err == nil {
		err = tmp.Chmod(info.Mode().Perm())
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, original) {
		return errors.New("Codex 配置已变化，请重新打开插件列表")
	}
	return os.Rename(tmp.Name(), path)
}
