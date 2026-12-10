package main

import "testing"

// Exec must hand business failures back as the JSON envelope (ok:false), not as
// a Go error: the UI renders the code/hint from the envelope. The engine is
// linked into this binary now, so this exercises the real in-process path.
func TestExecReturnsBusinessEnvelope(t *testing.T) {
	a := &App{}
	res, err := a.Exec([]string{"--no-such-flag"})
	if err != nil {
		t.Fatalf("Exec returned a Go error instead of the result envelope: %v", err)
	}
	if ok, _ := res["ok"].(bool); ok {
		t.Fatalf("want ok:false, got %#v", res)
	}
	e, _ := res["error"].(map[string]any)
	if e == nil || e["code"] != "E_USAGE" {
		t.Fatalf("want E_USAGE envelope, got %#v", res)
	}
}

// An empty argv is a programming mistake in the frontend, not a user error:
// that one is a Go error so it shows up as a bug in the bridge.
func TestExecRejectsEmptyArgv(t *testing.T) {
	if _, err := (&App{}).Exec(nil); err == nil {
		t.Fatal("want an error for empty argv")
	}
}
