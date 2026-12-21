package wop

import (
	"os"

	"skillm/internal/codes"
	"skillm/internal/util"
)

// A projection is the on-disk entry that makes a tool's skills folder point at
// the repository without copying it. There are two mechanisms, one per
// platform:
//
//	windows	directory junction (NTFS reparse point, created by mklink /J)
//	unix	directory symlink (POSIX)
//
// Everything above this file calls the neutral names below. IsLink, CreateLink
// and LinkKind are the only parts that need a platform implementation, so they
// live in link_windows.go / link_unix.go. ReadTarget and RemoveLink mean the
// same thing on both sides and stay here.

// IsJunction is the Windows-era name for IsLink. New code should call IsLink;
// the alias stays so the engine and its tests did not have to move in the same
// change that split this layer.
func IsJunction(path string) bool { return IsLink(path) }

// CreateJunction is the Windows-era name for CreateLink, kept for the same
// reason as IsJunction.
func CreateJunction(linkPath, target string) error { return CreateLink(linkPath, target) }

// ReadTarget returns the absolute target of a projection. os.Readlink reads
// both a junction and a symlink; the result is absolutised because a relative
// target would stop resolving the moment the repository moves.
func ReadTarget(path string) (string, error) {
	t, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	return util.Abs(t)
}

// RemoveLink deletes the projection itself, never what it points at: os.Remove
// on a link (junction or symlink) unlinks the entry only. RemoveAll is
// deliberately not used — on the unix side that is exactly the call that would
// walk into the repository and delete the real content.
func RemoveLink(path string) error {
	if !IsLink(path) {
		return codes.Errorf(codes.PrecheckFailed, "%s is not a link", path)
	}
	return os.Remove(path)
}
