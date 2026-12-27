package core

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLibraryIsolation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	hub, targets := env(t)
	edit := LibraryEdit{Revision: "missing", Action: "organize", Skill: "grilling", Item: Organization{Favorite: true, Group: " 科研 ", Tags: []string{" ML ", "ml", "写作", ""}}}
	if err := SaveLibrary(hub, edit, len(targets)); err != nil {
		t.Fatal(err)
	}
	lib, rev, err := LoadLibrary(hub)
	got := lib.Items[edit.Skill]
	if err != nil || !got.Favorite || got.Group != "科研" || !slices.Equal(got.Tags, []string{"ML", "写作"}) {
		t.Fatalf("library: %+v %v", lib, err)
	}
	if err := SaveLibrary(hub, edit, len(targets)); !errors.Is(err, ErrLibraryChanged) {
		t.Fatalf("stale edit: %v", err)
	}
	other, _, err := LoadLibrary(t.TempDir())
	if err != nil || len(other.Items) != 0 {
		t.Fatal("leaked preferences")
	}
	edit.Revision = rev
	edit.Skill = "../other"
	if err := SaveLibrary(hub, edit, len(targets)); err == nil {
		t.Error("accepted invalid path")
	}
	path, _ := libraryPath(hub)
	writeFile(t, path, "invalid json")
	if err := SaveLibrary(hub, edit, len(targets)); err == nil {
		t.Fatal("overwrote corrupt data")
	}
}

func TestProfilePreflight(t *testing.T) {
	hub, targets := env(t)
	scan := func() *State {
		st, err := Scan(hub, targets)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	for _, rule := range []LinkRule{
		{"grilling", "0", "off"}, // referenced by Claude
		{"grilling", "1", "off"}, // chained link
		{"grilling", "2", "on"},  // occupied
		{"removed", "0", "on"},
	} {
		p := Profile{Rules: []LinkRule{{"tdd", "0", "on"}, rule}}
		plan, err := PlanProfile(scan(), p)
		if err != nil || len(plan.Blocked) != 1 {
			t.Fatalf("%v: %+v %v", rule, plan, err)
		}
		if n, err := ApplyProfile(scan(), p, plan.Review); n != 0 || err == nil {
			t.Fatal("partially applied conflict")
		}
	}
	p := Profile{Rules: []LinkRule{{"tdd", "0", "on"}, {"ericadskill/draft", "0", "off"}}}
	plan, err := PlanProfile(scan(), p)
	if err != nil || len(plan.Changes) != 2 {
		t.Fatalf("changes: %+v %v", plan, err)
	}
	if err := Enable(scan().Hub, targets[0], "tdd"); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyProfile(scan(), p, plan.Review); !errors.Is(err, ErrPreviewExpired) {
		t.Errorf("stale preview: %v", err)
	}
	plan, _ = PlanProfile(scan(), p)
	if n, err := ApplyProfile(scan(), p, plan.Review); n != 1 || err != nil {
		t.Fatalf("apply: %d %v", n, err)
	}
	plan, _ = PlanProfile(scan(), p)
	if plan.Unchanged != 2 || len(plan.Changes) > 0 {
		t.Fatalf("non-idempotent %+v", plan)
	}
	for _, name := range []string{"grilling", "tdd"} {
		if _, err := os.Stat(filepath.Join(targets[1], name)); err != nil {
			t.Fatal(err)
		}
	}
}
