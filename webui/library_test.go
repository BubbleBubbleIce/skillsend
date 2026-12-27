package webui

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/BubbleBubbleIce/skillsend/core"
)

func TestLibraryWorkflow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	f := newWebFixture(t)
	edit := core.LibraryEdit{Action: "save", Revision: "missing", Profile: core.Profile{Name: "Research", Rules: []core.LinkRule{{Skill: "nested/second", Target: "1", Mode: "on"}}}}
	code, data := f.post(t, "/api/library", edit)
	if code != 200 {
		t.Fatal(string(data))
	}
	lib := decodeJSON[libraryResponse](t, data)
	req := map[string]string{"revision": lib.Revision, "name": edit.Profile.Name}
	code, data = f.post(t, "/api/profiles/preview", req)
	plan := decodeJSON[core.ProfilePlan](t, data)
	if code != 200 || len(plan.Changes) != 1 {
		t.Fatal(string(data))
	}
	link := filepath.Join(f.targets[1], "second")
	if code, _ := f.post(t, "/api/profiles/apply", req); code != http.StatusConflict {
		t.Fatal("missing review")
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatal("preview wrote links")
	}
	req["review"] = plan.Review
	if code, data := f.post(t, "/api/profiles/apply", req); code != 200 {
		t.Fatal(string(data))
	}
	if code, _ := f.post(t, "/api/profiles/apply", req); code != http.StatusConflict {
		t.Fatal("replayed old changes")
	}
	edit.Original = edit.Profile.Name
	edit.Revision = lib.Revision
	edit.Action = "delete"
	if code, data := f.post(t, "/api/library", edit); code != 200 {
		t.Fatal(string(data))
	}
	if mustEval(t, link) != mustEval(t, filepath.Join(f.hub, "nested/second")) {
		t.Fatal("deleting profile changed links")
	}
	if code, _ := f.post(t, "/api/profiles/preview", req); code != http.StatusConflict {
		t.Fatal("accepted deleted profile")
	}
}
