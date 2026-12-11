package qrterm

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func TestDetectGridSize41x41(t *testing.T) {
	// Create a synthetic 41x41 QR image scaled 10x (410x410) with a 30px quiet zone (470x470).
	const mod = 10
	const grid = 41
	const pad = 30
	img := image.NewGray(image.Rect(0, 0, grid*mod+2*pad, grid*mod+2*pad))
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			img.SetGray(x, y, color.Gray{Y: 255})
		}
	}

	drawFinder := func(mx, my int) {
		for dy := range 7 {
			for dx := range 7 {
				dark := dy == 0 || dy == 6 || dx == 0 || dx == 6 || (dx >= 2 && dx <= 4 && dy >= 2 && dy <= 4)
				if dark {
					for py := range mod {
						for px := range mod {
							img.SetGray(pad+(mx+dx)*mod+px, pad+(my+dy)*mod+py, color.Gray{Y: 0})
						}
					}
				}
			}
		}
	}
	drawFinder(0, 0)
	drawFinder(grid-7, 0)
	drawFinder(0, grid-7)

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}

	out, err := RenderImage(buf.Bytes())
	if err != nil {
		t.Fatalf("RenderImage: %v", err)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	// 41 modules + 4 quiet-zone modules = 45 rows -> ceil(45/2) = 23 terminal lines.
	if len(lines) != 23 {
		t.Fatalf("expected 23 terminal lines for 41x41 QR, got %d", len(lines))
	}
}
