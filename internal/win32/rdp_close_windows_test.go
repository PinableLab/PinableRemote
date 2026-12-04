//go:build windows

package win32

import (
	"runtime"
	"slices"
	"syscall"
	"testing"
	"unsafe"
)

func TestRDPCloseReleasesOwnedInterfacesOnce(t *testing.T) {
	var calls []string
	release := func(name string) uintptr {
		return syscall.NewCallback(func(_ uintptr) uintptr {
			calls = append(calls, name)
			return 0
		})
	}
	// IDispatch 查找 Disconnect 失败也不能影响后续释放。
	var dispatchVT [16]uintptr
	dispatchVT[2] = release("dispatch")
	dispatchVT[5] = syscall.NewCallback(func(_, _, _, _, _, _ uintptr) uintptr { return 0x80004001 })
	var oleVT [32]uintptr
	oleVT[2] = release("ole")
	oleVT[3] = syscall.NewCallback(func(_, _ uintptr) uintptr {
		calls = append(calls, "detach")
		return 0
	})
	oleVT[6] = syscall.NewCallback(func(_, _ uintptr) uintptr {
		calls = append(calls, "close")
		return 0
	})
	inPlaceVT := [3]uintptr{2: release("in-place")}
	dispatch, ole, inPlace := &dispatchVT, &oleVT, &inPlaceVT
	// 原生回调期间可能发生 Go 栈增长，COM 测试对象不得随栈移动。
	var pin runtime.Pinner
	pin.Pin(&dispatch)
	pin.Pin(&ole)
	pin.Pin(&inPlace)
	pin.Pin(&dispatchVT)
	pin.Pin(&oleVT)
	pin.Pin(&inPlaceVT)
	defer pin.Unpin()
	r := RDP{
		disp:    uintptr(unsafe.Pointer(&dispatch)),
		ole:     uintptr(unsafe.Pointer(&ole)),
		inPlace: uintptr(unsafe.Pointer(&inPlace)),
	}
	r.Close()
	r.Close()
	runtime.KeepAlive(&dispatch)
	runtime.KeepAlive(&ole)
	runtime.KeepAlive(&inPlace)
	if want := []string{"close", "detach", "in-place", "dispatch", "ole"}; !slices.Equal(calls, want) {
		t.Fatalf("COM calls = %v, want %v", calls, want)
	}
}
