package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

// Pure Go 4x-supersampled SDF renderer for the FuckBurstMode app icon:
// - Obsidian squircle base with subtle vertical brushed metallic gradient & hairline specular rim
// - Three stepped burst frames receding into depth
// - Precision emerald AF corner brackets & center focus dot in the front hero frame
func main() {
	const outSize = 1024
	const ss = 2 // 2048x2048 supersampling for razor-sharp smooth curves & hairlines
	hi := renderIcon(outSize * ss)
	base := downsampleBox(hi, outSize, outSize)

	appIconPath := filepath.Join("build", "appicon.png")
	if err := os.MkdirAll(filepath.Dir(appIconPath), 0o755); err != nil {
		panic(err)
	}
	if err := writePNG(appIconPath, base); err != nil {
		panic(err)
	}

	icoSizes := []int{16, 24, 32, 48, 64, 128, 256}
	var iconBlobs [][]byte
	for _, s := range icoSizes {
		var img *image.NRGBA
		if s == outSize {
			img = base
		} else {
			img = downsampleLanczosOrBox(base, s, s)
		}
		if s >= 256 {
			// 256px uses PNG inside ICO per Microsoft specification.
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				panic(err)
			}
			iconBlobs = append(iconBlobs, buf.Bytes())
		} else {
			// Sizes < 256px use standard 32-bit BGRA DIB (BMP + 1-bit AND mask) for maximum Windows Shell compatibility.
			iconBlobs = append(iconBlobs, encodeDIB(img))
		}
	}

	icoPath := filepath.Join("build", "windows", "icon.ico")
	if err := os.MkdirAll(filepath.Dir(icoPath), 0o755); err != nil {
		panic(err)
	}
	if err := writeICO(icoPath, icoSizes, iconBlobs); err != nil {
		panic(err)
	}

	fmt.Printf("Generated %s (%dx%d) and %s (%d sizes)\n", appIconPath, outSize, outSize, icoPath, len(icoSizes))
}

func renderIcon(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	inv := 1.0 / float64(size)

	for y := 0; y < size; y++ {
		ny := (float64(y) + 0.5) * inv
		for x := 0; x < size; x++ {
			nx := (float64(x) + 0.5) * inv
			img.SetNRGBA(x, y, shadePixel(nx, ny, float64(size)))
		}
	}
	return img
}

func shadePixel(nx, ny, size float64) color.NRGBA {
	px := nx - 0.5
	py := ny - 0.5

	// Outer obsidian rounded square (squircle-ish)
	const outerHalf = 0.435
	const outerRadius = 0.115
	dOuter := sdRoundRect(px, py, outerHalf, outerHalf, outerRadius)
	if dOuter > 0.002 {
		return color.NRGBA{0, 0, 0, 0}
	}

	aa := clamp01(0.5 - dOuter*size*0.5)

	// Base metallic dark gradient (top-left slightly warmer slate, bottom-right deep obsidian)
	t := clamp01(0.55*ny + 0.45*nx)
	r := lerp(26, 10, t)
	g := lerp(31, 12, t)
	b := lerp(40, 16, t)

	// Subtle top-center ambient glow
	glowDist := math.Hypot(px*1.15, (ny-0.14)*1.35)
	glow := math.Exp(-glowDist*glowDist*5.5) * 0.22
	r += glow * 28
	g += glow * 72
	b += glow * 64

	// Subtle diagonal emerald bloom behind the hero frame
	emDist := math.Hypot((nx-0.44)*1.2, (ny-0.56)*1.25)
	emGlow := math.Exp(-emDist*emDist*10.0) * 0.14
	r += emGlow * 16
	g += emGlow * 185
	b += emGlow * 129

	// Inner hairline rim light around the squircle edge
	rimDist := math.Abs(dOuter + 0.006)
	rimAlpha := clamp01(1.0 - rimDist*size*0.26)
	if rimAlpha > 0 {
		// Brighter along top edge, subtle along bottom
		rimStrength := lerp(0.28, 0.08, ny)
		r = lerp(r, 220, rimAlpha*rimStrength)
		g = lerp(g, 232, rimAlpha*rimStrength)
		b = lerp(b, 245, rimAlpha*rimStrength)
	}

	// --- Three stepped burst frames ---
	// Back frame #3 (top-right, most recessed)
	r, g, b = blendBurstFrame(r, g, b, px-0.105, py+0.105, 0.215, 0.165, 0.032, 0.011, size,
		20, 26, 36, 0.85,
		110, 125, 148, 0.28,
		false)

	// Middle frame #2
	r, g, b = blendBurstFrame(r, g, b, px-0.032, py+0.032, 0.225, 0.172, 0.032, 0.012, size,
		18, 23, 31, 0.94,
		150, 166, 188, 0.42,
		false)

	// Front Hero frame #1 (bottom-left foreground, crisp white rim + emerald AF reticle)
	r, g, b = blendBurstFrame(r, g, b, px+0.045, py-0.048, 0.242, 0.184, 0.034, 0.016, size,
		13, 17, 23, 1.0,
		244, 247, 250, 0.96,
		true)

	// Hero frame subtle inner dark-teal glass sheen
	hx := px + 0.045
	hy := py - 0.048
	dHeroInner := sdRoundRect(hx, hy, 0.222, 0.164, 0.022)
	if dHeroInner < 0 {
		sheen := clamp01((0.12 - (hx*0.4 + hy*0.9)) * 1.4)
		r = lerp(r, 24, sheen*0.24)
		g = lerp(g, 52, sheen*0.28)
		b = lerp(b, 48, sheen*0.24)
	}

	// --- Emerald Precision AF Focus Brackets inside the hero frame ---
	bracketHalfW := 0.118
	bracketHalfH := 0.088
	armLen := 0.056
	strokeHalf := 0.0135

	afAlpha := afBracketsAlpha(hx, hy, bracketHalfW, bracketHalfH, armLen, strokeHalf, size)
	// Center crisp AF lock dot + small crosshair ring
	dotDist := math.Hypot(hx, hy) - 0.022
	dotAlpha := clamp01(0.5 - dotDist*size*0.5)
	// Thin lock ring around center dot
	ringDist := math.Abs(math.Hypot(hx, hy)-0.046) - 0.0055
	ringAlpha := clamp01(0.5-ringDist*size*0.5) * 0.48

	emAlpha := clamp01(math.Max(afAlpha, math.Max(dotAlpha, ringAlpha)))
	if emAlpha > 0 {
		// Vertical emerald gradient (#34D399 top -> #10B981 bottom)
		gt := clamp01((hy + bracketHalfH) / (2 * bracketHalfH))
		er := lerp(74, 14, gt)
		eg := lerp(236, 185, gt)
		eb := lerp(176, 129, gt)
		r = lerp(r, er, emAlpha)
		g = lerp(g, eg, emAlpha)
		b = lerp(b, eb, emAlpha)
	}

	return color.NRGBA{
		R: toByte(r),
		G: toByte(g),
		B: toByte(b),
		A: toByte(aa * 255),
	}
}

func blendBurstFrame(
	r, g, b float64,
	fx, fy, hw, hh, rad, stroke float64,
	size float64,
	fillR, fillG, fillB, fillA float64,
	borderR, borderG, borderB, borderA float64,
	withShadow bool,
) (float64, float64, float64) {
	if withShadow {
		dSh := sdRoundRect(fx-0.012, fy-0.018, hw+0.006, hh+0.006, rad+0.008)
		sh := clamp01(1.0-dSh/0.055) * 0.55
		if dSh < 0 {
			sh = 0.55
		}
		if sh > 0 {
			r = lerp(r, 0, sh)
			g = lerp(g, 0, sh)
			b = lerp(b, 0, sh)
		}
	}

	d := sdRoundRect(fx, fy, hw, hh, rad)
	// Fill
	covFill := clamp01(0.5-d*size*0.5) * fillA
	if covFill > 0 {
		r = lerp(r, fillR, covFill)
		g = lerp(g, fillG, covFill)
		b = lerp(b, fillB, covFill)
	}

	// Inner stroke
	dStroke := math.Abs(d+stroke*0.5) - stroke*0.5
	covBorder := clamp01(0.5-dStroke*size*0.5) * borderA
	if covBorder > 0 {
		r = lerp(r, borderR, covBorder)
		g = lerp(g, borderG, covBorder)
		b = lerp(b, borderB, covBorder)
	}
	return r, g, b
}

func afBracketsAlpha(px, py, hw, hh, arm, strokeHalf, size float64) float64 {
	// Symmetric across both axes
	ax := math.Abs(px)
	ay := math.Abs(py)

	// Horizontal arm segment from (hw-arm, hh) to (hw, hh)
	dH := sdSegment(ax, ay, hw-arm, hh, hw, hh) - strokeHalf
	// Vertical arm segment from (hw, hh-arm) to (hw, hh)
	dV := sdSegment(ax, ay, hw, hh-arm, hw, hh) - strokeHalf
	d := math.Min(dH, dV)
	return clamp01(0.5 - d*size*0.5)
}

func sdRoundRect(px, py, hw, hh, r float64) float64 {
	qx := math.Abs(px) - (hw - r)
	qy := math.Abs(py) - (hh - r)
	ox := math.Max(qx, 0)
	oy := math.Max(qy, 0)
	outside := math.Hypot(ox, oy)
	inside := math.Min(math.Max(qx, qy), 0)
	return outside + inside - r
}

func sdSegment(px, py, ax, ay, bx, by float64) float64 {
	pax := px - ax
	pay := py - ay
	bax := bx - ax
	bay := by - ay
	denom := bax*bax + bay*bay
	h := 0.0
	if denom > 0 {
		h = clamp01((pax*bax + pay*bay) / denom)
	}
	return math.Hypot(pax-bax*h, pay-bay*h)
}

func downsampleBox(src *image.NRGBA, dstW, dstH int) *image.NRGBA {
	return downsampleLanczosOrBox(src, dstW, dstH)
}

// Area-averaged box downsampler using premultiplied alpha so edges stay clean with zero dark halos.
func downsampleLanczosOrBox(src *image.NRGBA, dstW, dstH int) *image.NRGBA {
	sb := src.Bounds()
	srcW := sb.Dx()
	srcH := sb.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))

	scaleX := float64(srcW) / float64(dstW)
	scaleY := float64(srcH) / float64(dstH)

	for dy := 0; dy < dstH; dy++ {
		y0 := float64(dy) * scaleY
		y1 := y0 + scaleY
		iy0 := int(math.Floor(y0))
		iy1 := int(math.Ceil(y1))
		if iy1 > srcH {
			iy1 = srcH
		}
		for dx := 0; dx < dstW; dx++ {
			x0 := float64(dx) * scaleX
			x1 := x0 + scaleX
			ix0 := int(math.Floor(x0))
			ix1 := int(math.Ceil(x1))
			if ix1 > srcW {
				ix1 = srcW
			}

			var sumR, sumG, sumB, sumA, sumW float64
			for sy := iy0; sy < iy1; sy++ {
				wy := math.Min(y1, float64(sy+1)) - math.Max(y0, float64(sy))
				if wy <= 0 {
					continue
				}
				for sx := ix0; sx < ix1; sx++ {
					wx := math.Min(x1, float64(sx+1)) - math.Max(x0, float64(sx))
					if wx <= 0 {
						continue
					}
					w := wx * wy
					c := src.NRGBAAt(sx+sb.Min.X, sy+sb.Min.Y)
					a := float64(c.A) / 255.0
					sumR += float64(c.R) * a * w
					sumG += float64(c.G) * a * w
					sumB += float64(c.B) * a * w
					sumA += a * w
					sumW += w
				}
			}

			if sumA <= 1e-6 || sumW <= 1e-6 {
				dst.SetNRGBA(dx, dy, color.NRGBA{0, 0, 0, 0})
				continue
			}
			outA := sumA / sumW
			dst.SetNRGBA(dx, dy, color.NRGBA{
				R: toByte(sumR / sumA),
				G: toByte(sumG / sumA),
				B: toByte(sumB / sumA),
				A: toByte(outA * 255),
			})
		}
	}
	return dst
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	return enc.Encode(f, img)
}

func encodeDIB(img *image.NRGBA) []byte {
	b := img.Bounds()
	w := b.Dx()
	h := b.Dy()
	// AND mask rows are 1-bit per pixel, padded to 4-byte boundaries.
	andRowBytes := ((w + 31) / 32) * 4

	var buf bytes.Buffer
	// BITMAPINFOHEADER (40 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(40))                   // biSize
	_ = binary.Write(&buf, binary.LittleEndian, int32(w))                     // biWidth
	_ = binary.Write(&buf, binary.LittleEndian, int32(h*2))                   // biHeight (XOR + AND)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))                    // biPlanes
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))                   // biBitCount (BGRA)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                    // biCompression (BI_RGB)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(w*h*4+andRowBytes*h))  // biSizeImage
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))                     // biXPelsPerMeter
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))                     // biYPelsPerMeter
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                    // biClrUsed
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))                    // biClrImportant

	// XOR pixel data (bottom-up BGRA)
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(x+b.Min.X, y+b.Min.Y)
			buf.WriteByte(c.B)
			buf.WriteByte(c.G)
			buf.WriteByte(c.R)
			buf.WriteByte(c.A)
		}
	}

	// AND mask (bottom-up, bit=1 where pixel is fully transparent)
	andRow := make([]byte, andRowBytes)
	for y := h - 1; y >= 0; y-- {
		for i := range andRow {
			andRow[i] = 0
		}
		for x := 0; x < w; x++ {
			if img.NRGBAAt(x+b.Min.X, y+b.Min.Y).A == 0 {
				andRow[x/8] |= 1 << uint(7-(x%8))
			}
		}
		buf.Write(andRow)
	}
	return buf.Bytes()
}

func writeICO(path string, sizes []int, blobs [][]byte) error {
	var buf bytes.Buffer
	// ICONDIR header (6 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))          // reserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))          // type = icon
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(sizes))) // count

	offset := uint32(6 + 16*len(sizes))
	for i, s := range sizes {
		dim := byte(s)
		if s >= 256 {
			dim = 0 // 0 means 256 in ICO format
		}
		buf.WriteByte(dim)                                                // width
		buf.WriteByte(dim)                                                // height
		buf.WriteByte(0)                                                  // color palette
		buf.WriteByte(0)                                                  // reserved
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))            // color planes
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))           // bits per pixel
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(blobs[i]))) // size
		_ = binary.Write(&buf, binary.LittleEndian, offset)               // offset
		offset += uint32(len(blobs[i]))
	}
	for _, blob := range blobs {
		buf.Write(blob)
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func lerp(a, b, t float64) float64 {
	return a + (b-a)*t
}

func toByte(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(math.Round(v))
}
