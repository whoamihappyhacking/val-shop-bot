package qrterm

import (
	"bytes"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"
)

// RenderImage decodes PNG/JPEG QR image bytes, detects the module grid size from
// the top-left finder pattern, and renders the QR code using Unicode half-blocks.
func RenderImage(imgBytes []byte) (string, error) {
	img, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return "", err
	}

	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return "", nil
	}

	minX, minY, maxX, maxY := w, h, 0, 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if isDark(img.At(b.Min.X+x, b.Min.Y+y)) {
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	if maxX <= minX || maxY <= minY {
		return "", nil
	}

	cropW := maxX - minX + 1
	cropH := maxY - minY + 1
	gridSize := detectGridSize(img, b.Min.X+minX, b.Min.Y+minY, cropW)

	var sb strings.Builder
	// 2-module quiet zone improves camera recognition on dark terminal themes.
	for gy := -2; gy <= gridSize+1; gy += 2 {
		for gx := -2; gx <= gridSize+1; gx++ {
			topDark := sampleDark(img, b.Min.X+minX, b.Min.Y+minY, cropW, cropH, gx, gy, gridSize)
			botDark := sampleDark(img, b.Min.X+minX, b.Min.Y+minY, cropW, cropH, gx, gy+1, gridSize)
			switch {
			case !topDark && !botDark:
				sb.WriteRune('█')
			case topDark && botDark:
				sb.WriteRune(' ')
			case !topDark && botDark:
				sb.WriteRune('▀')
			case topDark && !botDark:
				sb.WriteRune('▄')
			}
		}
		sb.WriteByte('\n')
	}
	return sb.String(), nil
}

func detectGridSize(img image.Image, ox, oy, cropW int) int {
	// Measure the 7-module top bar of the top-left finder pattern.
	finderPx := 0
	sampleY := oy + 1
	for x := 0; x < cropW; x++ {
		if isDark(img.At(ox+x, sampleY)) {
			finderPx++
		} else if finderPx > 0 {
			break
		}
	}
	if finderPx >= 7 {
		modPx := float64(finderPx) / 7.0
		est := int(math.Round(float64(cropW) / modPx))
		if est >= 21 && est <= 177 {
			// Snap to standard QR version size (4*v + 17) when within 1 module.
			rem := (est - 17) % 4
			if rem == 1 {
				est--
			} else if rem == 3 {
				est++
			}
			return est
		}
	}
	return 41
}

func sampleDark(img image.Image, ox, oy, cw, ch, gx, gy, grid int) bool {
	if gx < 0 || gy < 0 || gx >= grid || gy >= grid {
		return false
	}
	px := ox + (gx*cw+cw/2)/grid
	py := oy + (gy*ch+ch/2)/grid
	return isDark(img.At(px, py))
}

func isDark(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	lum := (299*r + 587*g + 114*b) / 1000
	return lum < 32768
}
