package tutorial

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"sync"
)

const sampleFolderName = "tutorial-sample"

type sampleSpec struct {
	name      string
	scene     string
	dtOrig    string
	subSec    string
	shutter   string
	shutterN  uint32
	shutterD  uint32
	iso       uint16
	focal     uint32
	sharp     bool
	pairARW   bool
	subjectDX int
	subjectDY int
	accent    color.RGBA
}

var sampleSpecs = []sampleSpec{
	// Burst 1: Basketball dunk (4 frames, 120ms apart). DUNK_003 is tack-sharp + ARW+JPG bundle.
	{name: "DUNK_001", scene: "dunk", dtOrig: "2026:12:17 14:10:00", subSec: "100", shutter: "1/2000", shutterN: 1, shutterD: 2000, iso: 800, focal: 135, sharp: false, subjectDX: -70, subjectDY: 45, accent: color.RGBA{249, 115, 22, 255}},
	{name: "DUNK_002", scene: "dunk", dtOrig: "2026:12:17 14:10:00", subSec: "220", shutter: "1/2000", shutterN: 1, shutterD: 2000, iso: 800, focal: 135, sharp: false, subjectDX: -22, subjectDY: 12, accent: color.RGBA{249, 115, 22, 255}},
	{name: "DUNK_003", scene: "dunk", dtOrig: "2026:12:17 14:10:00", subSec: "340", shutter: "1/2000", shutterN: 1, shutterD: 2000, iso: 800, focal: 135, sharp: true, pairARW: true, subjectDX: 8, subjectDY: -18, accent: color.RGBA{249, 115, 22, 255}},
	{name: "DUNK_004", scene: "dunk", dtOrig: "2026:12:17 14:10:00", subSec: "460", shutter: "1/2000", shutterN: 1, shutterD: 2000, iso: 800, focal: 135, sharp: false, subjectDX: 52, subjectDY: 18, accent: color.RGBA{249, 115, 22, 255}},

	// Burst 2: 100m sprint finish (3 frames, 150ms apart, 3s later). SPRINT_002 is sharpest.
	{name: "SPRINT_001", scene: "sprint", dtOrig: "2026:12:17 14:10:03", subSec: "100", shutter: "1/3200", shutterN: 1, shutterD: 3200, iso: 400, focal: 200, sharp: false, subjectDX: -60, subjectDY: 10, accent: color.RGBA{16, 185, 129, 255}},
	{name: "SPRINT_002", scene: "sprint", dtOrig: "2026:12:17 14:10:03", subSec: "250", shutter: "1/3200", shutterN: 1, shutterD: 3200, iso: 400, focal: 200, sharp: true, subjectDX: 0, subjectDY: 0, accent: color.RGBA{16, 185, 129, 255}},
	{name: "SPRINT_003", scene: "sprint", dtOrig: "2026:12:17 14:10:03", subSec: "400", shutter: "1/3200", shutterN: 1, shutterD: 3200, iso: 400, focal: 200, sharp: false, subjectDX: 64, subjectDY: 6, accent: color.RGBA{16, 185, 129, 255}},

	// Burst 3: Soccer shot blocked (3 frames, 140ms apart, 3s later). Ideal for Shift+Q reject-burst practice.
	{name: "SOCCER_001", scene: "soccer", dtOrig: "2026:12:17 14:10:06", subSec: "050", shutter: "1/2500", shutterN: 1, shutterD: 2500, iso: 640, focal: 170, sharp: false, subjectDX: -45, subjectDY: 22, accent: color.RGBA{56, 189, 248, 255}},
	{name: "SOCCER_002", scene: "soccer", dtOrig: "2026:12:17 14:10:06", subSec: "190", shutter: "1/2500", shutterN: 1, shutterD: 2500, iso: 640, focal: 170, sharp: false, subjectDX: 10, subjectDY: 14, accent: color.RGBA{56, 189, 248, 255}},
	{name: "SOCCER_003", scene: "soccer", dtOrig: "2026:12:17 14:10:06", subSec: "330", shutter: "1/2500", shutterN: 1, shutterD: 2500, iso: 640, focal: 170, sharp: false, subjectDX: 58, subjectDY: 28, accent: color.RGBA{56, 189, 248, 255}},
}

// EnsureSampleFolder generates a deterministic 3-burst sports tutorial dataset under baseDir/tutorial-sample.
func EnsureSampleFolder(baseDir string) (string, error) {
	dir := filepath.Join(filepath.Clean(baseDir), sampleFolderName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	// Fast check: if all expected files already exist, reuse immediately.
	allExist := true
	for _, sp := range sampleSpecs {
		if _, err := os.Stat(filepath.Join(dir, sp.name+".JPG")); err != nil {
			allExist = false
			break
		}
		if sp.pairARW {
			if _, err := os.Stat(filepath.Join(dir, sp.name+".ARW")); err != nil {
				allExist = false
				break
			}
		}
	}
	if allExist {
		return dir, nil
	}

	var wg sync.WaitGroup
	errCh := make(chan error, len(sampleSpecs))

	for _, sp := range sampleSpecs {
		wg.Add(1)
		go func(spec sampleSpec) {
			defer wg.Done()
			jpgBytes, err := renderSampleJPEG(spec)
			if err != nil {
				errCh <- err
				return
			}
			if err := os.WriteFile(filepath.Join(dir, spec.name+".JPG"), jpgBytes, 0o644); err != nil {
				errCh <- err
				return
			}
			if spec.pairARW {
				arwBytes := buildSampleTIFF(spec, jpgBytes)
				if err := os.WriteFile(filepath.Join(dir, spec.name+".ARW"), arwBytes, 0o644); err != nil {
					errCh <- err
					return
				}
			}
		}(sp)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			return "", err
		}
	}
	return dir, nil
}

func renderSampleJPEG(spec sampleSpec) ([]byte, error) {
	const w, h = 960, 640
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	// Draw atmospheric stadium gradient + court/track lines
	for y := 0; y < h; y++ {
		t := float64(y) / float64(h)
		bgR := uint8(16 + t*22)
		bgG := uint8(18 + t*24)
		bgB := uint8(24 + t*30)
		if y > 430 {
			// Court/field floor tint
			bgR = uint8(26 + (t-0.67)*40)
			bgG = uint8(28 + (t-0.67)*35)
			bgB = uint8(34 + (t-0.67)*25)
		}
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{bgR, bgG, bgB, 255})
		}
	}

	// Perspective grid / lane lines
	lineCol := color.RGBA{75, 85, 105, 255}
	for y := 430; y < h; y += 2 {
		img.SetRGBA(w/2, y, lineCol)
	}
	for x := 40; x < w-40; x++ {
		img.SetRGBA(x, 430, lineCol)
		img.SetRGBA(x, 431, lineCol)
	}

	// Moving athlete + focus target rings centered around (cx, cy)
	cx := w/2 + spec.subjectDX
	cy := h/2 - 30 + spec.subjectDY

	// Silhouette body + jersey highlight
	drawFilledCircle(img, cx, cy, 42, spec.accent)
	drawFilledRect(img, cx-26, cy+44, 52, 110, spec.accent)
	// Ball / baton accent
	drawFilledCircle(img, cx+54, cy-46, 20, color.RGBA{250, 204, 21, 255})

	// High-contrast AF focus chart inside the subject face/torso so 1:1 Z zoom shows sharp vs soft!
	ringColor := color.RGBA{255, 255, 255, 255}
	if spec.sharp {
		// Crisp 1px concentric AF rings + crosshairs
		for _, rad := range []int{10, 18, 26, 34} {
			drawCircleOutline(img, cx, cy, rad, 1, ringColor)
		}
		for d := -22; d <= 22; d++ {
			img.SetRGBA(cx+d, cy, color.RGBA{16, 185, 129, 255})
			img.SetRGBA(cx, cy+d, color.RGBA{16, 185, 129, 255})
		}
	} else {
		// Slightly blurred/soft double-edge rings so user immediately spots out-of-focus frame at 1:1
		softCol := color.RGBA{190, 195, 205, 255}
		for _, rad := range []int{12, 24, 34} {
			drawCircleOutline(img, cx-3, cy, rad, 3, softCol)
			drawCircleOutline(img, cx+3, cy, rad, 3, softCol)
		}
	}

	// Subtle horizontal motion blur only when not sharp
	if !spec.sharp {
		applyHorizontalSoften(img, cx-95, cy-85, cx+95, cy+165)
	}

	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 88}); err != nil {
		return nil, err
	}
	raw := jpgBuf.Bytes()
	tiff := buildSampleTIFF(spec, raw)
	app1 := append([]byte("Exif\x00\x00"), tiff...)

	var out bytes.Buffer
	out.Write([]byte{0xFF, 0xD8})
	out.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(app1)+2))
	out.Write(app1)
	out.Write(raw[2:])
	return out.Bytes(), nil
}

func drawFilledCircle(img *image.RGBA, cx, cy, r int, col color.RGBA) {
	b := img.Bounds()
	r2 := r * r
	for dy := -r; dy <= r; dy++ {
		y := cy + dy
		if y < b.Min.Y || y >= b.Max.Y {
			continue
		}
		for dx := -r; dx <= r; dx++ {
			x := cx + dx
			if x < b.Min.X || x >= b.Max.X {
				continue
			}
			if dx*dx+dy*dy <= r2 {
				img.SetRGBA(x, y, col)
			}
		}
	}
}

func drawCircleOutline(img *image.RGBA, cx, cy, r, thickness int, col color.RGBA) {
	b := img.Bounds()
	steps := r * 8
	if steps < 64 {
		steps = 64
	}
	for i := 0; i < steps; i++ {
		a := float64(i) * 2 * math.Pi / float64(steps)
		px := cx + int(math.Round(float64(r)*math.Cos(a)))
		py := cy + int(math.Round(float64(r)*math.Sin(a)))
		for ty := 0; ty < thickness; ty++ {
			for tx := 0; tx < thickness; tx++ {
				x, y := px+tx, py+ty
				if x >= b.Min.X && x < b.Max.X && y >= b.Min.Y && y < b.Max.Y {
					img.SetRGBA(x, y, col)
				}
			}
		}
	}
}

func drawFilledRect(img *image.RGBA, x0, y0, w, h int, col color.RGBA) {
	b := img.Bounds()
	for y := y0; y < y0+h; y++ {
		if y < b.Min.Y || y >= b.Max.Y {
			continue
		}
		for x := x0; x < x0+w; x++ {
			if x < b.Min.X || x >= b.Max.X {
				continue
			}
			img.SetRGBA(x, y, col)
		}
	}
}

func applyHorizontalSoften(img *image.RGBA, x0, y0, x1, y1 int) {
	b := img.Bounds()
	if x0 < b.Min.X+3 {
		x0 = b.Min.X + 3
	}
	if y0 < b.Min.Y {
		y0 = b.Min.Y
	}
	if x1 >= b.Max.X-3 {
		x1 = b.Max.X - 4
	}
	if y1 >= b.Max.Y {
		y1 = b.Max.Y - 1
	}
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			var sr, sg, sb int
			for k := -3; k <= 3; k++ {
				c := img.RGBAAt(x+k, y)
				sr += int(c.R)
				sg += int(c.G)
				sb += int(c.B)
			}
			img.SetRGBA(x, y, color.RGBA{uint8(sr / 7), uint8(sg / 7), uint8(sb / 7), 255})
		}
	}
}

func buildSampleTIFF(spec sampleSpec, previewJPEG []byte) []byte {
	var buf bytes.Buffer
	bo := binary.LittleEndian

	buf.WriteString("II")
	_ = binary.Write(&buf, bo, uint16(42))
	_ = binary.Write(&buf, bo, uint32(8))

	ifd0Start := buf.Len()
	const numIFD0 = 5
	buf.Write(make([]byte, 2+numIFD0*12+4))

	exifIFDOff := uint32(buf.Len())
	const numExif = 7
	buf.Write(make([]byte, 2+numExif*12+4))

	writeASCII := func(s string) (uint32, uint32) {
		raw := append([]byte(s), 0)
		off := uint32(buf.Len())
		buf.Write(raw)
		return off, uint32(len(raw))
	}
	writeRational := func(n, d uint32) uint32 {
		off := uint32(buf.Len())
		_ = binary.Write(&buf, bo, n)
		_ = binary.Write(&buf, bo, d)
		return off
	}

	makeOff, makeCnt := writeASCII("SONY")
	modelOff, modelCnt := writeASCII("ILCE-9M3")
	dtOff, dtCnt := writeASCII(spec.dtOrig)
	subOff, subCnt := writeASCII(spec.subSec)
	lensOff, lensCnt := writeASCII("FE 70-200mm F2.8 GM OSS II")
	expOff := writeRational(spec.shutterN, spec.shutterD)
	fnumOff := writeRational(28, 10)
	focalOff := writeRational(spec.focal, 1)

	previewOff := uint32(buf.Len())
	buf.Write(previewJPEG)
	previewLen := uint32(len(previewJPEG))

	raw := buf.Bytes()
	writeEntry := func(base, idx int, tag, typ uint16, cnt, val uint32) {
		p := base + 2 + idx*12
		bo.PutUint16(raw[p:p+2], tag)
		bo.PutUint16(raw[p+2:p+4], typ)
		bo.PutUint32(raw[p+4:p+8], cnt)
		bo.PutUint32(raw[p+8:p+12], val)
	}

	bo.PutUint16(raw[ifd0Start:ifd0Start+2], numIFD0)
	writeEntry(ifd0Start, 0, 0x010F, 2, makeCnt, makeOff)
	writeEntry(ifd0Start, 1, 0x0110, 2, modelCnt, modelOff)
	writeEntry(ifd0Start, 2, 0x0201, 4, 1, previewOff)
	writeEntry(ifd0Start, 3, 0x0202, 4, 1, previewLen)
	writeEntry(ifd0Start, 4, 0x8769, 4, 1, exifIFDOff)

	bo.PutUint16(raw[exifIFDOff:exifIFDOff+2], numExif)
	writeEntry(int(exifIFDOff), 0, 0x829A, 5, 1, expOff)
	writeEntry(int(exifIFDOff), 1, 0x829D, 5, 1, fnumOff)
	writeEntry(int(exifIFDOff), 2, 0x8827, 3, 1, uint32(spec.iso))
	writeEntry(int(exifIFDOff), 3, 0x9003, 2, dtCnt, dtOff)
	writeEntry(int(exifIFDOff), 4, 0x920A, 5, 1, focalOff)
	if subCnt <= 4 {
		var packed [4]byte
		copy(packed[:], append([]byte(spec.subSec), 0))
		writeEntry(int(exifIFDOff), 5, 0x9291, 2, subCnt, bo.Uint32(packed[:]))
	} else {
		writeEntry(int(exifIFDOff), 5, 0x9291, 2, subCnt, subOff)
	}
	writeEntry(int(exifIFDOff), 6, 0xA434, 2, lensCnt, lensOff)

	return raw
}
