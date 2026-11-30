// SPDX-License-Identifier: GPL-2.0-or-later

package win32

import (
	"os"
	"sync"
	"syscall"
	"unsafe"
)

var (
	procEnumWindows     = user32.NewProc("EnumWindows")
	procGetWindowTextW  = user32.NewProc("GetWindowTextW")
	procIsWindowVisible = user32.NewProc("IsWindowVisible")
)

const wmClose = 0x0010

// 回调只创建一次：syscall.NewCallback 创建的回调不会释放，数量有上限。
var (
	closeDialogMu    sync.Mutex
	closeDialogTitle string
	closeDialogFound bool
	closeDialogEnum  = syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var owner uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&owner)))
		if owner != uint32(os.Getpid()) {
			return 1
		}
		if visible, _, _ := procIsWindowVisible.Call(hwnd); visible == 0 {
			return 1
		}
		buf := make([]uint16, 256)
		n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if syscall.UTF16ToString(buf[:n]) == closeDialogTitle {
			procPostMessageW.Call(hwnd, wmClose, 0, 0)
			closeDialogFound = true
		}
		return 1
	})
)

// CloseOwnDialog 关闭本进程中标题为 title 的可见顶层窗口，用于收起已自动处理的确认框。
// 只匹配本进程窗口，不影响其他应用。返回是否找到并发送了关闭消息。
func CloseOwnDialog(title string) bool {
	closeDialogMu.Lock()
	defer closeDialogMu.Unlock()
	closeDialogTitle, closeDialogFound = title, false
	procEnumWindows.Call(closeDialogEnum, 0)
	return closeDialogFound
}
