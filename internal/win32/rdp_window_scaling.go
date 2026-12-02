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
