// SPDX-License-Identifier: GPL-2.0-or-later

package win32

import "testing"

func usKeys(c rune) (rdpVKey, bool, bool) {
	if c >= 'a' && c <= 'z' {
		return rdpTaskKeys[string(c)], false, true
	}
	if c >= 'A' && c <= 'Z' {
		return rdpTaskKeys[string(c-'A'+'a')], true, true
	}
	return rdpVKey{}, false, false
}

func msgs(t *testing.T, a TaskInput, x, y, tx, ty int) []rdpMsg {
	t.Helper()
	out := planRDPInput(a, x, y, tx, ty, usKeys)
	if out == nil {
		t.Fatalf("no plan for %+v", a)
	}
	return out
}

func TestPlanRDPClickAndDoubleClick(t *testing.T) {
	got := msgs(t, TaskInput{Kind: "click", Button: "right", Count: 2}, 10, 20, 0, 0)
	want := []uint32{tiWmMouseMove, tiWmRButtonDown, tiWmRButtonUp, tiWmRButtonDown, tiWmRButtonUp}
	if len(got) != len(want) {
		t.Fatalf("got %d messages", len(got))
	}
	for i, m := range got {
		if m.msg != want[i] || m.lParam != pointLParam(10, 20) {
			t.Fatalf("msg %d = %+v", i, m)
		}
	}
	if got[1].wParam&tiMkRButton == 0 || got[2].wParam&tiMkRButton != 0 {
		t.Fatal("button state flags wrong")
	}
}

func TestPlanRDPModifierChordReleasesInReverse(t *testing.T) {
	got := msgs(t, TaskInput{Kind: "key", Key: "End", Modifiers: []string{"ctrl", "alt"}}, 0, 0, 0, 0)
	// Ctrl 按下、Alt 按下、End 按下/松开（Alt 按住时为 SYSKEY）、Alt 松开、Ctrl 松开。
	want := []struct {
		msg uint32
		vk  uintptr
	}{{tiWmKeyDown, 0x11}, {tiWmSysKeyDown, 0x12}, {tiWmSysKeyDown, 0x23}, {tiWmSysKeyUp, 0x23}, {tiWmSysKeyUp, 0x12}, {tiWmKeyUp, 0x11}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i, m := range got {
		if m.msg != want[i].msg || m.wParam != want[i].vk {
			t.Fatalf("msg %d = %+v, want %+v", i, m, want[i])
		}
	}
	if got[2].lParam&(1<<24) == 0 {
		t.Fatal("End is an extended key")
	}
}

func TestPlanRDPTextUsesShiftAndRejectsUnmappable(t *testing.T) {
	got := msgs(t, TaskInput{Kind: "text", Text: "aB"}, 0, 0, 0, 0)
	if len(got) != 6 || got[2].key == nil || got[2].wParam != 0x10 || got[2].key.up || !got[5].key.up || got[5].wParam != 0x10 {
		t.Fatalf("got %+v", got)
	}
	for _, m := range got {
		if m.key == nil {
			t.Fatal("text must be sent as key events")
		}
	}
	if planRDPInput(TaskInput{Kind: "text", Text: "a你"}, 0, 0, 0, 0, usKeys) != nil {
		t.Fatal("characters outside the layout must reject the whole text")
	}
}

func TestPlanRDPScrollAndDrag(t *testing.T) {
	got := msgs(t, TaskInput{Kind: "scroll", DY: 2, DX: -1}, 5, 6, 0, 0)
	if len(got) != 4 || got[1].msg != tiWmMouseWheel || int16(got[1].wParam>>16) != -tiWheelDelta || !got[1].screen ||
		got[3].msg != tiWmMouseHWheel || int16(got[3].wParam>>16) != -tiWheelDelta {
		t.Fatalf("scroll = %+v", got)
	}
	got = msgs(t, TaskInput{Kind: "drag", Button: "left"}, 0, 0, 80, 40)
	last := got[len(got)-1]
	if got[1].msg != tiWmLButtonDown || last.msg != tiWmLButtonUp || last.lParam != pointLParam(80, 40) || got[len(got)-2].wParam&tiMkLButton == 0 {
		t.Fatalf("drag = %+v", got)
	}
}

func TestPlanRDPRejectsUnknown(t *testing.T) {
	for _, a := range []TaskInput{{Kind: "key", Key: "PrintScreen"}, {Kind: "click", Button: "back"}, {Kind: "key", Key: "a", Modifiers: []string{"hyper"}}, {Kind: "text", Text: "a", Modifiers: []string{"ctrl"}}, {Kind: "hover"}} {
		if planRDPInput(a, 0, 0, 0, 0, usKeys) != nil {
			t.Errorf("planned %+v", a)
		}
	}
	// 键表覆盖协议的全部键名。
	for _, name := range []string{"Return", "Escape", "Tab", "BackSpace", "Delete", "Insert", "Home", "End", "Page_Up", "Page_Down", "Left", "Right", "Up", "Down", "space", "Super_L", "F1", "F12", "a", "z", "q", "m", "0", "9"} {
		if _, ok := rdpTaskKeys[name]; !ok {
			t.Errorf("missing key %s", name)
		}
	}
	if rdpTaskKeys["a"].scan != 0x1e || rdpTaskKeys["z"].scan != 0x2c || rdpTaskKeys["q"].scan != 0x10 || rdpTaskKeys["m"].scan != 0x32 || rdpTaskKeys["p"].scan != 0x19 {
		t.Fatal("letter scan codes wrong")
	}
}

func TestRDPKeyBatchesRespectSendKeysLimit(t *testing.T) {
	// "Installers" 含一个大写字母，共 22 个事件，超过 SendKeys 单次 20 个的上限。
	plan := msgs(t, TaskInput{Kind: "text", Text: "Installers"}, 0, 0, 0, 0)
	var keys []rdpKeyEvent
	for _, m := range plan {
		keys = append(keys, *m.key)
	}
	batches := rdpKeyBatches(keys)
	var joined []rdpKeyEvent
	for _, b := range batches {
		if len(b) == 0 || len(b) > rdpSendKeysMax {
			t.Fatalf("batch size %d", len(b))
		}
		joined = append(joined, b...)
	}
	if len(batches) != 2 || len(joined) != len(keys) {
		t.Fatalf("batches=%d events=%d want 2/%d", len(batches), len(joined), len(keys))
	}
	for i := range keys {
		if joined[i] != keys[i] {
			t.Fatalf("event %d reordered", i)
		}
	}
	if rdpKeyBatches(nil) != nil {
		t.Fatal("empty input must yield no batches")
	}
}
