//go:build !windows

package main

// 非 Windows 平台没有窗口类图标的问题（macOS 用 Info.plist，Linux 用 .desktop），
// 这里留空实现，保证 main.go 不用加平台分支。
func installWindowIcon() {}
