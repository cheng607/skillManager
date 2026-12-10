package util

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Concurrent writes to the same file must leave one complete, parseable file.
// The old fixed ".tmp" name let writers truncate each other's temp file.
func TestConcurrentAtomicWritesStayWhole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	const writers = 24
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			payload := fmt.Sprintf(`{"n":%d,%s}`, n, string(make([]byte, 0)))
			// Pad so partial writes are visible as truncated JSON.
			payload = fmt.Sprintf(`{"n":%d,"pad":"%s"}`, n, repeat("x", 4096))
			if err := WriteTextAtomic(path, payload); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) < 100 || b[0] != '{' || b[len(b)-1] != '}' {
		t.Fatalf("file is not a complete JSON document (len=%d)", len(b))
	}
	// No leftover temp files may survive a successful run.
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".tmp" || contains(e.Name(), ".tmp") {
			t.Fatalf("leftover temp file: %s", e.Name())
		}
	}
}

func repeat(s string, n int) string {
	out := make([]byte, 0, len(s)*n)
	for i := 0; i < n; i++ {
		out = append(out, s...)
	}
	return string(out)
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
