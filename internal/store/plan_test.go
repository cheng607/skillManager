package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skillm/internal/model"
)

func planTestStore(t *testing.T) *Store {
	t.Helper()
	t.Setenv("LOCALAPPDATA", t.TempDir())
	s, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(s.PlansDir, 0o755); err != nil {
		t.Fatal(err)
	}
	return s
}

// `apply` without --plan used to build plans/.json, hit an OS error and report
// it as E_PLAN_STALE (exit 3) with the raw Windows message attached.
func TestLoadPlanRequiresID(t *testing.T) {
	s := planTestStore(t)
	for _, id := range []string{"", "   "} {
		_, err := s.LoadPlan(id)
		if err == nil || !strings.HasPrefix(err.Error(), "E_USAGE") {
			t.Fatalf("LoadPlan(%q) = %v, want E_USAGE", id, err)
		}
	}
}

// A plan id is a filename: separators and ".." must not reach the filesystem.
func TestLoadPlanRejectsPathTraversal(t *testing.T) {
	s := planTestStore(t)
	for _, id := range []string{"../meta", `..\meta`, "a/b", ".", "..", "x y"} {
		_, err := s.LoadPlan(id)
		if err == nil || !strings.HasPrefix(err.Error(), "E_USAGE") {
			t.Fatalf("LoadPlan(%q) = %v, want E_USAGE", id, err)
		}
	}
}

// A missing plan is a stale plan, but the message must explain what to do
// instead of leaking "open ...\.json: The system cannot find the file".
func TestLoadPlanMissingIsFriendly(t *testing.T) {
	s := planTestStore(t)
	_, err := s.LoadPlan("20261210T000000-deadbeef")
	if err == nil || !strings.HasPrefix(err.Error(), "E_PLAN_STALE") {
		t.Fatalf("want E_PLAN_STALE, got %v", err)
	}
	msg := err.Error()
	if strings.Contains(msg, "open ") || strings.Contains(msg, "cannot find the file") {
		t.Fatalf("raw OS error leaked: %q", msg)
	}
	if !strings.Contains(msg, "plan list") {
		t.Fatalf("message has no next step: %q", msg)
	}
}

func TestLoadPlanRoundTrip(t *testing.T) {
	s := planTestStore(t)
	p := &model.Plan{ID: "20261210T120000-abcd1234", Kind: "bind", Summary: "demo"}
	if err := s.SavePlan(p); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadPlan(" " + p.ID + " ")
	if err != nil {
		t.Fatalf("LoadPlan with padding: %v", err)
	}
	if got.ID != p.ID || got.Kind != "bind" {
		t.Fatalf("loaded %+v", got)
	}
	if _, err := os.Stat(filepath.Join(s.PlansDir, p.ID+".json")); err != nil {
		t.Fatal(err)
	}
}
