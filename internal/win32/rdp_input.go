// SPDX-License-Identifier: GPL-2.0-or-later

package win32

import "strconv"

// TaskInput 是一次任务输入，字段含义同 taskbridge.Input；坐标为任务截图的像素。
type TaskInput struct {
	Kind           string
	X, Y, ToX, ToY int
	Button         string
	Count, DX, DY  int
	Key            string
	Modifiers      []string
	Text           string
}

// Windows 窗口消息。
const (
	tiWmKeyDown     = 0x0100
	tiWmKeyUp       = 0x0101
	tiWmSysKeyDown  = 0x0104
	tiWmSysKeyUp    = 0x0105
	tiWmMouseMove   = 0x0200
	tiWmLButtonDown = 0x0201
	tiWmLButtonUp   = 0x0202
	tiWmRButtonDown = 0x0204
	tiWmRButtonUp   = 0x0205
	tiWmMButtonDown = 0x0207
	tiWmMButtonUp   = 0x0208
	tiWmMouseWheel  = 0x020a
	tiWmMouseHWheel = 0x020e

	tiMkLButton = 0x0001
	tiMkRButton = 0x0002
	tiMkShift   = 0x0004
	tiMkControl = 0x0008
	tiMkMButton = 0x0010

	tiWheelDelta = 120
)

// rdpVKey 是一个虚拟键及其扫描码；扩展键需在 lParam 中置位。
type rdpVKey struct {
	vk, scan uint16
	ext      bool
}

// rdpTaskKeys 把私有协议的键名映射为美式键盘布局的虚拟键与扫描码。
var rdpTaskKeys = func() map[string]rdpVKey {
	keys := map[string]rdpVKey{
		"Return": {0x0d, 0x1c, false}, "Escape": {0x1b, 0x01, false}, "Tab": {0x09, 0x0f, false},
		"BackSpace": {0x08, 0x0e, false}, "space": {0x20, 0x39, false},
		"Insert": {0x2d, 0x52, true}, "Delete": {0x2e, 0x53, true}, "Home": {0x24, 0x47, true}, "End": {0x23, 0x4f, true},
		"Page_Up": {0x21, 0x49, true}, "Page_Down": {0x22, 0x51, true},
		"Left": {0x25, 0x4b, true}, "Up": {0x26, 0x48, true}, "Right": {0x27, 0x4d, true}, "Down": {0x28, 0x50, true},
		"Super_L": {0x5b, 0x5b, true},
	}
	fScan := []uint16{0x3b, 0x3c, 0x3d, 0x3e, 0x3f, 0x40, 0x41, 0x42, 0x43, 0x44, 0x57, 0x58}
	for i, scan := range fScan {
		keys["F"+strconv.Itoa(i+1)] = rdpVKey{0x70 + uint16(i), scan, false}
	}
	letters := "qwertyuiop" + "asdfghjkl" + "zxcvbnm"
	rows := []struct {
		start uint16
		n     int
	}{{0x10, 10}, {0x1e, 9}, {0x2c, 7}}
	i := 0
	for _, row := range rows {
		for j := range row.n {
			c := letters[i]
			keys[string(c)] = rdpVKey{uint16(c - 'a' + 'A'), row.start + uint16(j), false}
			i++
		}
	}
	for d := '1'; d <= '9'; d++ {
		keys[string(d)] = rdpVKey{uint16(d), 0x02 + uint16(d-'1'), false}
	}
	keys["0"] = rdpVKey{'0', 0x0b, false}
	return keys
}()

var rdpModifierKeys = map[string]rdpVKey{
	"ctrl": {0x11, 0x1d, false}, "shift": {0x10, 0x2a, false}, "alt": {0x12, 0x38, false}, "meta": {0x5b, 0x5b, true},
}

// rdpKeyEvent 是经控件 SendKeys 发送的一次按下或松开。
type rdpKeyEvent struct {
	scan    uint16
	ext, up bool
}

// rdpSendKeysMax 是控件 SendKeys 单次调用接受的最多按键事件数，超出时返回 E_INVALIDARG。
const rdpSendKeysMax = 20

// rdpKeyBatches 按 SendKeys 的上限把按键事件切成连续的批次，保持原有顺序。
func rdpKeyBatches(keys []rdpKeyEvent) [][]rdpKeyEvent {
	var out [][]rdpKeyEvent
	for len(keys) > 0 {
		n := min(len(keys), rdpSendKeysMax)
		out = append(out, keys[:n])
		keys = keys[n:]
	}
	return out
}

// rdpMsg 是一步输入：键盘事件经 SendKeys 发送，其余为投递到 RDP 输入窗口的鼠标消息。
type rdpMsg struct {
	msg            uint32
	wParam, lParam uintptr
	// screen 表示 lParam 需换成屏幕坐标（滚轮消息）。
	screen bool
	key    *rdpKeyEvent
}

func keyLParam(k rdpVKey, up, alt bool) uintptr {
	lp := uintptr(1) | uintptr(k.scan)<<16
	if k.ext {
		lp |= 1 << 24
	}
	if alt {
		lp |= 1 << 29
	}
	if up {
		lp |= 1<<30 | 1<<31
	}
	return lp
}

// keyMsg 生成按下或松开一个键的消息；按住 Alt 时 Windows 发送 WM_SYSKEY*。
func keyMsg(k rdpVKey, up, alt bool) rdpMsg {
	msg := uint32(tiWmKeyDown)
	if up {
		msg = tiWmKeyUp
	}
	if alt || k.vk == 0x12 {
		msg += tiWmSysKeyDown - tiWmKeyDown
	}
	return rdpMsg{msg: msg, wParam: uintptr(k.vk), lParam: keyLParam(k, up, alt && k.vk != 0x12), key: &rdpKeyEvent{scan: k.scan, ext: k.ext, up: up}}
}

func pointLParam(x, y int) uintptr { return uintptr(uint16(int16(x))) | uintptr(uint16(int16(y)))<<16 }

// planRDPInput 把一次任务输入转换为窗口消息序列。x、y 已换算到输入窗口的客户区坐标。
// keyScan 为文本字符给出虚拟键与 Shift 状态；任一字符无法映射时整段输入不可表示。
// 返回 nil 表示输入无法表示。
func planRDPInput(a TaskInput, x, y, tx, ty int, keyScan func(rune) (rdpVKey, bool, bool)) []rdpMsg {
	var mods []rdpVKey
	var mk uintptr
	alt := false
	for _, m := range a.Modifiers {
		k, ok := rdpModifierKeys[m]
		if !ok {
			return nil
		}
		mods = append(mods, k)
		switch m {
		case "ctrl":
			mk |= tiMkControl
		case "shift":
			mk |= tiMkShift
		case "alt":
			alt = true
		}
	}
	var out []rdpMsg
	// 修饰键按下：Alt 之后的键按 WM_SYSKEY* 发送。
	down := false
	for _, k := range mods {
		out = append(out, keyMsg(k, false, down && alt))
		if k.vk == 0x12 {
			down = true
		}
	}
	type button struct {
		down, up uint32
		mk       uintptr
	}
	buttons := map[string]button{"left": {tiWmLButtonDown, tiWmLButtonUp, tiMkLButton}, "right": {tiWmRButtonDown, tiWmRButtonUp, tiMkRButton}, "middle": {tiWmMButtonDown, tiWmMButtonUp, tiMkMButton}}
	switch a.Kind {
	case "click":
		b, ok := buttons[a.Button]
		if !ok {
			return nil
		}
		out = append(out, rdpMsg{msg: tiWmMouseMove, wParam: mk, lParam: pointLParam(x, y)})
		for range max(a.Count, 1) {
			out = append(out,
				rdpMsg{msg: b.down, wParam: mk | b.mk, lParam: pointLParam(x, y)},
				rdpMsg{msg: b.up, wParam: mk, lParam: pointLParam(x, y)})
		}
	case "move":
		out = append(out, rdpMsg{msg: tiWmMouseMove, wParam: mk, lParam: pointLParam(x, y)})
	case "drag":
		b, ok := buttons[a.Button]
		if !ok {
			return nil
		}
		out = append(out, rdpMsg{msg: tiWmMouseMove, wParam: mk, lParam: pointLParam(x, y)},
			rdpMsg{msg: b.down, wParam: mk | b.mk, lParam: pointLParam(x, y)})
		const steps = 8
		for i := 1; i <= steps; i++ {
			out = append(out, rdpMsg{msg: tiWmMouseMove, wParam: mk | b.mk, lParam: pointLParam(x+(tx-x)*i/steps, y+(ty-y)*i/steps)})
		}
		out = append(out, rdpMsg{msg: b.up, wParam: mk, lParam: pointLParam(tx, ty)})
	case "scroll":
		out = append(out, rdpMsg{msg: tiWmMouseMove, wParam: mk, lParam: pointLParam(x, y)})
		// 正 dy 向下滚动，对应负的滚轮增量；正 dx 向右，对应正的水平增量。
		for range tiAbs(a.DY) {
			delta := tiWheelDelta
			if a.DY > 0 {
				delta = -tiWheelDelta
			}
			out = append(out, rdpMsg{msg: tiWmMouseWheel, wParam: mk | uintptr(uint16(int16(delta)))<<16, lParam: pointLParam(x, y), screen: true})
		}
		for range tiAbs(a.DX) {
			delta := tiWheelDelta
			if a.DX < 0 {
				delta = -tiWheelDelta
			}
			out = append(out, rdpMsg{msg: tiWmMouseHWheel, wParam: mk | uintptr(uint16(int16(delta)))<<16, lParam: pointLParam(x, y), screen: true})
		}
	case "key":
		k, ok := rdpTaskKeys[a.Key]
		if !ok {
			return nil
		}
		out = append(out, keyMsg(k, false, alt), keyMsg(k, true, alt))
	case "text":
		if len(mods) > 0 {
			return nil
		}
		shift := rdpModifierKeys["shift"]
		for _, r := range a.Text {
			// 控件只能发送扫描码，无法输入布局之外的字符（如中文），整段拒绝而不是只输入一部分。
			k, shifted, ok := keyScan(r)
			if !ok {
				return nil
			}
			if shifted {
				out = append(out, keyMsg(shift, false, false))
			}
			out = append(out, keyMsg(k, false, false), keyMsg(k, true, false))
			if shifted {
				out = append(out, keyMsg(shift, true, false))
			}
		}
	default:
		return nil
	}
	// 修饰键按相反顺序松开。
	for i := len(mods) - 1; i >= 0; i-- {
		stillAlt := false
		for _, k := range mods[:i] {
			if k.vk == 0x12 {
				stillAlt = true
			}
		}
		out = append(out, keyMsg(mods[i], true, stillAlt))
	}
	return out
}

func tiAbs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
