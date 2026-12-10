// Package hash computes the two content fingerprints defined in the design.
package hash

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ContentHash digests files sorted by relative path, excluding adapter-declared
// volatile files such as WorkBuddy's BUILD_INFO.json.
//
// It deliberately uses os.ReadDir recursion instead of filepath.WalkDir:
// on Windows a junction root reports an irregular FileMode, so WalkDir treats
// it as a file and fails with ERROR_INVALID_FUNCTION. ReadDir follows the
// junction correctly, which is exactly what the read-back check must prove.
func ContentHash(dir string, ignore []string) (string, error) {
	skip := map[string]bool{}
	for _, n := range ignore {
		skip[strings.ToLower(n)] = true
	}

	type pair struct{ path, digest string }
	var pairs []pair
	var walk func(root, rel string) error
	walk = func(root, rel string) error {
		entries, err := os.ReadDir(root)
		if err != nil {
			return err
		}
		for _, e := range entries {
			name := e.Name()
			if skip[strings.ToLower(name)] {
				continue
			}
			full := filepath.Join(root, name)
			relName := name
			if rel != "" {
				relName = rel + "/" + name
			}
			if e.IsDir() {
				if err := walk(full, relName); err != nil {
					return err
				}
				continue
			}
			if e.Type()&os.ModeSymlink != 0 {
				continue
			}
			f, err := os.Open(full)
			if err != nil {
				return err
			}
			h := sha256.New()
			_, cpErr := io.Copy(h, f)
			f.Close()
			if cpErr != nil {
				return cpErr
			}
			pairs = append(pairs, pair{path: relName, digest: hex.EncodeToString(h.Sum(nil))})
		}
		return nil
	}
	if err := walk(dir, ""); err != nil {
		return "", err
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].path < pairs[j].path })

	var b strings.Builder
	for _, p := range pairs {
		b.WriteString(p.path)
		b.WriteByte(0)
		b.WriteString(p.digest)
		b.WriteByte('\n')
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:]), nil
}
