package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

var (
	ErrInvalidBackup   = errors.New("备份不存在、已损坏或不属于当前 Hub")
	ErrRestoreConflict = errors.New("无法恢复")
	backupID           = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9]+$`)
)

func backupRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "skillsend", "backups"), nil
}

type Backup struct {
	DeletePlan
	ID        string `json:"id"`
	CreatedAt string `json:"createdAt"`
	Blocked   string `json:"blocked,omitempty"`
}

// The directory name and deletion.json are the original on-disk format.
// Never use a path from a request or the saved absolute path as a destination.
func readBackup(root, hub, id string) (Backup, error) {
	var b Backup
	if !backupID.MatchString(id) {
		return b, ErrInvalidBackup
	}
	stamp, err := time.Parse("20060102-150405", id[:15])
	if err != nil {
		return b, ErrInvalidBackup
	}
	dir := filepath.Join(root, id)
	for _, path := range []string{dir, filepath.Join(dir, "deletion.json")} {
		info, err := os.Lstat(path)
		if err != nil {
			if os.IsNotExist(err) {
				return b, ErrInvalidBackup
			}
			return b, err
		}
		if (path == dir && !info.IsDir()) || (path != dir && !info.Mode().IsRegular()) {
			return b, ErrInvalidBackup
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "deletion.json"))
	if err != nil {
		return b, err
	}
	if json.Unmarshal(data, &b.DeletePlan) != nil || b.LinkedTargets == nil {
		return b, ErrInvalidBackup
	}
	if !fs.ValidPath(b.SkillRel) || !filepath.IsLocal(b.SkillRel) || b.SkillRel == "." || b.AbsPath != filepath.Join(hub, b.SkillRel) {
		return b, ErrInvalidBackup
	}
	b.ID = id
	b.CreatedAt = stamp.Format("2006-01-02 15:04:05")
	b.BackupDir = dir
	return b, nil
}

// Validate both the payload root and the nested skill before walking or copying.
func (b Backup) payload() (string, error) {
	root := filepath.Join(b.BackupDir, "hub")
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return "", ErrInvalidBackup
	}
	dir, err := SkillDirectory(root, b.SkillRel)
	if err != nil {
		return "", ErrInvalidBackup
	}
	return dir, nil
}

func ListBackups(hub string) ([]Backup, error) {
	list := []Backup{}
	if hub == "" {
		return nil, ErrInvalidBackup
	}
	root, err := backupRoot()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return list, nil
	}
	if err != nil {
		return nil, err
	}
	hub = canonicalize(mustAbs(hub))
	// ReadDir sorts timestamp-prefixed IDs oldest first.
	for _, entry := range slices.Backward(entries) {
		if !entry.IsDir() {
			continue
		}
		b, err := readBackup(root, hub, entry.Name())
		if errors.Is(err, ErrInvalidBackup) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if _, err := b.payload(); err != nil {
			b.Blocked = "备份文件不完整"
		} else if _, err := os.Lstat(b.AbsPath); err == nil {
			b.Blocked = "原路径已占用"
		}
		list = append(list, b)
	}
	return list, nil
}

type BackupContents struct {
	Files []string `json:"files"`
	Bytes int64    `json:"bytes"`
}

func BackupFiles(hub, id string) (BackupContents, error) {
	var contents BackupContents
	b, err := getBackup(hub, id)
	if err != nil {
		return contents, err
	}
	dir, err := b.payload()
	if err != nil {
		return contents, err
	}
	err = fs.WalkDir(os.DirFS(dir), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		contents.Bytes += info.Size()
		contents.Files = append(contents.Files, path)
		return nil
	})
	return contents, err
}

func getBackup(hub, id string) (Backup, error) {
	if hub == "" {
		return Backup{}, ErrInvalidBackup
	}
	root, err := backupRoot()
	if err != nil {
		return Backup{}, err
	}
	return readBackup(root, canonicalize(mustAbs(hub)), id)
}

func DeleteBackup(hub, id string) error {
	b, err := getBackup(hub, id)
	if err != nil {
		return err
	}
	return os.RemoveAll(b.BackupDir)
}

func requireVacant(path string) error {
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	return fmt.Errorf("%w，路径已被占用：%s", ErrRestoreConflict, path)
}

// Restore only into the original Hub. Rebuild aliases as direct links; the
// old chain topology isn't recorded in deletion.json.
func RestoreBackup(hub string, targets []string, id string) error {
	b, err := getBackup(hub, id)
	if err != nil {
		return err
	}
	src, err := b.payload()
	if err != nil {
		return err
	}
	hub = canonicalize(mustAbs(hub))
	dst := filepath.Join(hub, b.SkillRel)
	name := filepath.Base(dst)
	for _, sk := range scanHubSkills(hub) {
		if sk.Name == name {
			return fmt.Errorf("%w，Hub 中已有同名 Skill：%s", ErrRestoreConflict, sk.Rel)
		}
	}
	var links []string
	for _, ref := range b.LinkedTargets {
		if !slices.Contains(targets, ref.Target) || !filepath.IsLocal(ref.Name) || filepath.Base(ref.Name) != ref.Name || ref.Name == "." || reservedTargetEntry(ref.Target, ref.Name) {
			return ErrInvalidBackup
		}
		path := filepath.Join(ref.Target, ref.Name)
		if err := requireVacant(path); err != nil {
			return err
		}
		links = append(links, path)
	}
	if info, err := os.Lstat(filepath.Join(hub, manifestFileName)); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("%w，%s 不是普通文件", ErrRestoreConflict, manifestFileName)
	}
	m, err := LoadManifest(hub)
	if err != nil {
		return err
	}
	if _, ok := m.Get(name); ok {
		return fmt.Errorf("%w，已有同名 Upstream 记录：%s", ErrRestoreConflict, name)
	}
	if b.HasManifestEntry {
		info, err := os.Lstat(filepath.Join(b.BackupDir, manifestFileName))
		if err != nil || !info.Mode().IsRegular() {
			return ErrInvalidBackup
		}
		saved, err := LoadManifest(b.BackupDir)
		if err != nil {
			return err
		}
		meta, ok := saved.Get(name)
		if !ok {
			return ErrInvalidBackup
		}
		m.Set(name, meta)
	}

	// Finish the copy before publishing. Keep the manifest replacement last so
	// failed link creation cannot leave an Upstream entry without a Skill.
	stage, err := os.MkdirTemp(hub, ".skillsend-restore-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	staged := filepath.Join(stage, "skill")
	if err := os.CopyFS(staged, os.DirFS(src)); err != nil {
		return err
	}
	if b.HasManifestEntry {
		if err := m.Save(stage); err != nil {
			return err
		}
	}
	return publishRestore(hub, stage, dst, links, b.HasManifestEntry)
}

func publishRestore(hub, stage, dst string, links []string, withManifest bool) (err error) {
	parent := filepath.Dir(dst)
	if parent != hub {
		if mkdirErr := os.Mkdir(parent, 0755); mkdirErr == nil {
			defer func() {
				if err != nil {
					os.Remove(parent)
				}
			}()
		} else if !os.IsExist(mkdirErr) {
			return mkdirErr
		} else if info, e := os.Lstat(parent); e != nil || !info.IsDir() || hasSkillFile(parent) {
			return fmt.Errorf("%w，合集路径已被占用：%s", ErrRestoreConflict, parent)
		}
	}
	if err := requireVacant(dst); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(stage, "skill"), dst); err != nil {
		return err
	}
	var created []string
	defer func() {
		if err != nil {
			for _, link := range created {
				if current, e := os.Readlink(link); e == nil && current == dst {
					err = errors.Join(err, os.Remove(link))
				}
			}
			err = errors.Join(err, os.RemoveAll(dst))
		}
	}()
	for _, link := range links {
		if err := os.Symlink(dst, link); err != nil {
			return err
		}
		created = append(created, link)
	}
	if withManifest {
		return os.Rename(filepath.Join(stage, manifestFileName), filepath.Join(hub, manifestFileName))
	}
	return nil
}
