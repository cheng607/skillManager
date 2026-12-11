//go:build windows

package util

import (
	"strings"

	"golang.org/x/sys/windows"
)

// GetFinalPathNameByHandle flags. The bindings do not export them; both are
// zero, but naming them keeps the call readable.
const (
	volumeNameDos      = 0x0 // \\?\C:\… instead of \\?\Volume{…}
	fileNameNormalized = 0x0 // expand 8.3 short names
)

// canonicalStep asks the kernel for the final name of cur. Opening a handle and
// asking is one call that settles every alias at once: junctions and symlinks
// are followed by the open itself, 8.3 short names are expanded because the
// name is requested normalized, and a subst drive resolves to the volume it
// points into. Doing it component by component (see resolvePrefix) cannot
// expand short names, and filepath.EvalSymlinks gives up on them.
func canonicalStep(cur string) (string, bool) {
	ptr, err := windows.UTF16PtrFromString(cur)
	if err != nil {
		return "", false
	}
	h, err := windows.CreateFile(ptr, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", false
	}
	defer windows.CloseHandle(h)

	// A path can exceed MAX_PATH, so grow instead of guessing: the call reports
	// the size it needs when the buffer is too small.
	size := uint32(windows.MAX_PATH)
	for attempt := 0; attempt < 4; attempt++ {
		buf := make([]uint16, size)
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], size,
			fileNameNormalized|volumeNameDos)
		if err != nil || n == 0 {
			return "", false
		}
		if n < size {
			return trimDevicePrefix(windows.UTF16ToString(buf[:n])), true
		}
		size = n + 1
	}
	return "", false
}

// trimDevicePrefix turns the \\?\ form the API returns into the ordinary
// spelling a user expects to see: \\?\C:\a -> C:\a, \\?\UNC\srv\share -> \\srv\share.
func trimDevicePrefix(p string) string {
	switch {
	case hasPrefixFold(p, `\\?\UNC\`):
		return `\\` + p[len(`\\?\UNC\`):]
	case hasPrefixFold(p, `\\?\`):
		return p[len(`\\?\`):]
	case hasPrefixFold(p, `\??\`):
		return p[len(`\??\`):]
	}
	return p
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}
