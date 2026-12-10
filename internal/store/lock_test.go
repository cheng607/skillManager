package store

import (
	"strings"
	"testing"
)

func TestGlobalLockIsExclusiveAndReusable(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	s, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.AcquireLock("test.first")
	if err != nil {
		t.Fatalf("first acquire: %v", err)
	}
	if !s.LockHeld() {
		t.Fatal("lock should be held")
	}
	second, err := s.AcquireLock("test.second")
	if err == nil {
		second.Release()
		t.Fatal("second acquire must fail while the first writer is active")
	}
	if !strings.Contains(err.Error(), "E_LOCKED") {
		t.Fatalf("want E_LOCKED, got %v", err)
	}
	if err := first.Release(); err != nil {
		t.Fatalf("release: %v", err)
	}
	if s.LockHeld() {
		t.Fatal("lock should be free after release")
	}
	third, err := s.AcquireLock("test.third")
	if err != nil {
		t.Fatalf("reacquire after release: %v", err)
	}
	_ = third.Release()
}

func TestClearLockMetadataKeepsLiveLock(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	s, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	l, err := s.AcquireLock("test.clear")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	if err := s.ClearLockMetadata(); err == nil {
		t.Fatal("clearing metadata of a held lock should be refused")
	}
	if s.lockMetadata() == nil {
		t.Fatal("live lock metadata must survive a clear attempt")
	}
}
