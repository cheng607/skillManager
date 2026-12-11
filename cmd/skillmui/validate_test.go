package main

import (
	"strings"
	"testing"

	"skillm/internal/cli"
)

// cliOnly are the commands the web shell must never drive. They are declared
// with noUI in internal/cli's registry; this list pins the decision so adding
// another one cannot happen silently.
var cliOnly = map[string]bool{
	"repo move":  true,
	"repo apply": true,
}

func TestValidateArgvWhitelist(t *testing.T) {
	allowed := [][]string{
		{"repo", "init", "--path", "D:/x"},
		{"skill", "list"},
		{"skill", "list", "--group", "文档", "--state", "on", "--q", "pdf"},
		{"tool", "adapter", "save", "--b64", "e30="},
		{"tool", "adapter", "show", "workbuddy"},
		{"tool", "adapter", "test", "workbuddy"},
		{"plan", "cancel", "--plan", "p1"},
		{"doctor"},
		// Answered before the engine exists, so it is not a registry row.
		{"version"},
	}
	for _, argv := range allowed {
		if err := validateArgv(argv); err != nil {
			t.Errorf("expected %v allowed: %v", argv, err)
		}
	}
	blocked := [][]string{
		{"repo", "init", "--force"},
		{"repo", "move", "--to", "D:/y"},
		{"repo", "apply", "--plan", "p1"},
		{"tool", "adapter", "delete"},
		{"skill", "wipe"},
		{"plan", "nuke"},
		{"evil"},
	}
	for _, argv := range blocked {
		if err := validateArgv(argv); err == nil {
			t.Errorf("expected %v blocked", argv)
		}
	}
}

// The shell used to carry its own copy of the command list, so a command added
// to the CLI stayed invisible to the UI until someone edited a second map. The
// whitelist now comes from the registry: every registered path is reachable
// unless it is explicitly noUI, and this test is what keeps those two facts
// tied together.
func TestEveryRegisteredCommandIsReachableUnlessCLIOnly(t *testing.T) {
	paths := cli.Paths()
	if len(paths) == 0 {
		t.Fatal("registry is empty")
	}
	for _, p := range paths {
		key := strings.Join(p, " ")
		err := cli.UIAllowed(p)
		if cliOnly[key] {
			if err == nil {
				t.Errorf("%s is CLI-only but the web shell accepts it", key)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s is registered but the web shell refuses it: %v", key, err)
		}
	}
	// And the pinned list must not name a command that no longer exists,
	// otherwise it silently stops protecting anything.
	live := map[string]bool{}
	for _, p := range paths {
		live[strings.Join(p, " ")] = true
	}
	for key := range cliOnly {
		if !live[key] {
			t.Errorf("cliOnly names %q, which is not a registered command", key)
		}
	}
}

func TestLoopbackCheck(t *testing.T) {
	if !isLoopbackHost("127.0.0.1") || !isLoopbackHost("localhost") || !isLoopbackHost("::1") {
		t.Fatal("loopback hosts must be accepted")
	}
	if isLoopbackHost("0.0.0.0") || isLoopbackHost("192.168.1.5") {
		t.Fatal("non-loopback hosts must be rejected")
	}
}
