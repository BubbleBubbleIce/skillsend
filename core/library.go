package core

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Library contains personal preferences only. Skill and Target state still
// comes from Scan, including after a manual change outside Skillberth.
type Library struct {
	Version  int                     `json:"version"`
	Items    map[string]Organization `json:"items"`
	Profiles []Profile               `json:"profiles"`
}

type Organization struct {
	Favorite bool     `json:"favorite"`
	Group    string   `json:"group"`
	Tags     []string `json:"tags"`
}

type Profile struct {
	Name  string     `json:"name"`
	Rules []LinkRule `json:"rules"`
}

// A missing rule means "keep". Target uses the stable DefaultTargets ID.
type LinkRule struct {
	Skill  string `json:"skill"`
	Target string `json:"target"`
	Mode   string `json:"mode"`
}

type LibraryEdit struct {
	Action   string       `json:"action"`
	Revision string       `json:"revision"`
	Skill    string       `json:"skill"`
	Item     Organization `json:"item"`
	Original string       `json:"original"`
	Profile  Profile      `json:"profile"`
}

var ErrLibraryChanged = errors.New("个人设置已变化，请刷新后重试")

func libraryPath(hub string) (string, error) {
	if hub == "" {
		return "", errors.New("请先设置 Hub")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".config", "skillsend", "libraries")
	if err := checkCacheOutsideHub(hub, dir); err != nil {
		return "", errors.New("个人设置目录必须位于 Hub 之外")
	}
	key := sha256.Sum256([]byte(canonicalize(mustAbs(hub))))
	return filepath.Join(dir, fmt.Sprintf("%x.json", key)), nil
}

func LoadLibrary(hub string) (Library, string, error) {
	lib := Library{Version: 1, Items: map[string]Organization{}, Profiles: []Profile{}}
	path, err := libraryPath(hub)
	if err != nil {
		return lib, "", err
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return lib, "missing", nil
	}
	if err != nil {
		return lib, "", err
	}
	if !info.Mode().IsRegular() {
		return lib, "", errors.New("个人设置必须为普通文件")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return lib, "", err
	}
	lib = Library{}
	if json.Unmarshal(data, &lib) != nil || lib.Version != 1 || lib.Items == nil || lib.Profiles == nil {
		return Library{}, "", errors.New("个人设置格式无效，请检查 " + path)
	}
	for _, p := range lib.Profiles {
		if !validLabel(p.Name) || p.validate(4) != nil {
			return Library{}, "", errors.New("场景配置无效，请检查 " + path)
		}
	}
	return lib, fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func validLabel(name string) bool {
	return name != "" && utf8.RuneCountInString(name) <= 64 && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (lib *Library) edit(hub string, change LibraryEdit, targets int) error {
	if change.Action == "organize" {
		if _, err := SkillDirectory(hub, change.Skill); err != nil {
			return err
		}
		item := change.Item
		item.Group = strings.TrimSpace(item.Group)
		if item.Group != "" && !validLabel(item.Group) {
			return errors.New("分组名称最多 64 个字符")
		}
		tags := []string{}
		seen := map[string]bool{}
		for _, tag := range item.Tags {
			tag = strings.TrimSpace(tag)
			key := strings.ToLower(tag)
			if tag == "" || seen[key] {
				continue
			}
			if !validLabel(tag) || strings.ContainsAny(tag, ",，") {
				return errors.New("每个标签最多 64 个字符，不能包含逗号")
			}
			seen[key] = true
			tags = append(tags, tag)
		}
		item.Tags = tags
		if !item.Favorite && item.Group == "" && len(tags) == 0 {
			delete(lib.Items, change.Skill)
		} else {
			lib.Items[change.Skill] = item
		}
		return nil
	}
	index := -1
	p := change.Profile
	p.Name = strings.TrimSpace(p.Name)
	for i, other := range lib.Profiles {
		if other.Name == change.Original {
			index = i
		} else if change.Action == "save" && strings.EqualFold(p.Name, other.Name) {
			return errors.New("已有同名场景")
		}
	}
	if change.Original != "" && index < 0 {
		return ErrLibraryChanged
	}
	if change.Action == "delete" && index >= 0 {
		lib.Profiles = append(lib.Profiles[:index], lib.Profiles[index+1:]...)
		return nil
	}
	if change.Action != "save" || !validLabel(p.Name) {
		return errors.New("请输入 1 至 64 个字符的场景名称")
	}
	if err := p.validate(targets); err != nil {
		return err
	}
	for _, rule := range p.Rules {
		if _, err := SkillDirectory(hub, rule.Skill); err != nil {
			return fmt.Errorf("请移除已失效的 Skill %s", rule.Skill)
		}
	}
	if index < 0 {
		lib.Profiles = append(lib.Profiles, p)
	} else {
		lib.Profiles[index] = p
	}
	return nil
}

func SaveLibrary(hub string, change LibraryEdit, targets int) error {
	lib, revision, err := LoadLibrary(hub)
	if err != nil {
		return err
	}
	if revision != change.Revision {
		return ErrLibraryChanged
	}
	if err := lib.edit(hub, change, targets); err != nil {
		return err
	}
	path, err := libraryPath(hub)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".library-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(lib)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	_, current, err := LoadLibrary(hub)
	if err != nil {
		return err
	}
	if current != revision {
		return ErrLibraryChanged
	}
	return os.Rename(f.Name(), path)
}
