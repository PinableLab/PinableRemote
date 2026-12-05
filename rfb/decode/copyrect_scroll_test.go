package decode

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"testing"

	"github.com/si-mods/MyVNC/rfb/pixel"
)

func BenchmarkCopyRectScroll(b *testing.B) {
	const rows = 64
	for _, sz := range []image.Point{{X: 1920, Y: 1080}, {X: 3840, Y: 2160}} {
		for _, delta := range []int{-rows, rows} {
			b.Run(fmt.Sprintf("%dx%d/%+d", sz.X, sz.Y, delta), func(b *testing.B) {
				fb := image.NewRGBA(image.Rectangle{Max: sz})
				srcY, dstY := max(0, -delta), max(0, delta)
				dst := image.Rect(0, dstY, sz.X, dstY+sz.Y-rows)
				for i := range fb.Pix {
					fb.Pix[i] = byte(i*31 + i>>11)
				}
				var positions [4]byte
				binary.BigEndian.PutUint16(positions[2:], uint16(srcY))
				rd := bytes.NewReader(positions[:])
				d := CopyRect{}
				b.SetBytes(int64(dst.Dx() * dst.Dy() * 4))
				b.ReportAllocs()
				for b.Loop() {
					rd.Reset(positions[:])
					if err := d.Decode(rd, dst, &pixel.RGBA, fb); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func TestCopyRectDirectionsMatchSnapshot(t *testing.T) {
	for _, offset := range []image.Point{
		{X: 0, Y: -2}, {X: 0, Y: 2}, {X: -2, Y: 0}, {X: 2, Y: 0},
		{X: -2, Y: -2}, {X: 2, Y: 2}, {X: 0, Y: 0}, {X: 4, Y: 0},
	} {
		t.Run(offset.String(), func(t *testing.T) {
			container := image.NewRGBA(image.Rect(0, 0, 18, 15))
			for i := range container.Pix {
				container.Pix[i] = byte((i * 31) ^ (i >> 4))
			}
			fb := container.SubImage(image.Rect(1, 1, 17, 14)).(*image.RGBA)
			before := bytes.Clone(container.Pix)
			expected := bytes.Clone(before)
			src := image.Rect(5, 5, 9, 9)
			dst := src.Add(offset)
			for y := range src.Dy() {
				from := container.PixOffset(src.Min.X, src.Min.Y+y)
				to := container.PixOffset(dst.Min.X, dst.Min.Y+y)
				copy(expected[to:to+4*src.Dx()], before[from:from+4*src.Dx()])
			}
			var positions [4]byte
			binary.BigEndian.PutUint16(positions[:], uint16(src.Min.X))
			binary.BigEndian.PutUint16(positions[2:], uint16(src.Min.Y))
			if err := (CopyRect{}).Decode(bytes.NewReader(positions[:]), dst, &pixel.RGBA, fb); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(container.Pix, expected) {
				t.Fatalf("incorrect copy for offset %v (padded framebuffer)", offset)
			}
		})
	}
}
