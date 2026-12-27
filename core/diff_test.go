package core

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestHubDiffAndCommitScopeMatchCommitAll(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)
	for _, path := range []string{"modified.txt", "deleted.txt", "cancelled.txt"} {
		writeFile(t, filepath.Join(dir, path), "old\n")
	}
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-m", "base")
	writeFile(t, filepath.Join(dir, "modified.txt"), "staged\n")
	writeFile(t, filepath.Join(dir, "cancelled.txt"), "staged\n")
	gitCmd(t, dir, "add", "-A")
	writeFile(t, filepath.Join(dir, "modified.txt"), "final\n")
	writeFile(t, filepath.Join(dir, "cancelled.txt"), "old\n")
	if err := os.Remove(filepath.Join(dir, "deleted.txt")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "new/新增 file.txt"), "new content\n")
	writeFile(t, filepath.Join(dir, ".gitignore"), "ignored.txt\n")
	writeFile(t, filepath.Join(dir, "ignored.txt"), "ignore me\n")
	before := gitCmd(t, dir, "diff", "--cached")
	changes, err := HubChanges(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 5 {
		t.Fatalf("changes = %#v", changes)
	}
	for _, change := range changes {
		diff, err := FileDiff(dir, change)
		if err != nil {
			t.Fatal(err)
		}
		switch change.Path {
		case "modified.txt":
			if !strings.Contains(diff, "-old") || !strings.Contains(diff, "+final") || strings.Contains(diff, "+staged") {
				t.Fatalf("wrong final diff: %s", diff)
			}
		case "deleted.txt":
			if !strings.Contains(diff, "deleted file mode") || !strings.Contains(diff, "-old") {
				t.Fatalf("wrong deleted diff: %s", diff)
			}
		case "new/新增 file.txt":
			if !strings.Contains(diff, "+new content") {
				t.Fatalf("wrong added diff: %s", diff)
			}
		case "cancelled.txt":
			if !strings.Contains(diff, "No net change") {
				t.Fatalf("wrong cancelled diff: %s", diff)
			}
		}
	}
	scope, err := CommitScope(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []FileChange{{Status: "A", Path: ".gitignore"}, {Status: "D", Path: "deleted.txt"}, {Status: "M", Path: "modified.txt"}, {Status: "A", Path: "new/新增 file.txt"}}
	if !slices.Equal(scope, want) {
		t.Fatalf("scope = %#v, want %#v", scope, want)
	}
	if after := gitCmd(t, dir, "diff", "--cached"); after != before {
		t.Fatal("preview changed the index")
	}
	if did, err := CommitAll(dir, "reviewed"); err != nil || !did {
		t.Fatalf("commit: %v %v", did, err)
	}
	committed := strings.Split(strings.TrimSuffix(gitCmd(t, dir, "diff", "--no-renames", "--name-status", "-z", "HEAD^", "HEAD"), "\x00"), "\x00")
	if len(committed) != len(scope)*2 {
		t.Fatalf("committed scope differs: %#v", committed)
	}
	for i, change := range scope {
		if committed[i*2] != change.Status || committed[i*2+1] != change.Path {
			t.Fatalf("committed scope differs: %#v", committed)
		}
	}
}

func TestHubDiffRenameAndBinary(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)
	commitFile(t, dir, "old name.txt", "rename content\n", "base")
	gitCmd(t, dir, "mv", "old name.txt", "new name.txt")
	writeFile(t, filepath.Join(dir, "binary.dat"), "\x00\x01\x02")
	changes, err := HubChanges(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range changes {
		diff, err := FileDiff(dir, change)
		if err != nil {
			t.Fatal(err)
		}
		switch change.Path {
		case "new name.txt":
			if change.OldPath != "old name.txt" || !strings.Contains(diff, "rename from old name.txt") || !strings.Contains(diff, "rename to new name.txt") {
				t.Fatalf("rename: %#v\n%s", change, diff)
			}
		case "binary.dat":
			if !strings.Contains(diff, "Binary files") {
				t.Fatalf("binary: %s", diff)
			}
		default:
			t.Fatalf("unexpected change: %#v", change)
		}
	}
	scope, err := CommitScope(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(scope, []FileChange{{Status: "A", Path: "binary.dat"}, {Status: "A", Path: "new name.txt"}, {Status: "D", Path: "old name.txt"}}) {
		t.Fatalf("rename scope: %#v", scope)
	}
}

func TestHubDiffBeforeFirstCommit(t *testing.T) {
	dir := t.TempDir()
	initRepo(t, dir)
	writeFile(t, filepath.Join(dir, "first.txt"), "first\n")
	gitCmd(t, dir, "add", "first.txt")
	writeFile(t, filepath.Join(dir, "second.txt"), "second\n")
	scope, err := CommitScope(dir)
	if err != nil || len(scope) != 2 {
		t.Fatalf("scope: %#v %v", scope, err)
	}
	for _, change := range scope {
		diff, err := FileDiff(dir, change)
		if err != nil || !strings.Contains(diff, "new file mode") {
			t.Fatalf("diff: %s %v", diff, err)
		}
	}
	writeFile(t, filepath.Join(dir, "empty.txt"), "")
	diff, err := FileDiff(dir, FileChange{Status: "??", Path: "empty.txt"})
	if err != nil || (!strings.Contains(diff, "new file mode") && !strings.Contains(diff, "New empty file")) {
		t.Fatalf("empty file diff: %s %v", diff, err)
	}
	if err := os.Remove(filepath.Join(dir, "first.txt")); err != nil {
		t.Fatal(err)
	}
	diff, err = FileDiff(dir, FileChange{Status: "AD", Path: "first.txt"})
	if err != nil || !strings.Contains(diff, "No file remains") {
		t.Fatalf("removed initial file diff: %s %v", diff, err)
	}
}
