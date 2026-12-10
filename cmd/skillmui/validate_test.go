package main

import "testing"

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
	}
	for _, argv := range allowed {
		if err := validateArgv(argv); err != nil {
			t.Errorf("expected %v allowed: %v", argv, err)
		}
	}
	blocked := [][]string{
		{"repo", "init", "--force"},
		{"repo", "move", "--to", "D:/y"},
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

func TestLoopbackCheck(t *testing.T) {
	if !isLoopbackHost("127.0.0.1") || !isLoopbackHost("localhost") || !isLoopbackHost("::1") {
		t.Fatal("loopback hosts must be accepted")
	}
	if isLoopbackHost("0.0.0.0") || isLoopbackHost("192.168.1.5") {
		t.Fatal("non-loopback hosts must be rejected")
	}
}
