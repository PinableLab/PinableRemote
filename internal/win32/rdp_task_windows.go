package win32

import (
	"image"
	"syscall"
	"unsafe"
)

var (
	taskGDI          = syscall.NewLazyDLL("gdi32.dll")
	taskCreateDC     = taskGDI.NewProc("CreateCompatibleDC")
	taskDeleteDC     = taskGDI.NewProc("DeleteDC")
	taskCreateDIB    = taskGDI.NewProc("CreateDIBSection")
	taskSelect       = taskGDI.NewProc("SelectObject")
	taskDelete       = taskGDI.NewProc("DeleteObject")
	taskPrintWindow  = user32.NewProc("PrintWindow")
	taskClassName    = user32.NewProc("GetClassNameW")
	taskEnumChildren = user32.NewProc("EnumChildWindows")
	taskFindOutput   = syscall.NewCallback(func(hwnd, out uintptr) uintptr {
		var class [64]uint16
		n, _, _ := taskClassName.Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
		if n > 0 && syscall.UTF16ToString(class[:n]) == "OPWindowClass" {
			*(*uintptr)(rdpPtr(out)) = hwnd
			return 0
		}
		return 1
	})
)

// TaskCaptureReady 不把 ActiveX 的连接中状态 (2) 当作已连接。
func (r *RDP) TaskCaptureReady() bool {
	if r.disp == 0 || r.ctrl == 0 {
		return false
	}
	state, err := rdpGet(r.disp, "Connected")
	return err == nil && state == 1
}

// TaskCapture 仅让选中控件自身的 RDP 输出子窗口渲染到私有位图。
// 不捕获父窗口、整个应用或本机桌面；若系统控件无法绘制则拒绝。
func (r *RDP) TaskCapture() image.Image {
	if !r.TaskCaptureReady() {
		return nil
	}
	var output uintptr
	taskEnumChildren.Call(r.ctrl, taskFindOutput, uintptr(unsafe.Pointer(&output)))
	if output == 0 {
		return nil
	}
	w, h := ClientRect(output)
	if w <= 0 || h <= 0 || w > 4096 || h > 4096 {
		return nil
	}
	dc, _, _ := taskCreateDC.Call(0)
	if dc == 0 {
		return nil
	}
	defer taskDeleteDC.Call(dc)
	header := struct {
		Size          uint32
		Width, Height int32
		Planes, Bits  uint16
		Rest          [6]uint32
	}{Size: 40, Width: w, Height: -h, Planes: 1, Bits: 32}
	var pixels uintptr
	bmp, _, _ := taskCreateDIB.Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if bmp == 0 {
		return nil
	}
	defer taskDelete.Call(bmp)
	if pixels == 0 {
		return nil
	}
	old, _, _ := taskSelect.Call(dc, bmp)
	if old == 0 || old == ^uintptr(0) {
		return nil
	}
	defer taskSelect.Call(dc, old)
	raw := unsafe.Slice((*byte)(rdpPtr(pixels)), int(w)*int(h)*4)
	// 初始填充可识别 PrintWindow 返回成功但没有绘制的控件。
	for i := 0; i < len(raw); i += 4 {
		raw[i], raw[i+1], raw[i+2] = 0x21, 0xa3, 0xd7
	}
	ok, _, _ := taskPrintWindow.Call(output, dc, 3) // PW_CLIENTONLY | PW_RENDERFULLCONTENT
	if ok == 0 || !r.TaskCaptureReady() {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	painted := false
	for i := 0; i < len(raw); i += 4 {
		b, g, r := raw[i], raw[i+1], raw[i+2]
		if b != 0x21 || g != 0xa3 || r != 0xd7 {
			painted = true
		}
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = r, g, b, 255
	}
	if !painted {
		return nil
	}
	return img
}
