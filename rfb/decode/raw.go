// Derived from TigerVNC common/rfb/RawDecoder.cxx, CopyRectDecoder.cxx
// (GPL-2.0-or-later).
package decode

import (
	"image"
	"io"

	"github.com/si-mods/MyVNC/rfb/pixel"
)

// Raw is the Raw encoding (0).
type Raw struct{ plain }

func (Raw) Decode(r io.Reader, rect image.Rectangle, pf *pixel.Format, fb *image.RGBA) error {
	if err := check(fb, rect); err != nil {
		return err
	}
	c, err := newConv(pf)
	if err != nil {
		return err
	}
	w := rect.Dx()
	row := make([]byte, w*4)
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		if err := c.readN(r, w, row); err != nil {
			return err
		}
		o := fb.PixOffset(rect.Min.X, y)
		copy(fb.Pix[o:o+w*4], row)
	}
	return nil
}

// CopyRect is the CopyRect encoding (1).
type CopyRect struct{ plain }

func (CopyRect) Decode(r io.Reader, rect image.Rectangle, _ *pixel.Format, fb *image.RGBA) error {
	sx, err := readU16(r)
	if err != nil {
		return err
	}
	sy, err := readU16(r)
	if err != nil {
		return err
	}
	src := rect.Sub(rect.Min).Add(image.Pt(sx, sy))
	if err := check(fb, rect); err != nil {
		return err
	}
	if err := check(fb, src); err != nil {
		return err
	}
	if rect.Empty() {
		return nil
	}
	rowBytes, height := rect.Dx()*4, rect.Dy()
	start, stride := 0, fb.Stride
	if rect.Min.Y > src.Min.Y {
		// Copy upward when the target is below the source so overlapping
		// rows are read before they are overwritten.
		start, stride = height-1, -stride
	}
	from := fb.PixOffset(src.Min.X, src.Min.Y+start)
	to := fb.PixOffset(rect.Min.X, rect.Min.Y+start)
	for range height {
		// copy handles horizontal overlap within a row.
		copy(fb.Pix[to:to+rowBytes], fb.Pix[from:from+rowBytes])
		from += stride
		to += stride
	}
	return nil
}
