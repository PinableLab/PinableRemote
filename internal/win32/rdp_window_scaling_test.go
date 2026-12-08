package win32

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

type windowScaleFixture struct {
	writes []string
	fail   string
}

func (f *windowScaleFixture) write(value string) error {
	f.writes = append(f.writes, value)
	if f.fail == value {
		return errors.New("native setting failed")
	}
	return nil
}

func (f *windowScaleFixture) setSmartSizing(on bool) error {
	return f.write(fmt.Sprintf("smart=%t", on))
}

func (f *windowScaleFixture) setZoom(pct int32) error {
	return f.write(fmt.Sprintf("zoom=%d", pct))
}

func TestWindowScalingTransitions(t *testing.T) {
	state := rdpWindowScaling{smart: true, smartKnown: true, zoom: 100}
	ctrl := windowScaleFixture{}
	for _, tc := range []struct {
		fit  bool
		zoom int32
		want []string
	}{
		{true, 100, nil},
		{false, 150, []string{"smart=false", "zoom=150"}},
		{false, 150, nil},
		{false, 100, []string{"zoom=100"}},
		{false, 75, []string{"zoom=75"}},
		{true, 100, []string{"zoom=100", "smart=true"}},
		{false, 100, []string{"smart=false"}},
	} {
		ctrl.writes = nil
		if err := state.apply(&ctrl, tc.fit, tc.zoom); err != nil || !state.matches(tc.fit, tc.zoom) || !slices.Equal(ctrl.writes, tc.want) {
			t.Fatalf("fit=%t zoom=%d: calls %v, want %v; state=%+v err=%v", tc.fit, tc.zoom, ctrl.writes, tc.want, state, err)
		}
	}
}

func TestWindowScalingRetriesFailedNativeWrite(t *testing.T) {
	state := rdpWindowScaling{smart: true, smartKnown: true, zoom: 100}
	ctrl := windowScaleFixture{fail: "zoom=150"}
	if err := state.apply(&ctrl, false, 150); err == nil || state.matches(false, 150) {
		t.Fatal("reported success after failed zoom")
	}
	ctrl.fail, ctrl.writes = "", nil
	if err := state.apply(&ctrl, false, 150); err != nil || !state.matches(false, 150) || !slices.Equal(ctrl.writes, []string{"zoom=150"}) {
		t.Fatalf("retry did not resume at failed step: %v, %v", ctrl.writes, err)
	}
}

func TestRDPFitRect(t *testing.T) {
	for _, tc := range []struct {
		name         string
		w, h, rw, rh int32
		want         [4]int32
	}{
		{"square window", 900, 900, 1920, 1080, [4]int32{0, 227, 900, 506}},
		{"wide window", 1600, 900, 1024, 768, [4]int32{200, 30, 1200, 900}},
		{"same aspect", 1280, 720, 1920, 1080, [4]int32{0, 30, 1280, 720}},
		{"not yet negotiated", 900, 900, 0, 0, [4]int32{0, 30, 900, 900}},
		{"tiny window", 1, 1, 8192, 200, [4]int32{0, 30, 1, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := rdpFitRect(0, 30, tc.w, tc.h, tc.rw, tc.rh); got != tc.want {
				t.Fatalf("rect = %v, want %v", got, tc.want)
			}
		})
	}
}
