//go:build !windows

package main

import (
	"fmt"
	"os"
)

// fatal: 非 Windows 平台上没有 MessageBox，退回 stderr。
func fatal(title string, err error) {
	fmt.Fprintln(os.Stderr, title, err)
	os.Exit(1)
}
