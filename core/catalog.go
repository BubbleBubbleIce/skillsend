package core

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

//go:embed catalog.json
var builtinCatalog []byte

type Catalog struct {
	Feeds  []FeedStatus   `json:"feeds"`
	Skills []CatalogSkill `json:"skills"`
}

type FeedStatus struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	FetchedAt string `json:"fetchedAt"`
	LastError string `json:"lastError"`
}

type CatalogSkill struct {
	Feed        string   `json:"feed"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Source      string   `json:"source"`
	Ref         string   `json:"ref"`
	Path        string   `json:"path"`
	Description string   `json:"description"`
	CuratedNote string   `json:"curatedNote"`
	Author      string   `json:"author"`
	License     string   `json:"license"`
	UpdatedAt   string   `json:"updatedAt"`
	Tags        []string `json:"tags"`
	Featured    bool     `json:"featured"`
}

type catalogIndex struct {
	Version   int            `json:"version"`
	UpdatedAt string         `json:"updatedAt"`
	Skills    []CatalogSkill `json:"skills"`
}

func parseCatalog(data []byte, name string) (catalogIndex, error) {
	var index catalogIndex
	if err := json.Unmarshal(data, &index); err != nil {
		return catalogIndex{}, fmt.Errorf("索引 JSON 无效：%w", err)
	}
	if index.Version != 1 || index.Skills == nil {
		return catalogIndex{}, fmt.Errorf("索引必须为 version = 1 并包含 skills 数组")
	}
	seen := make(map[string]bool)
	for i := range index.Skills {
		s := &index.Skills[i]
		if strings.TrimSpace(s.ID) == "" || seen[s.ID] {
			return catalogIndex{}, fmt.Errorf("索引中第 %d 条 Skill 的 id 为空或重复", i+1)
		}
		seen[s.ID] = true
		if err := validateSkillLocation(s.Name, s.Source, s.Ref, s.Path); err != nil {
			return catalogIndex{}, fmt.Errorf("索引中第 %d 条 Skill 无效：%w", i+1, err)
		}
		s.Feed = name
		if s.Tags == nil {
			s.Tags = []string{}
		}
	}
	return index, nil
}

// Discover only contacts configured feeds on an explicit refresh.
func Discover(ctx context.Context, hub string, refresh bool) (Catalog, error) {
	var cfg struct {
		Builtin bool `toml:"builtin"`
		Feeds   []struct {
			Name    string `toml:"name"`
			URL     string `toml:"url"`
			Enabled *bool  `toml:"enabled"`
		} `toml:"feeds"`
	}
	cfg.Builtin = true
	path := filepath.Join(hub, "feeds.toml")
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return Catalog{}, fmt.Errorf("feeds.toml 必须是普通文件")
	}
	if _, err := toml.DecodeFile(path, &cfg); err != nil && !os.IsNotExist(err) {
		return Catalog{}, fmt.Errorf("无法读取 feeds.toml：%w", err)
	}

	result := Catalog{Feeds: []FeedStatus{}, Skills: []CatalogSkill{}}
	if cfg.Builtin {
		index, err := parseCatalog(builtinCatalog, "builtin")
		if err != nil {
			return Catalog{}, err
		}
		result.Feeds = append(result.Feeds, FeedStatus{Name: "builtin", FetchedAt: index.UpdatedAt})
		result.Skills = append(result.Skills, index.Skills...)
	}
	seen := map[string]bool{"builtin": true}
	for _, f := range cfg.Feeds {
		if f.Enabled != nil && !*f.Enabled {
			continue
		}
		name := strings.TrimSpace(f.Name)
		if name == "" || seen[name] {
			return Catalog{}, fmt.Errorf("feeds.toml 中的索引源名称为空、重复或使用了保留名 builtin")
		}
		seen[name] = true
		result.Feeds = append(result.Feeds, FeedStatus{Name: name, URL: f.URL})
	}
	for i := range result.Feeds {
		feed := &result.Feeds[i]
		if feed.Name == "builtin" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return Catalog{}, err
		}
		skills, err := feed.load(ctx, hub, refresh)
		if err != nil {
			feed.LastError = err.Error()
		}
		result.Skills = append(result.Skills, skills...)
	}
	return result, ctx.Err()
}

type feedCache struct {
	Data      json.RawMessage `json:"data,omitempty"`
	ETag      string          `json:"etag"`
	FetchedAt string          `json:"fetchedAt"`
	LastError string          `json:"lastError"`
}

// Resolve the nearest existing ancestor before creating a feed or Git cache.
func checkCacheOutsideHub(hub, dir string) error {
	for parent := mustAbs(dir); ; parent = filepath.Dir(parent) {
		resolved, err := filepath.EvalSymlinks(parent)
		if os.IsNotExist(err) && filepath.Dir(parent) != parent {
			continue
		}
		if err != nil {
			return err
		}
		if insideDir(resolved, canonicalize(mustAbs(hub))) {
			return fmt.Errorf("缓存目录必须位于 Hub 之外")
		}
		return nil
	}
}

func (f *FeedStatus) load(ctx context.Context, hub string, refresh bool) ([]CatalogSkill, error) {
	u, err := url.Parse(f.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		f.URL = ""
		return nil, fmt.Errorf("索引源需要不含凭据的 HTTP(S) 地址")
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, "skillsend", "discover")
	if err := checkCacheOutsideHub(hub, dir); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(f.URL))))
	var cache feedCache
	var index catalogIndex
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &cache)
		if err == nil && len(cache.Data) > 0 {
			index, err = parseCatalog(cache.Data, f.Name)
		}
	}
	if err != nil && !os.IsNotExist(err) {
		cache = feedCache{LastError: "索引缓存读取失败，请重新刷新"}
	}
	f.FetchedAt, f.LastError = cache.FetchedAt, cache.LastError
	if !refresh {
		return index.Skills, nil
	}

	next, err := cache.fetch(ctx, f.URL)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var fresh catalogIndex
	if err == nil {
		fresh, err = parseCatalog(next.Data, f.Name)
	}
	if err != nil {
		next = cache
		next.LastError = err.Error()
		fresh = index
	} else {
		next.FetchedAt = time.Now().UTC().Format(time.RFC3339)
		next.LastError = ""
	}
	if err := next.save(path); err != nil {
		return index.Skills, fmt.Errorf("索引缓存写入失败：%w", err)
	}
	f.FetchedAt, f.LastError = next.FetchedAt, next.LastError
	return fresh.Skills, nil
}

func (c feedCache) fetch(ctx context.Context, address string) (feedCache, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return feedCache{}, err
	}
	if c.ETag != "" {
		req.Header.Set("If-None-Match", c.ETag)
	}
	client := http.Client{Timeout: 15 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return feedCache{}, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified && c.ETag != "" {
		return c, nil
	}
	if res.StatusCode != http.StatusOK {
		return feedCache{}, fmt.Errorf("刷新索引失败：HTTP %d", res.StatusCode)
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return feedCache{}, err
	}
	if len(data) > limit {
		return feedCache{}, fmt.Errorf("索引超过 2 MiB 上限")
	}
	return feedCache{Data: data, ETag: res.Header.Get("ETag")}, nil
}

// Publish metadata and the last valid index together for concurrent readers.
func (c feedCache) save(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".feed-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := json.NewEncoder(tmp).Encode(c); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
