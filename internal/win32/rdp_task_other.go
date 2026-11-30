//go:build !windows && (!darwin || !cgo || !freerdp)

package win32

import "image"

func (*RDP) TaskCaptureReady() bool   { return false }
func (*RDP) TaskCapture() image.Image { return nil }
