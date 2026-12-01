// SPDX-License-Identifier: GPL-2.0-or-later

package win32

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

var (
	taskVkKeyScan      = user32.NewProc("VkKeyScanW")
	taskClientToScreen = user32.NewProc("ClientToScreen")
	taskForeground     = user32.NewProc("GetForegroundWindow")
	taskGetAncestor    = user32.NewProc("GetAncestor")
	// taskFindInput 查找 RDP 控件中接收键鼠的 IHWindowClass 子窗口。
	taskFindInput = syscall.NewCallback(func(hwnd, out uintptr) uintptr {
		var class [64]uint16
		n, _, _ := taskClassName.Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
		if n > 0 && syscall.UTF16ToString(class[:n]) == "IHWindowClass" {
			*(*uintptr)(rdpPtr(out)) = hwnd
			return 0
		}
		return 1
	})
)

func (r *RDP) taskChild(find uintptr) uintptr {
	var hwnd uintptr
	taskEnumChildren.Call(r.ctrl, find, uintptr(unsafe.Pointer(&hwnd)))
	return hwnd
}

// rdpKeyScan 按本机键盘布局查找字符对应的键；需要 Ctrl 或 Alt 的字符交给 WM_CHAR。
func rdpKeyScan(c rune) (rdpVKey, bool, bool) {
	if c > 0xffff {
		return rdpVKey{}, false, false
	}
	res, _, _ := taskVkKeyScan.Call(uintptr(c))
	if uint16(res) == 0xffff {
		return rdpVKey{}, false, false
	}
	vk, state := uint16(res&0xff), uint16(res>>8&0xff)
	if state&^1 != 0 {
		return rdpVKey{}, false, false
	}
	scan, _, _ := procMapVirtualKeyW.Call(uintptr(vk), 0) // MAPVK_VK_TO_VSC
	return rdpVKey{vk: vk, scan: uint16(scan)}, state&1 != 0, true
}

// IMsRdpClientNonScriptable：SendKeys 位于虚表第 14 项（IUnknown 3 项、IMsTscNonScriptable 10 项、NotifyRedirectDeviceChange 之后）。
var iidRDPNonScriptable = rdpGUID{0x2F079C4C, 0x87B2, 0x4AFD, [8]byte{0x97, 0xAB, 0x20, 0xCD, 0xB4, 0x30, 0x38, 0xAE}}

const rdpSendKeysSlot = 14

// sendKeys 通过控件的 SendKeys 发送扫描码，这是控件支持的程序化键盘输入方式；
// 投递 WM_KEY* 不会被 RDP 控件转发到远端。扩展键在扫描码上加 0x100。
func (r *RDP) sendKeys(keys []rdpKeyEvent) error {
	if len(keys) == 0 {
		return nil
	}
	if r.disp == 0 {
		return errors.New("no control")
	}
	vt := (*[16]uintptr)(rdpPtr(*(*uintptr)(rdpPtr(r.disp))))
	var ns uintptr
	hr, _, _ := syscall.SyscallN(vt[0], r.disp, uintptr(unsafe.Pointer(&iidRDPNonScriptable)), uintptr(unsafe.Pointer(&ns)))
	if int32(hr) < 0 || ns == 0 {
		return fmt.Errorf("IMsRdpClientNonScriptable: %#x", uint32(hr))
	}
	nvt := (*[32]uintptr)(rdpPtr(*(*uintptr)(rdpPtr(ns))))
	defer syscall.SyscallN(nvt[2], ns) // Release
	r.Focus()
	for _, batch := range rdpKeyBatches(keys) {
		ups := make([]int16, len(batch)) // VARIANT_BOOL
		data := make([]int32, len(batch))
		for i, k := range batch {
			if k.up {
				ups[i] = -1
			}
			data[i] = int32(k.scan)
			if k.ext {
				data[i] |= 0x100
			}
		}
		hr, _, _ = syscall.SyscallN(nvt[rdpSendKeysSlot], ns, uintptr(len(batch)), uintptr(unsafe.Pointer(&ups[0])), uintptr(unsafe.Pointer(&data[0])))
		if int32(hr) < 0 {
			return fmt.Errorf("SendKeys: %#x", uint32(hr))
		}
	}
	return nil
}

// TaskInput 只把输入交给本控件，不使用全局 SendInput，也不移动本机鼠标。
// 坐标按任务截图（输出窗口客户区）换算到输入窗口客户区。调用方须在 UI 线程调用。
func (r *RDP) TaskInput(a TaskInput) error {
	if !r.TaskCaptureReady() {
		return errors.New("not connected")
	}
	output, input := r.taskChild(taskFindOutput), r.taskChild(taskFindInput)
	if output == 0 || input == 0 {
		return fmt.Errorf("windows output=%v input=%v", output != 0, input != 0)
	}
	ow, oh := ClientRect(output)
	iw, ih := ClientRect(input)
	if ow <= 0 || oh <= 0 || iw <= 0 || ih <= 0 {
		return fmt.Errorf("sizes output=%dx%d input=%dx%d", ow, oh, iw, ih)
	}
	scale := func(x, y int) (int, int) { return x * int(iw) / int(ow), y * int(ih) / int(oh) }
	x, y := scale(a.X, a.Y)
	tx, ty := scale(a.ToX, a.ToY)
	msgs := planRDPInput(a, x, y, tx, ty, rdpKeyScan)
	if msgs == nil {
		return errors.New("unsupported input")
	}
	var keys []rdpKeyEvent
	flush := func() error {
		err := r.sendKeys(keys)
		keys = keys[:0]
		return err
	}
	for _, m := range msgs {
		if m.key != nil {
			keys = append(keys, *m.key)
			continue
		}
		if err := flush(); err != nil {
			return err
		}
		lp := m.lParam
		if m.screen {
			pt := struct{ X, Y int32 }{int32(int16(lp)), int32(int16(lp >> 16))}
			taskClientToScreen.Call(input, uintptr(unsafe.Pointer(&pt)))
			lp = pointLParam(int(pt.X), int(pt.Y))
		}
		// 控件只处理有焦点时同步送达的鼠标消息；SendMessage 返回值是窗口过程的结果，不表示失败。
		if focus, _, _ := rdpGetFocus.Call(); focus != input {
			rdpSetFocus.Call(input)
		}
		rdpSendMessage.Call(input, uintptr(m.msg), m.wParam, lp)
	}
	return flush()
}

// TaskInputDiag 描述输入相关窗口的状态，仅用于诊断日志。
func (r *RDP) TaskInputDiag() string {
	output, input := r.taskChild(taskFindOutput), r.taskChild(taskFindInput)
	ow, oh := ClientRect(output)
	iw, ih := ClientRect(input)
	fg, _, _ := taskForeground.Call()
	focus, _, _ := rdpGetFocus.Call()
	return fmt.Sprintf("output=%dx%d input=%dx%d inputFocused=%v ctrlFocused=%v foregroundIsTop=%v",
		ow, oh, iw, ih, focus == input && input != 0, focus == r.ctrl, fg == r.topLevel())
}

func (r *RDP) topLevel() uintptr {
	h, _, _ := taskGetAncestor.Call(r.host, 2) // GA_ROOT
	return h
}

// TaskOutputSize 返回任务截图对应的输出窗口尺寸，用于确认截图后画面未变化。
func (r *RDP) TaskOutputSize() (int, int) {
	if r.ctrl == 0 {
		return 0, 0
	}
	output := r.taskChild(taskFindOutput)
	if output == 0 {
		return 0, 0
	}
	w, h := ClientRect(output)
	return int(w), int(h)
}
