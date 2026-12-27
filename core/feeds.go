package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"unicode"

	"github.com/BurntSushi/toml"
)

type feedEntry struct {
	Name    string `toml:"name"`
	URL     string `toml:"url"`
	Enabled *bool  `toml:"enabled"`
}

func (e feedEntry) active() bool { return e.Enabled == nil || *e.Enabled }

type feedConfig struct {
	Builtin bool        `toml:"builtin"`
	Feeds   []feedEntry `toml:"feeds"`
	text    []byte
	mode    os.FileMode
}

func readFeedConfig(hub string) (feedConfig, error) {
	cfg := feedConfig{Builtin: true, mode: 0644}
	if hub == "" {
		return cfg, errors.New("请先设置 Hub")
	}
	path := filepath.Join(hub, "feeds.toml")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if !info.Mode().IsRegular() {
		return cfg, errors.New("feeds.toml 必须是普通文件")
	}
	cfg.mode = info.Mode().Perm()
	cfg.text, err = os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := toml.Unmarshal(cfg.text, &cfg); err != nil {
		return cfg, fmt.Errorf("无法读取 feeds.toml：%w", err)
	}
	return cfg, nil
}

func (c feedConfig) revision() string {
	if c.text == nil {
		return "missing"
	}
	return fmt.Sprintf("%x", sha256.Sum256(c.text))
}

var ErrFeedsChanged = errors.New("feeds.toml 已在其他位置修改，请重新读取后再试")

type ManagedFeed struct {
	FeedStatus
	Enabled bool `json:"enabled"`
	Count   int  `json:"count"`
}

type FeedList struct {
	Revision string        `json:"revision"`
	Feeds    []ManagedFeed `json:"feeds"`
}

// ListFeeds includes disabled sources. Index zero is the built-in catalog.
// Only a positive refresh index makes a network request.
func ListFeeds(ctx context.Context, hub, revision string, refresh int) (FeedList, error) {
	cfg, err := readFeedConfig(hub)
	if err != nil {
		return FeedList{}, err
	}
	if refresh != 0 {
		if revision != cfg.revision() {
			return FeedList{}, ErrFeedsChanged
		}
		if refresh < 1 || refresh > len(cfg.Feeds) || !cfg.Feeds[refresh-1].active() {
			return FeedList{}, errors.New("请选择已启用的自定义索引源")
		}
	}
	index, err := parseCatalog(builtinCatalog, "builtin")
	if err != nil {
		return FeedList{}, err
	}
	list := FeedList{Revision: cfg.revision(), Feeds: []ManagedFeed{{
		FeedStatus: FeedStatus{Name: "builtin", FetchedAt: index.UpdatedAt},
		Enabled:    cfg.Builtin, Count: len(index.Skills),
	}}}
	for i, entry := range cfg.Feeds {
		if err := ctx.Err(); err != nil {
			return FeedList{}, err
		}
		f := ManagedFeed{FeedStatus: FeedStatus{Name: strings.TrimSpace(entry.Name), URL: entry.URL}, Enabled: entry.active()}
		skills, err := f.load(ctx, hub, i+1 == refresh)
		if err != nil {
			f.LastError = err.Error()
		}
		f.Count = len(skills)
		list.Feeds = append(list.Feeds, f)
	}
	return list, ctx.Err()
}

// TestFeed validates the current response without changing the config or cache.
func TestFeed(ctx context.Context, address string) (int, error) {
	if err := validateFeedURL(address); err != nil {
		return 0, err
	}
	data, err := (feedCache{}).fetch(ctx, address)
	if err != nil {
		return 0, err
	}
	index, err := parseCatalog(data.Data, "")
	return len(index.Skills), err
}

type FeedChange struct {
	Revision string `json:"revision"`
	Action   string `json:"action"`
	Index    int    `json:"index"`
	Name     string `json:"name"`
	URL      string `json:"url"`
}

func SaveFeed(hub string, change FeedChange) error {
	cfg, err := readFeedConfig(hub)
	if err != nil {
		return err
	}
	if cfg.revision() != change.Revision {
		return ErrFeedsChanged
	}
	i := change.Index
	if i < 0 || i > len(cfg.Feeds) {
		return errors.New("请选择有效的索引源")
	}
	switch change.Action {
	case "add", "edit":
		if (change.Action == "add") != (i == 0) {
			return errors.New("内置精选无法编辑")
		}
		change.Name, change.URL = strings.TrimSpace(change.Name), strings.TrimSpace(change.URL)
	case "toggle":
		if i > 0 && !cfg.Feeds[i-1].active() {
			change.Name, change.URL = strings.TrimSpace(cfg.Feeds[i-1].Name), cfg.Feeds[i-1].URL
		} else {
			return cfg.publish(hub, change)
		}
	case "remove":
		if i == 0 {
			return errors.New("内置精选无法移除")
		}
		return cfg.publish(hub, change)
	default:
		return errors.New("未知的索引源操作")
	}
	if change.Name == "" || change.Name == "builtin" || strings.IndexFunc(change.Name, unicode.IsControl) >= 0 {
		return errors.New("请输入有效名称，保留名 builtin 不可用")
	}
	for j, f := range cfg.Feeds {
		if i != j+1 && strings.TrimSpace(f.Name) == change.Name {
			return errors.New("该名称已被其他索引源使用")
		}
	}
	if err := validateFeedURL(change.URL); err != nil {
		return err
	}
	return cfg.publish(hub, change)
}

var (
	feedHeader = regexp.MustCompile(`(?m)^[ \t]*\[\[[ \t]*feeds[ \t]*\]\][ \t]*(?:#.*)?\r?$`)
	tableStart = regexp.MustCompile(`(?m)^[ \t]*\[`)
	feedValue  = regexp.MustCompile(`(?m)^[ \t]*(builtin|name|url|enabled)[ \t]*=[ \t]*("(?:[^"\\\n]|\\.)*"|'[^'\n]*'|true|false)[ \t]*(?:#.*)?\r?$`)
	manualFeed = errors.New("无法无损修改当前格式，请在 Hub 中手动编辑 feeds.toml")
)

// Patch only the selected [[feeds]] table, then compare the full parsed
// document (including unknown fields) before writing anything.
func (c feedConfig) patch(change FeedChange) ([]byte, error) {
	var want, check map[string]any
	if err := toml.Unmarshal(c.text, &want); err != nil {
		return nil, err
	}
	items, _ := want["feeds"].([]map[string]any)
	headers := feedHeader.FindAllIndex(c.text, -1)
	if len(items) != len(c.Feeds) || len(items) != len(headers) {
		return nil, manualFeed
	}
	eol := "\n"
	if bytes.Contains(c.text, []byte("\r\n")) {
		eol = "\r\n"
	}
	i := change.Index
	start, body, end := 0, 0, len(c.text)
	if i > 0 {
		start, body = headers[i-1][0], headers[i-1][1]
	}
	if change.Action == "add" {
		start = end
	} else if next := tableStart.FindIndex(c.text[body:]); next != nil {
		end = body + next[0]
	}
	var out bytes.Buffer
	out.Write(c.text[:start])
	if change.Action == "remove" {
		items = append(items[:i-1], items[i:]...)
		if len(items) == 0 {
			delete(want, "feeds")
		} else {
			want["feeds"] = items
		}
		for line := range bytes.SplitAfterSeq(c.text[start:end], []byte("\n")) {
			if bytes.HasPrefix(bytes.TrimSpace(line), []byte("#")) {
				out.Write(line)
			}
		}
	} else {
		target := want
		if change.Action == "add" {
			target = map[string]any{}
			want["feeds"] = append(items, target)
			if start > 0 {
				out.WriteString(eol)
			}
			out.WriteString("[[feeds]]" + eol)
		} else if i > 0 {
			target = items[i-1]
		}
		values := map[string]any{}
		if change.Action != "toggle" {
			values["name"], values["url"] = change.Name, change.URL
		} else if i == 0 {
			values["builtin"] = !c.Builtin
		} else {
			values["enabled"] = !c.Feeds[i-1].active()
		}
		block := c.text[start:end]
		prev := 0
		for _, m := range feedValue.FindAllSubmatchIndex(block, -1) {
			key := string(block[m[2]:m[3]])
			if value, ok := values[key]; ok {
				out.Write(block[prev:m[4]])
				if target[key] == value {
					out.Write(block[m[4]:m[5]])
				} else {
					fmt.Fprintf(&out, "%#v", value)
				}
				target[key] = value
				delete(values, key)
				prev = m[5]
			}
		}
		out.Write(block[prev:])
		for _, key := range []string{"builtin", "name", "url", "enabled"} {
			if value, ok := values[key]; ok {
				if out.Len() > 0 && !bytes.HasSuffix(out.Bytes(), []byte("\n")) {
					out.WriteString(eol)
				}
				fmt.Fprintf(&out, "%s = %#v%s", key, value, eol)
				target[key] = value
			}
		}
	}
	out.Write(c.text[end:])
	if toml.Unmarshal(out.Bytes(), &check) != nil || !reflect.DeepEqual(want, check) {
		return nil, manualFeed
	}
	return out.Bytes(), nil
}

func (c feedConfig) publish(hub string, change FeedChange) error {
	updated, err := c.patch(change)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(hub, ".skillberth-feeds-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(updated); err == nil {
		err = tmp.Chmod(c.mode)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	current, err := readFeedConfig(hub)
	if err != nil {
		return err
	}
	if current.revision() != change.Revision {
		return ErrFeedsChanged
	}
	return os.Rename(tmp.Name(), filepath.Join(hub, "feeds.toml"))
}
