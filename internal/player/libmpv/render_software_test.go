//go:build (darwin && arm64) || ((windows || linux) && amd64)

package libmpv

import (
	"errors"
	"testing"

	"mumu/internal/player"
)

func TestRGBARowBytes(t *testing.T) {
	tests := []struct {
		name           string
		width, height  int
		stride, length int
		wantRowBytes   int
		wantInvalid    bool
	}{
		{name: "tight", width: 2, height: 2, stride: 8, length: 16, wantRowBytes: 8},
		{name: "padded row", width: 2, height: 2, stride: 12, length: 24, wantRowBytes: 8},
		{name: "zero width", width: 0, height: 2, stride: 0, length: 0, wantInvalid: true},
		{name: "zero height", width: 2, height: 0, stride: 8, length: 0, wantInvalid: true},
		{name: "short stride", width: 2, height: 2, stride: 7, length: 14, wantInvalid: true},
		{name: "short buffer", width: 2, height: 2, stride: 8, length: 15, wantInvalid: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := rgbaRowBytes(test.width, test.height, test.stride, test.length)
			if test.wantInvalid {
				if !errors.Is(err, player.ErrInvalid) {
					t.Fatalf("error = %v, want ErrInvalid", err)
				}

				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != test.wantRowBytes {
				t.Fatalf("row bytes = %d, want %d", got, test.wantRowBytes)
			}
		})
	}
}

func TestMakeOpaqueFillsPixelsAndKeepsPadding(t *testing.T) {
	const (
		width   = 2
		height  = 2
		stride  = 12
		rowByte = 8
	)
	pixels := make([]byte, stride*height)
	for i := range pixels {
		pixels[i] = 0x40
	}

	makeOpaque(pixels, rowByte, stride, height)

	for y := range height {
		row := pixels[y*stride : y*stride+rowByte]
		for x := range width {
			if row[4*x+3] != 0xFF {
				t.Fatalf("pixel %d,%d alpha = %#x, want 0xff", x, y, row[4*x+3])
			}
		}
		for _, padding := range pixels[y*stride+rowByte : (y+1)*stride] {
			if padding != 0x40 {
				t.Fatalf("row %d padding = %#x, want untouched", y, padding)
			}
		}
	}
}
