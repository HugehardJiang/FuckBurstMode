package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func BenchmarkResizeJPEGToThumb(b *testing.B) {
	// Realistic 2400x1600 JPEG preview (~200-400KB) downscaled to 420px thumb
	img := image.NewRGBA(image.Rect(0, 0, 2400, 1600))
	for y := 0; y < 1600; y += 2 {
		for x := 0; x < 2400; x += 2 {
			c := color.RGBA{
				R: uint8((x * 255) / 2400),
				G: uint8((y * 255) / 1600),
				B: uint8(((x + y) * 255) / 4000),
				A: 255,
			}
			img.SetRGBA(x, y, c)
			img.SetRGBA(x+1, y, c)
			img.SetRGBA(x, y+1, c)
			img.SetRGBA(x+1, y+1, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		b.Fatal(err)
	}
	src := buf.Bytes()

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := resizeJPEGToThumb(src, thumbMaxDimension, thumbJPEGQuality); err != nil {
			b.Fatal(err)
		}
	}
}
