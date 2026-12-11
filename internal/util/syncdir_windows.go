//go:build windows

package util

// syncDir flushes a directory entry after a rename.
//
// Windows has no portable way to do this: opening a directory needs
// FILE_FLAG_BACKUP_SEMANTICS (Go does that for os.Open), but FlushFileBuffers
// on a directory handle fails with ERROR_ACCESS_DENIED. The durability we would
// be buying is already provided by NTFS, whose metadata journal records
// create/rename/delete and replays them after a crash — a rename either
// happened or it did not, it cannot be left half-linked.
//
// Kept as an explicit no-op with this comment so nobody "fixes" it into a
// FlushFileBuffers call that would fail on every single write.
func syncDir(dir string) error { return nil }
