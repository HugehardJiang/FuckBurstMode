package media

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"fuckburstmode/internal/rawparse"
	"fuckburstmode/internal/scanner"
)

func createTestJPEGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / maxInt(1, w-1)),
				G: uint8((y * 255) / maxInt(1, h-1)),
				B: 128,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func TestLRUCacheEvictionAndStats(t *testing.T) {
	cache := NewLRUCache(10)

	cache.Put("a", []byte("1234")) // used = 4
	cache.Put("b", []byte("5678")) // used = 8
	if _, ok := cache.Get("a"); !ok {
		t.Fatalf("expected hit for a")
	}

	// Inserting c (5 bytes) must evict LRU ("b"), keeping "a" and "c" (9 bytes).
	cache.Put("c", []byte("90123"))

	if _, ok := cache.Get("b"); ok {
		t.Fatalf("expected b to be evicted")
	}
	if got, ok := cache.Get("a"); !ok || string(got) != "1234" {
		t.Fatalf("expected a to remain, got %q (%v)", got, ok)
	}
	if got, ok := cache.Get("c"); !ok || string(got) != "90123" {
		t.Fatalf("expected c to remain, got %q (%v)", got, ok)
	}

	// Oversized entry (> maxBytes) must be ignored without corrupting cache.
	cache.Put("huge", make([]byte, 20))
	if _, ok := cache.Get("huge"); ok {
		t.Fatalf("oversized entry should not be cached")
	}

	stats := cache.Stats()
	if stats.Entries != 2 || stats.UsedBytes != 9 || stats.Evictions != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	cache.Clear()
	stats = cache.Stats()
	if stats.Entries != 0 || stats.UsedBytes != 0 {
		t.Fatalf("expected empty cache after Clear, got %+v", stats)
	}
}

func TestHandlerServesValidPreviewAndResizedThumb(t *testing.T) {
	dir := t.TempDir()
	jpgPath := filepath.Join(dir, "IMG_100.JPG")
	largeJPEG := createTestJPEGBytes(t, 1200, 800)
	if err := os.WriteFile(jpgPath, largeJPEG, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	cache := NewLRUCache(16 * 1024 * 1024)
	h := NewHandler(cache)
	h.SetPhotos([]scanner.LogicalPhoto{
		{
			ID:      "p1",
			Dir:     dir,
			HasJpg:  true,
			JpgPath: jpgPath,
			Meta: rawparse.PhotoMeta{
				Orientation: 6,
			},
			MetaLoaded: true,
		},
	})

	// Request preview.
	req := httptest.NewRequest(http.MethodGet, "/media/preview/p1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("preview status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("Content-Type = %q, want image/jpeg", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "private, max-age=3600" {
		t.Fatalf("Cache-Control = %q", cc)
	}
	if ori := rec.Header().Get("X-Photo-Orientation"); ori != "6" {
		t.Fatalf("X-Photo-Orientation = %q, want 6", ori)
	}
	if !bytes.Equal(rec.Body.Bytes(), largeJPEG) {
		t.Fatalf("preview body does not match source JPEG")
	}

	// Request thumb (should downscale 1200x800 to 420x280 JPEG).
	tReq := httptest.NewRequest(http.MethodGet, "/media/thumb/p1", nil)
	tRec := httptest.NewRecorder()
	h.ServeHTTP(tRec, tReq)

	if tRec.Code != http.StatusOK {
		t.Fatalf("thumb status = %d, want 200 (%s)", tRec.Code, tRec.Body.String())
	}
	thumbImg, err := jpeg.Decode(bytes.NewReader(tRec.Body.Bytes()))
	if err != nil {
		t.Fatalf("thumb response is not valid JPEG: %v", err)
	}
	tb := thumbImg.Bounds()
	if tb.Dx() != 420 || tb.Dy() != 280 {
		t.Fatalf("thumb dimensions = %dx%d, want 420x280", tb.Dx(), tb.Dy())
	}

	// Second preview request should hit cache.
	prevHits := cache.Stats().Hits
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/media/preview/p1", nil))
	if rec2.Code != http.StatusOK || cache.Stats().Hits <= prevHits {
		t.Fatalf("expected cache hit on second preview request")
	}

	// Unknown ID returns 404.
	notFoundRec := httptest.NewRecorder()
	h.ServeHTTP(notFoundRec, httptest.NewRequest(http.MethodGet, "/media/preview/missing", nil))
	if notFoundRec.Code != http.StatusNotFound {
		t.Fatalf("missing ID status = %d, want 404", notFoundRec.Code)
	}
}

func TestHandlerLazyRawInspectAndEmbeddedThumb(t *testing.T) {
	dir := t.TempDir()
	rawPath := filepath.Join(dir, "IMG_200.ARW")

	embeddedPreview := createTestJPEGBytes(t, 600, 400)
	// Build a valid ~10KB embedded thumb (>= 8KB threshold).
	embeddedThumb := createTestJPEGBytes(t, 320, 240)
	if len(embeddedThumb) < minEmbeddedThumbBytes {
		embeddedThumb = append(embeddedThumb, bytes.Repeat([]byte{0x00}, minEmbeddedThumbBytes-len(embeddedThumb)+64)...)
	}

	// Assemble synthetic RAW container: [thumb][preview]
	var container bytes.Buffer
	thumbOffset := int64(0)
	container.Write(embeddedThumb)
	previewOffset := int64(container.Len())
	container.Write(embeddedPreview)
	if err := os.WriteFile(rawPath, container.Bytes(), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	var inspectCalls atomic.Int32
	cache := NewLRUCache(16 * 1024 * 1024)
	h := NewHandler(cache)
	h.inspectFn = func(path string) (rawparse.PhotoMeta, error) {
		inspectCalls.Add(1)
		return rawparse.PhotoMeta{
			Format:      rawparse.FormatARW,
			Orientation: 8,
			Preview: rawparse.PreviewLoc{
				Offset: previewOffset,
				Length: int64(len(embeddedPreview)),
			},
			Thumb: rawparse.PreviewLoc{
				Offset: thumbOffset,
				Length: int64(len(embeddedThumb)),
			},
		}, nil
	}
	h.readRangeFn = func(path string, offset, length int64) ([]byte, error) {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		buf := make([]byte, length)
		n, err := f.ReadAt(buf, offset)
		return buf[:n], err
	}

	h.SetPhotos([]scanner.LogicalPhoto{
		{
			ID:         "raw1",
			Dir:        dir,
			HasRaw:     true,
			RawPath:    rawPath,
			MetaLoaded: false,
		},
	})

	// First preview triggers lazy Inspect once.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/media/preview/raw1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("raw preview status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Photo-Orientation") != "8" {
		t.Fatalf("X-Photo-Orientation = %q, want 8", rec.Header().Get("X-Photo-Orientation"))
	}
	if !bytes.Equal(rec.Body.Bytes(), embeddedPreview) {
		t.Fatalf("extracted RAW preview mismatch")
	}
	if inspectCalls.Load() != 1 {
		t.Fatalf("inspectCalls = %d, want 1", inspectCalls.Load())
	}

	// Thumb request uses embedded thumb (8KB..450KB) without re-inspecting.
	tRec := httptest.NewRecorder()
	h.ServeHTTP(tRec, httptest.NewRequest(http.MethodGet, "/media/thumb/raw1", nil))
	if tRec.Code != http.StatusOK {
		t.Fatalf("raw thumb status = %d, want 200", tRec.Code)
	}
	if !bytes.Equal(tRec.Body.Bytes(), embeddedThumb) {
		t.Fatalf("expected embedded thumb bytes directly")
	}
	if inspectCalls.Load() != 1 {
		t.Fatalf("expected no additional inspect calls, got %d", inspectCalls.Load())
	}
}

func TestPrefetcherWarmsWindowAndCancelsStaleWork(t *testing.T) {
	dir := t.TempDir()
	jpgBytes := createTestJPEGBytes(t, 200, 150)

	photos := make([]scanner.LogicalPhoto, 25)
	for i := range photos {
		p := filepath.Join(dir, fmt.Sprintf("IMG_%03d.JPG", i))
		if err := os.WriteFile(p, jpgBytes, 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		photos[i] = scanner.LogicalPhoto{
			ID:         fmt.Sprintf("p%d", i),
			Dir:        dir,
			HasJpg:     true,
			JpgPath:    p,
			MetaLoaded: true,
		}
	}

	cache := NewLRUCache(32 * 1024 * 1024)
	h := NewHandler(cache)
	h.SetPhotos(photos)

	pf := NewPrefetcher(h, 4)
	defer pf.Close()
	pf.SetPhotos(photos)

	// Rapidly jump active index from 2 to 10; stale generation should be cancelled cleanly.
	pf.SetActive(2)
	pf.SetActive(10)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := cache.Get("preview:p10"); ok {
			if _, ok2 := cache.Get("preview:p24"); ok2 {
				if _, ok3 := cache.Get("thumb:p10"); ok3 {
					break
				}
			}
		}
		time.Sleep(15 * time.Millisecond)
	}

	for idx := 6; idx <= 24; idx++ {
		key := fmt.Sprintf("preview:p%d", idx)
		if _, ok := cache.Get(key); !ok {
			t.Fatalf("expected %s to be prefetched around active index 10", key)
		}
	}
}
