package core

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

type ProfileChange struct {
	LinkRule
	Path string `json:"path"`
}

type ProfilePlan struct {
	Changes   []ProfileChange `json:"changes"`
	Blocked   []string        `json:"blocked"`
	Unchanged int             `json:"unchanged"`
	Review    string          `json:"review"`
}

func (p Profile) validate(targets int) error {
	if len(p.Rules) == 0 {
		return errors.New("至少指定一个要启用或停用的链接")
	}
	seen := map[[2]string]bool{}
	for _, r := range p.Rules {
		i, err := strconv.Atoi(r.Target)
		key := [2]string{r.Skill, r.Target}
		if err != nil || i < 0 || i >= targets || strconv.Itoa(i) != r.Target || r.Skill == "" || (r.Mode != "on" && r.Mode != "off") || seen[key] {
			return errors.New("场景包含无效或重复的规则")
		}
		seen[key] = true
	}
	return nil
}

func directLink(link, dir string) bool {
	to, err := os.Readlink(link)
	if err != nil {
		return false
	}
	if !filepath.IsAbs(to) {
		to = filepath.Join(filepath.Dir(link), to)
	}
	// macOS exposes /var through /private/var. Resolve the parent only,
	// leaving the last component intact to distinguish chained links.
	to = filepath.Clean(to)
	return filepath.Join(canonicalize(filepath.Dir(to)), filepath.Base(to)) == dir
}

// PlanProfile never infers removals from the absence of a rule.
func PlanProfile(st *State, p Profile) (ProfilePlan, error) {
	plan := ProfilePlan{Changes: []ProfileChange{}, Blocked: []string{}}
	if err := p.validate(len(st.Targets)); err != nil {
		return plan, err
	}
	paths := map[string]bool{}
	locations := make([]string, len(st.Targets))
	aliases := map[[2]string]bool{}
	chained := map[string]bool{}
	for i, t := range st.Targets {
		locations[i] = canonicalize(mustAbs(t.Path))
		for _, entry := range t.Entries {
			if entry.Kind != KindHubLink {
				continue
			}
			if entry.Name != filepath.Base(entry.HubSkill) {
				aliases[[2]string{t.Path, entry.HubSkill}] = true
			}
			if !directLink(entry.LinkPath, filepath.Join(st.Hub, entry.HubSkill)) {
				chained[entry.HubSkill] = true
			}
		}
	}
	for _, r := range p.Rules {
		i, _ := strconv.Atoi(r.Target)
		t := st.Targets[i]
		leaf := filepath.Base(r.Skill)
		target := locations[i]
		link := filepath.Join(target, leaf)
		block := func(reason string) {
			plan.Blocked = append(plan.Blocked, fmt.Sprintf("%s · %s — %s", r.Skill, TargetName(t.Path), reason))
		}
		dir, err := SkillDirectory(st.Hub, r.Skill)
		if err != nil {
			block("Skill 缺失或路径已变化")
			continue
		}
		if t.Missing || insideDir(target, st.Hub) || reservedTargetEntry(t.Path, leaf) {
			block("Target 不存在或不可用")
			continue
		}
		if paths[link] {
			block("多条规则指向同一路径")
			continue
		}
		paths[link] = true
		_, err = os.Lstat(link)
		exists := err == nil
		if exists && !directLink(link, dir) || err != nil && !os.IsNotExist(err) {
			block("同名占用、非直链或无法访问")
			continue
		}
		// Removing a first hop could break another Target that was left alone.
		if aliases[[2]string{t.Path, r.Skill}] || (exists && r.Mode == "off" && chained[r.Skill]) {
			block("有别名或链式链接，请在 Targets 核对")
			continue
		}
		if exists == (r.Mode == "on") {
			plan.Unchanged++
			continue
		}
		plan.Changes = append(plan.Changes, ProfileChange{r, link})
	}
	data, _ := json.Marshal(plan)
	plan.Review = fmt.Sprintf("%x", sha256.Sum256(data))
	return plan, nil
}

// ApplyProfile checks the complete reviewed scope before making any change.
// On an I/O error, return the number already applied so callers can re-scan.
func ApplyProfile(st *State, p Profile, review string) (int, error) {
	plan, err := PlanProfile(st, p)
	if err != nil {
		return 0, err
	}
	if len(plan.Blocked) > 0 || review != plan.Review {
		return 0, ErrPreviewExpired
	}
	for i, c := range plan.Changes {
		dir, err := SkillDirectory(st.Hub, c.Skill)
		if err != nil {
			return i, err
		}
		target := filepath.Dir(c.Path)
		if c.Mode == "on" {
			err = Enable(st.Hub, target, c.Skill)
		} else if !directLink(c.Path, dir) {
			err = ErrPreviewExpired
		} else {
			err = Disable(st.Hub, target, filepath.Base(c.Skill))
		}
		if err != nil {
			return i, err
		}
	}
	return len(plan.Changes), nil
}
