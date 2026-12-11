// Package util holds path, time, JSON and lock-safe helpers used everywhere.
package util

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// atomicWriteLocks serializes writes to the same target inside this process.
// Cross-process safety comes from unique temp names plus an atomic rename;
// this map prevents two goroutines in one process from truncating a shared
// temp file or clobbering each other's completed write.
var atomicWriteLocks sync.Map // map[string]*sync.Mutex

func atomicWriteLock(path string) *sync.Mutex {
	m, _ := atomicWriteLocks.LoadOrStore(path, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// uniqueTemp returns a caller-private temp path. The pid + random suffix makes
// concurrent writers (same process or different processes) use distinct files,
// so one writer's fsync/rename can never be observed half-written by another.
func uniqueTemp(path string) string {
	return fmt.Sprintf("%s.%d.%s.tmp", path, os.Getpid(), ShortID())
}

// atomicWrite commits b to path via a private temp file, fsync and rename.
//
// The file fsync makes the *content* durable; syncDir makes the *rename* itself
// durable, which is the part a crash can lose. Without it a power cut right
// after the rename can leave the directory entry pointing at nothing, i.e. the
// old file gone and the new one never linked — the one outcome this helper
// exists to prevent.
func atomicWrite(path string, b []byte) error {
	mu := atomicWriteLock(path)
	mu.Lock()
	defer mu.Unlock()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := uniqueTemp(path)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err != nil {
		f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err = f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return syncDir(dir)
}

// LocalDir is %LOCALAPPDATA%/skillm, the machine-level state root.
func LocalDir() (string, error) {
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		return filepath.Join(v, "skillm"), nil
	}
	if v := os.Getenv("USERPROFILE"); v != "" {
		return filepath.Join(v, "AppData", "Local", "skillm"), nil
	}
	return "", fmt.Errorf("cannot locate LOCALAPPDATA")
}

// Abs returns a cleaned absolute path using forward slashes.
func Abs(p string) (string, error) {
	if strings.Contains(p, "%") {
		p = os.ExpandEnv(p)
	}
	a, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(filepath.Clean(a)), nil
}

// Norm is the comparison form: lowercased forward slashes, no trailing slash.
func Norm(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.ToLower(strings.TrimSuffix(p, "/"))
	return p
}

// SamePath applies Windows case-insensitive comparison rules.
func SamePath(a, b string) bool { return Norm(a) == Norm(b) }

// Now returns an RFC3339 timestamp with the local offset.
func Now() string { return time.Now().Format(time.RFC3339) }

// Stamp returns a compact timestamp used in ids and checkpoint folders.
func Stamp(t time.Time) string { return t.Format("20060102T150405") }

// ShortID returns 8 lowercase hex characters from crypto/rand.
func ShortID() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failure is fatal in practice; keep a deterministic fallback.
		return fmt.Sprintf("%08x", time.Now().UnixNano()&0xffffffff)
	}
	return hex.EncodeToString(b)
}

// CheckpointID combines a timestamp and a random suffix.
func CheckpointID() string {
	t := time.Now()
	return Stamp(t) + "-" + ShortID()
}

// HashJSON returns the sha256 of the exact bytes written for a value.
func HashJSON(v any) (string, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:]), nil
}

// ReadJSON loads a JSON file into v. Missing files are reported to the caller.
func ReadJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// WriteJSONAtomic writes temp -> fsync -> rename, never a partial file.
func WriteJSONAtomic(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, append(b, '\n'))
}

// WriteTextAtomic is WriteJSONAtomic for arbitrary text content.
func WriteTextAtomic(path, content string) error {
	return atomicWrite(path, []byte(content))
}

// Errorf builds a model-free error string carrying a stable code prefix.
func Errorf(code, format string, args ...any) error {
	return fmt.Errorf("%s: %s", code, fmt.Sprintf(format, args...))
}
