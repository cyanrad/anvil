package computer

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
)

// resizeRGBA performs fast fixed-point bilinear resampling of src into a new dstW x dstH RGBA image.
func resizeRGBA(src *image.RGBA, dstW, dstH int) *image.RGBA {
	sb := src.Bounds()
	srcW, srcH := sb.Dx(), sb.Dy()
	if srcW == dstW && srcH == dstH {
		out := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
		copy(out.Pix, src.Pix)
		return out
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))

	// Precompute horizontal lookup tables (16.8 fixed-point weights) so the inner loop does zero float math.
	x0s := make([]int, dstW)
	x1s := make([]int, dstW)
	fxs := make([]uint32, dstW)
	xScale := float64(srcW) / float64(dstW)
	for x := 0; x < dstW; x++ {
		sx := (float64(x)+0.5)*xScale - 0.5
		if sx < 0 {
			sx = 0
		}
		x0 := int(sx)
		x1 := x0 + 1
		if x1 >= srcW {
			x1 = srcW - 1
		}
		x0s[x] = x0 * 4
		x1s[x] = x1 * 4
		fxs[x] = uint32((sx-float64(x0))*256.0 + 0.5)
	}

	yScale := float64(srcH) / float64(dstH)
	srcPix := src.Pix
	dstPix := dst.Pix
	srcStride := src.Stride
	dstStride := dst.Stride

	for y := 0; y < dstH; y++ {
		sy := (float64(y)+0.5)*yScale - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		y1 := y0 + 1
		if y1 >= srcH {
			y1 = srcH - 1
		}
		fy := uint32((sy-float64(y0))*256.0 + 0.5)
		invFy := 256 - fy
		row0 := y0 * srcStride
		row1 := y1 * srcStride
		dy := y * dstStride

		for x := 0; x < dstW; x++ {
			fx := fxs[x]
			invFx := 256 - fx
			w00 := invFx * invFy
			w10 := fx * invFy
			w01 := invFx * fy
			w11 := fx * fy

			i00 := row0 + x0s[x]
			i10 := row0 + x1s[x]
			i01 := row1 + x0s[x]
			i11 := row1 + x1s[x]

			di := dy + x*4
			dstPix[di] = uint8((uint32(srcPix[i00])*w00 + uint32(srcPix[i10])*w10 + uint32(srcPix[i01])*w01 + uint32(srcPix[i11])*w11 + 32768) >> 16)
			dstPix[di+1] = uint8((uint32(srcPix[i00+1])*w00 + uint32(srcPix[i10+1])*w10 + uint32(srcPix[i01+1])*w01 + uint32(srcPix[i11+1])*w11 + 32768) >> 16)
			dstPix[di+2] = uint8((uint32(srcPix[i00+2])*w00 + uint32(srcPix[i10+2])*w10 + uint32(srcPix[i01+2])*w01 + uint32(srcPix[i11+2])*w11 + 32768) >> 16)
			dstPix[di+3] = 255
		}
	}
	return dst
}

// drawCursorMarker overlays a crisp Steel-blue pointer ring at the current cursor position so every
// vision model can immediately verify where the cursor sits on screen.
func drawCursorMarker(img *image.RGBA, cx, cy int) {
	b := img.Bounds()
	if cx < 0 || cy < 0 || cx >= b.Dx() || cy >= b.Dy() {
		return
	}
	dark := color.RGBA{9, 9, 11, 220}
	accent := color.RGBA{96, 165, 250, 255} // Steel cool LED blue (#60a5fa)
	white := color.RGBA{244, 244, 245, 255}

	for dy := -9; dy <= 9; dy++ {
		for dx := -9; dx <= 9; dx++ {
			d := math.Hypot(float64(dx), float64(dy))
			switch {
			case d >= 6.2 && d <= 8.2:
				blendPixel(img, cx+dx, cy+dy, dark)
			case d >= 4.6 && d < 6.2:
				blendPixel(img, cx+dx, cy+dy, accent)
			case d <= 1.8:
				blendPixel(img, cx+dx, cy+dy, white)
			}
		}
	}
	for _, off := range []int{-11, -10, 10, 11} {
		blendPixel(img, cx+off, cy, accent)
		blendPixel(img, cx, cy+off, accent)
	}
}

// drawCoordGrid draws a subtle Steel-blue coordinate grid with dark-metal pixel labels every step (e.g. 100px).
func drawCoordGrid(img *image.RGBA, step int) {
	if step <= 0 {
		step = 100
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	lineColor := color.RGBA{96, 165, 250, 62}
	pillBg := color.RGBA{20, 20, 23, 205}
	textFg := color.RGBA{147, 197, 253, 245}

	for x := step; x < w; x += step {
		for y := 0; y < h; y++ {
			if y%2 == 0 {
				blendPixel(img, x, y, lineColor)
			}
		}
		drawDigitBadge(img, x+3, 4, fmt.Sprintf("%d", x), pillBg, textFg)
	}
	for y := step; y < h; y += step {
		for x := 0; x < w; x++ {
			if x%2 == 0 {
				blendPixel(img, x, y, lineColor)
			}
		}
		drawDigitBadge(img, 4, y+3, fmt.Sprintf("%d", y), pillBg, textFg)
	}
}

var bitmapDigits = map[byte][5]uint8{
	'0': {0b111, 0b101, 0b101, 0b101, 0b111},
	'1': {0b010, 0b110, 0b010, 0b010, 0b111},
	'2': {0b111, 0b001, 0b111, 0b100, 0b111},
	'3': {0b111, 0b001, 0b111, 0b001, 0b111},
	'4': {0b101, 0b101, 0b111, 0b001, 0b001},
	'5': {0b111, 0b100, 0b111, 0b001, 0b111},
	'6': {0b111, 0b100, 0b111, 0b101, 0b111},
	'7': {0b111, 0b001, 0b001, 0b010, 0b010},
	'8': {0b111, 0b101, 0b111, 0b101, 0b111},
	'9': {0b111, 0b101, 0b111, 0b001, 0b111},
}

func drawDigitBadge(img *image.RGBA, x, y int, text string, bg, fg color.RGBA) {
	padX, padY := 3, 2
	bw := len(text)*4 - 1 + padX*2
	bh := 5 + padY*2
	for dy := 0; dy < bh; dy++ {
		for dx := 0; dx < bw; dx++ {
			blendPixel(img, x+dx, y+dy, bg)
		}
	}
	ox := x + padX
	oy := y + padY
	for i := 0; i < len(text); i++ {
		glyph, ok := bitmapDigits[text[i]]
		if !ok {
			ox += 4
			continue
		}
		for row := 0; row < 5; row++ {
			bits := glyph[row]
			for col := 0; col < 3; col++ {
				if (bits>>(2-col))&1 == 1 {
					blendPixel(img, ox+col, oy+row, fg)
				}
			}
		}
		ox += 4
	}
}

func blendPixel(img *image.RGBA, x, y int, c color.RGBA) {
	b := img.Bounds()
	if x < b.Min.X || x >= b.Max.X || y < b.Min.Y || y >= b.Max.Y {
		return
	}
	idx := img.PixOffset(x, y)
	a := float64(c.A) / 255.0
	inv := 1.0 - a
	img.Pix[idx] = uint8(float64(c.R)*a + float64(img.Pix[idx])*inv + 0.5)
	img.Pix[idx+1] = uint8(float64(c.G)*a + float64(img.Pix[idx+1])*inv + 0.5)
	img.Pix[idx+2] = uint8(float64(c.B)*a + float64(img.Pix[idx+2])*inv + 0.5)
	img.Pix[idx+3] = 255
}

// encodeScreenshot encodes img as JPEG (quality 82) and optionally writes it to savePath.
func encodeScreenshot(img *image.RGBA, savePath string) (string, string, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 82}); err != nil {
		return "", "", fmt.Errorf("encode screenshot jpeg: %w", err)
	}
	raw := buf.Bytes()
	savedPath := ""
	if savePath != "" {
		if err := os.MkdirAll(filepath.Dir(savePath), 0o755); err == nil {
			if err := os.WriteFile(savePath, raw, 0o644); err == nil {
				savedPath = savePath
			}
		}
	}
	return base64.StdEncoding.EncodeToString(raw), savedPath, nil
}
