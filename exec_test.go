package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The desktop shell must hand the core's JSON error envelope to the UI even
// when the core exits non-zero. Otherwise the user only sees "exit status 3".
func TestExecPassesThroughCoreJSONError(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("fake core uses a .cmd stub")
	}
	core := filepath.Join(t.TempDir(), "skillm.cmd")
	body := "@echo off\n" +
		`echo {"ok":false,"error":{"code":"E_PLAN_STALE","msg":"plan consumed"}}` + "\n" +
		"exit /b 3\n"
	if err := os.WriteFile(core, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	a := &App{core: core}
	res, err := a.Exec([]string{"bind", "apply", "--plan", "stale"})
	if err != nil {
		t.Fatalf("Exec returned a Go error instead of the result envelope: %v", err)
	}
	if ok, _ := res["ok"].(bool); ok {
		t.Fatalf("want ok:false, got %#v", res)
	}
	e, _ := res["error"].(map[string]any)
	if e == nil || e["code"] != "E_PLAN_STALE" {
		t.Fatalf("want E_PLAN_STALE envelope, got %#v", res)
	}
}
