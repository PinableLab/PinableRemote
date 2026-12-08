package win32

// These two native controls are mutually exclusive. Remember successful
// writes individually so a partial failure can be retried safely.
type rdpWindowScaling struct {
	smart, smartKnown bool
	zoom              int32
}

type rdpWindowScaleControl interface {
	setSmartSizing(bool) error
	setZoom(int32) error
}

func (s rdpWindowScaling) matches(fit bool, percent int32) bool {
	return s.smartKnown && s.smart == fit && s.zoom == percent
}

func (s *rdpWindowScaling) apply(control rdpWindowScaleControl, fit bool, percent int32) error {
	if fit && s.zoom != 100 {
		if err := control.setZoom(100); err != nil {
			return err
		}
		s.zoom = 100
	}
	if !s.smartKnown || s.smart != fit {
		if err := control.setSmartSizing(fit); err != nil {
			return err
		}
		s.smart, s.smartKnown = fit, true
	}
	if !fit && s.zoom != percent {
		if err := control.setZoom(percent); err != nil {
			return err
		}
		s.zoom = percent
	}
	return nil
}

// rdpFitRect centers a remote desktop inside the available client pixels.
// Keep the native child within this rectangle so both drawing and pointer
// input use the same origin and scale; the parent paints the unused area.
func rdpFitRect(x, y, w, h, remoteW, remoteH int32) [4]int32 {
	if w <= 0 || h <= 0 || remoteW <= 0 || remoteH <= 0 {
		return [4]int32{x, y, w, h}
	}
	dw, dh := w, h
	if int64(w)*int64(remoteH) > int64(h)*int64(remoteW) {
		dw = max(1, int32(int64(h)*int64(remoteW)/int64(remoteH)))
	} else {
		dh = max(1, int32(int64(w)*int64(remoteH)/int64(remoteW)))
	}
	return [4]int32{x + (w-dw)/2, y + (h-dh)/2, dw, dh}
}
