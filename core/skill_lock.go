package core

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var githubRepo = regexp.MustCompile(`^[A-Za-z0-9_-]+/[A-Za-z0-9_.-]+$`)
var commitSHA = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// The skills CLI lock is optional. Only infer GitHub URLs from owner/repo,
// never pass an arbitrary lock-file URL to Git.
func isAgentsTarget(target string) bool {
	return filepath.Base(filepath.Dir(target)) == ".agents" && filepath.Base(target) == "skills"
}

func lockedSkills(target string) map[string]SkillMeta {
	parent := filepath.Dir(target)
	if !isAgentsTarget(target) {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(parent, ".skill-lock.json"))
	if err != nil {
		return nil
	}
	var lock struct {
		Skills map[string]struct{ Source, SourceType, SkillPath, Commit string }
	}
	if json.Unmarshal(data, &lock) != nil {
		return nil
	}
	result := make(map[string]SkillMeta)
	for name, s := range lock.Skills {
		if s.SourceType != "github" || !githubRepo.MatchString(s.Source) || path.Clean(s.Source) != s.Source {
			continue
		}
		if !fs.ValidPath(s.SkillPath) || path.Base(s.SkillPath) != "SKILL.md" || strings.Contains(s.SkillPath, "\\") {
			continue
		}
		meta := SkillMeta{Source: "https://github.com/" + s.Source + ".git"}
		if sub := path.Dir(s.SkillPath); sub != "." {
			meta.Path = sub
		}
		if commitSHA.MatchString(s.Commit) {
			meta.Synced = s.Commit
		}
		result[name] = meta
	}
	return result
}
