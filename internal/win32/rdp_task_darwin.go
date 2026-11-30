//go:build darwin && cgo && freerdp

package win32

/*
#include <stdlib.h>
#include "rdp_freerdp_darwin.h"
*/
import "C"

import (
	"errors"
	"image"
	"unsafe"
)

func (r *RDP) TaskCaptureReady() bool { return r.Connected() }

func (r *RDP) TaskCapture() image.Image {
	if r.view == nil {
		return nil
	}
	var w, h C.int
	p := C.pin_rdp_task_frame(r.view, &w, &h)
	if p == nil {
		return nil
	}
	defer C.free(p)
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	raw := unsafe.Slice((*byte)(p), len(img.Pix))
	for i := 0; i < len(raw); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = raw[i+2], raw[i+1], raw[i], 255
	}
	return img
}

// TaskInput 在 macOS 的 FreeRDP 后端尚未实现，任务对 RDP 只读。
func (*RDP) TaskInput(TaskInput) error { return errors.New("RDP task input is not supported on macOS") }

func (*RDP) TaskInputDiag() string { return "" }

func (*RDP) TaskOutputSize() (int, int) { return 0, 0 }
