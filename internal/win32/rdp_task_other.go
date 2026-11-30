//go:build !windows && (!darwin || !cgo || !freerdp)

package win32

import (
	"errors"
	"image"
)

func (*RDP) TaskCaptureReady() bool   { return false }
func (*RDP) TaskCapture() image.Image { return nil }

func (*RDP) TaskInput(TaskInput) error { return errUnsupportedTaskInput }

func (*RDP) TaskInputDiag() string { return "" }

var errUnsupportedTaskInput = errors.New("RDP task input is not supported on this system")

func (*RDP) TaskOutputSize() (int, int) { return 0, 0 }
