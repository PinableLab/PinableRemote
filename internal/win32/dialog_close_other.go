//go:build !windows

// SPDX-License-Identifier: GPL-2.0-or-later

package win32

// CloseOwnDialog 在此系统上不可用，确认框保持打开，由用户关闭。
func CloseOwnDialog(string) bool { return false }
