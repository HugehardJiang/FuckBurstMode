package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"

	"fuckburstmode/internal/rawparse"
	"fuckburstmode/internal/scanner"
)

const (
	previewRoutePrefix = "/media/preview/"
	thumbRoutePrefix   = "/media/thumb/"

	minEmbeddedThumbBytes = 8 * 1024
	maxEmbeddedThumbBytes = 450 * 1024
	thumbMaxDimension     = 420
	thumbJPEGQuality      = 80
)

type inflightCall struct {
	done        chan struct{}
	data        []byte
	orientation int
	err         error
}

// Handler serves decoded/extracted JPEG previews and thumbnails over HTTP with LRU caching.
type Handler struct {
	cache       *LRUCache
	mu          sync.RWMutex
	photos      map[string]scanner.LogicalPhoto
	flightMu    sync.Mutex
	inflight    map[string]*inflightCall
	inspectFn   func(path string) (rawparse.PhotoMeta, error)
	readRangeFn func(path string, offset, length int64) ([]byte, error)
}

// NewHandler creates a Handler backed by cache (defaults to a 512MB LRUCache if nil).
func NewHandler(cache *LRUCache) *Handler {
	if cache == nil {
		cache = NewLRUCache(DefaultCacheBytes)
	}
	return &Handler{
		cache:       cache,
		photos:      make(map[string]scanner.LogicalPhoto),
		inflight:    make(map[string]*inflightCall),
		inspectFn:   rawparse.Inspect,
		readRangeFn: rawparse.ReadRange,
	}
}

// SetPhotos replaces the active photo index served by the handler.
func (h *Handler) SetPhotos(photos []scanner.LogicalPhoto) {
	next := make(map[string]scanner.LogicalPhoto, len(photos))
	for _, p := range photos {
		if p.ID != "" {
			next[p.ID] = p
		}
	}
	h.mu.Lock()
	h.photos = next
	h.mu.Unlock()
}

// UpdatePhoto inserts or updates a single photo entry (e.g. after lazy metadata inspection).
func (h *Handler) UpdatePhoto(p scanner.LogicalPhoto) {
	if p.ID == "" {
		return
	}
	h.mu.Lock()
	h.photos[p.ID] = p
	h.mu.Unlock()
}

// ServeHTTP handles /media/preview/{id} and /media/thumb/{id} requests.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var (
		id      string
		isThumb bool
	)
	switch {
	case strings.HasPrefix(r.URL.Path, previewRoutePrefix):
		id = strings.TrimPrefix(r.URL.Path, previewRoutePrefix)
	case strings.HasPrefix(r.URL.Path, thumbRoutePrefix):
		id = strings.TrimPrefix(r.URL.Path, thumbRoutePrefix)
		isThumb = true
	default:
		http.NotFound(w, r)
		return
	}

	if id == "" || strings.Contains(id, "/") {
		http.NotFound(w, r)
		return
	}
	if unescaped, err := url.PathUnescape(id); err == nil {
		id = unescaped
	}

	var (
		data        []byte
		orientation int
		err         error
	)
	if isThumb {
		data, orientation, err = h.loadThumb(id)
	} else {
		data, orientation, err = h.loadPreview(id)
	}

	if err != nil {
		if errors.Is(err, errPhotoNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if orientation <= 0 {
		orientation = 1
	}

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Photo-Orientation", strconv.Itoa(orientation))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write(data)
	}
}

// WarmPreview ensures the preview for photo id is populated in the cache.
func (h *Handler) WarmPreview(id string) error {
	_, _, err := h.loadPreview(id)
	return err
}

// WarmThumb ensures the thumbnail for photo id is populated in the cache.
func (h *Handler) WarmThumb(id string) error {
	_, _, err := h.loadThumb(id)
	return err
}

var errPhotoNotFound = errors.New("media: photo not found")

func (h *Handler) getPhoto(id string) (scanner.LogicalPhoto, bool) {
	h.mu.RLock()
	p, ok := h.photos[id]
	h.mu.RUnlock()
	return p, ok
}

func (h *Handler) doSingleflight(key string, fn func() ([]byte, int, error)) ([]byte, int, error) {
	h.flightMu.Lock()
	if call, ok := h.inflight[key]; ok {
		h.flightMu.Unlock()
		<-call.done
		return call.data, call.orientation, call.err
	}
	call := &inflightCall{done: make(chan struct{})}
	h.inflight[key] = call
	h.flightMu.Unlock()

	call.data, call.orientation, call.err = fn()

	h.flightMu.Lock()
	delete(h.inflight, key)
	close(call.done)
	h.flightMu.Unlock()

	return call.data, call.orientation, call.err
}

func (h *Handler) loadPreview(id string) ([]byte, int, error) {
	p, ok := h.getPhoto(id)
	if !ok {
		return nil, 1, errPhotoNotFound
	}

	cacheKey := "preview:" + id
	if data, hit := h.cache.Get(cacheKey); hit {
		return data, effectiveOrientation(p), nil
	}

	return h.doSingleflight(cacheKey, func() ([]byte, int, error) {
		if data, hit := h.cache.Get(cacheKey); hit {
			return data, effectiveOrientation(p), nil
		}

		cur, ok := h.getPhoto(id)
		if !ok {
			return nil, 1, errPhotoNotFound
		}

		var data []byte
		var err error
		if cur.HasJpg && cur.JpgPath != "" {
			data, err = os.ReadFile(cur.JpgPath)
		} else {
			cur, err = h.ensureRawMeta(cur)
			if err == nil {
				if cur.Meta.Preview.Length <= 0 {
					err = fmt.Errorf("media: no embedded preview available for %s", id)
				} else {
					data, err = h.readRangeFn(cur.RawPath, cur.Meta.Preview.Offset, cur.Meta.Preview.Length)
				}
			}
		}
		if err != nil {
			return nil, 1, err
		}

		h.cache.Put(cacheKey, data)
		return data, effectiveOrientation(cur), nil
	})
}

func (h *Handler) loadThumb(id string) ([]byte, int, error) {
	p, ok := h.getPhoto(id)
	if !ok {
		return nil, 1, errPhotoNotFound
	}

	cacheKey := "thumb:" + id
	if data, hit := h.cache.Get(cacheKey); hit {
		return data, effectiveOrientation(p), nil
	}

	return h.doSingleflight(cacheKey, func() ([]byte, int, error) {
		if data, hit := h.cache.Get(cacheKey); hit {
			return data, effectiveOrientation(p), nil
		}

		cur, ok := h.getPhoto(id)
		if !ok {
			return nil, 1, errPhotoNotFound
		}

		// Lazily inspect RAW if metadata has not been loaded yet so embedded thumb offsets are available.
		if !cur.HasJpg && (!cur.MetaLoaded || (cur.Meta.Thumb.Length == 0 && cur.Meta.Preview.Length == 0)) {
			if updated, err := h.ensureRawMeta(cur); err == nil {
				cur = updated
			}
		}

		if thumbData, ok := h.tryEmbeddedThumb(cur); ok {
			h.cache.Put(cacheKey, thumbData)
			return thumbData, effectiveOrientation(cur), nil
		}

		previewBytes, orientation, err := h.loadPreview(id)
		if err != nil {
			return nil, 1, err
		}

		thumbData, err := resizeJPEGToThumb(previewBytes, thumbMaxDimension, thumbJPEGQuality)
		if err != nil {
			return nil, 1, err
		}

		h.cache.Put(cacheKey, thumbData)
		return thumbData, orientation, nil
	})
}

func (h *Handler) ensureRawMeta(p scanner.LogicalPhoto) (scanner.LogicalPhoto, error) {
	if p.RawPath == "" {
		return p, fmt.Errorf("media: missing RAW path for %s", p.ID)
	}
	if p.MetaLoaded && p.Meta.Preview.Length > 0 {
		return p, nil
	}
	meta, err := h.inspectFn(p.RawPath)
	if err != nil {
		return p, err
	}
	p.Meta = meta
	p.MetaLoaded = true
	h.UpdatePhoto(p)
	return p, nil
}

func (h *Handler) tryEmbeddedThumb(p scanner.LogicalPhoto) ([]byte, bool) {
	loc := p.Meta.Thumb
	if loc.Length < minEmbeddedThumbBytes || loc.Length > maxEmbeddedThumbBytes {
		return nil, false
	}
	srcPath := p.RawPath
	if !p.HasRaw || srcPath == "" {
		srcPath = p.JpgPath
	}
	if srcPath == "" {
		return nil, false
	}
	data, err := h.readRangeFn(srcPath, loc.Offset, loc.Length)
	if err != nil || !looksLikeJPEG(data) {
		return nil, false
	}
	return data, true
}

func effectiveOrientation(p scanner.LogicalPhoto) int {
	if p.Meta.Orientation > 0 {
		return p.Meta.Orientation
	}
	return 1
}

func looksLikeJPEG(data []byte) bool {
	return len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF
}

// resizeJPEGToThumb decodes srcJPEG and downscales it proportionally so its longest edge is maxDim.
func resizeJPEGToThumb(srcJPEG []byte, maxDim, quality int) ([]byte, error) {
	img, err := jpeg.Decode(bytes.NewReader(srcJPEG))
	if err != nil {
		return nil, err
	}

	b := img.Bounds()
	srcW := b.Dx()
	srcH := b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, errors.New("media: decoded image has empty bounds")
	}

	if srcW <= maxDim && srcH <= maxDim && len(srcJPEG) <= maxEmbeddedThumbBytes {
		return srcJPEG, nil
	}

	dstW, dstH := fitDimensions(srcW, srcH, maxDim)
	dst := resizeBilinear(img, dstW, dstH)

	var out bytes.Buffer
	out.Grow(32 * 1024)
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func fitDimensions(w, h, maxDim int) (int, int) {
	if w <= maxDim && h <= maxDim {
		return w, h
	}
	if w >= h {
		dstW := maxDim
		dstH := int(float64(h) * float64(maxDim) / float64(w))
		if dstH < 1 {
			dstH = 1
		}
		return dstW, dstH
	}
	dstH := maxDim
	dstW := int(float64(w) * float64(maxDim) / float64(h))
	if dstW < 1 {
		dstW = 1
	}
	return dstW, dstH
}

func resizeBilinear(src image.Image, dstW, dstH int) *image.RGBA {
	b := src.Bounds()
	srcW := b.Dx()
	srcH := b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))

	if ycbcr, ok := src.(*image.YCbCr); ok {
		resizeYCbCrBilinear(ycbcr, dst, b.Min.X, b.Min.Y, srcW, srcH, dstW, dstH)
		return dst
	}

	xRatio := float64(srcW) / float64(dstW)
	yRatio := float64(srcH) / float64(dstH)

	for dy := 0; dy < dstH; dy++ {
		sy := (float64(dy)+0.5)*yRatio - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		y1 := y0 + 1
		if y1 >= srcH {
			y1 = srcH - 1
		}
		fy := sy - float64(y0)
		wy0 := 1.0 - fy
		wy1 := fy

		rowOffset := dy * dst.Stride
		for dx := 0; dx < dstW; dx++ {
			sx := (float64(dx)+0.5)*xRatio - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(sx)
			x1 := x0 + 1
			if x1 >= srcW {
				x1 = srcW - 1
			}
			fx := sx - float64(x0)
			wx0 := 1.0 - fx
			wx1 := fx

			c00 := color.RGBAModel.Convert(src.At(b.Min.X+x0, b.Min.Y+y0)).(color.RGBA)
			c10 := color.RGBAModel.Convert(src.At(b.Min.X+x1, b.Min.Y+y0)).(color.RGBA)
			c01 := color.RGBAModel.Convert(src.At(b.Min.X+x0, b.Min.Y+y1)).(color.RGBA)
			c11 := color.RGBAModel.Convert(src.At(b.Min.X+x1, b.Min.Y+y1)).(color.RGBA)

			w00 := wx0 * wy0
			w10 := wx1 * wy0
			w01 := wx0 * wy1
			w11 := wx1 * wy1

			off := rowOffset + dx*4
			dst.Pix[off+0] = clampUint8(float64(c00.R)*w00 + float64(c10.R)*w10 + float64(c01.R)*w01 + float64(c11.R)*w11)
			dst.Pix[off+1] = clampUint8(float64(c00.G)*w00 + float64(c10.G)*w10 + float64(c01.G)*w01 + float64(c11.G)*w11)
			dst.Pix[off+2] = clampUint8(float64(c00.B)*w00 + float64(c10.B)*w10 + float64(c01.B)*w01 + float64(c11.B)*w11)
			dst.Pix[off+3] = 255
		}
	}
	return dst
}

func resizeYCbCrBilinear(src *image.YCbCr, dst *image.RGBA, minX, minY, srcW, srcH, dstW, dstH int) {
	xRatio := float64(srcW) / float64(dstW)
	yRatio := float64(srcH) / float64(dstH)

	for dy := 0; dy < dstH; dy++ {
		sy := (float64(dy)+0.5)*yRatio - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		y1 := y0 + 1
		if y1 >= srcH {
			y1 = srcH - 1
		}
		fy := sy - float64(y0)
		wy0 := 1.0 - fy
		wy1 := fy

		py0 := minY + y0
		py1 := minY + y1
		rowOffset := dy * dst.Stride

		for dx := 0; dx < dstW; dx++ {
			sx := (float64(dx)+0.5)*xRatio - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(sx)
			x1 := x0 + 1
			if x1 >= srcW {
				x1 = srcW - 1
			}
			fx := sx - float64(x0)
			wx0 := 1.0 - fx
			wx1 := fx

			px0 := minX + x0
			px1 := minX + x1

			r00, g00, b00 := ycbcrPixelRGB(src, px0, py0)
			r10, g10, b10 := ycbcrPixelRGB(src, px1, py0)
			r01, g01, b01 := ycbcrPixelRGB(src, px0, py1)
			r11, g11, b11 := ycbcrPixelRGB(src, px1, py1)

			w00 := wx0 * wy0
			w10 := wx1 * wy0
			w01 := wx0 * wy1
			w11 := wx1 * wy1

			off := rowOffset + dx*4
			dst.Pix[off+0] = clampUint8(r00*w00 + r10*w10 + r01*w01 + r11*w11)
			dst.Pix[off+1] = clampUint8(g00*w00 + g10*w10 + g01*w01 + g11*w11)
			dst.Pix[off+2] = clampUint8(b00*w00 + b10*w10 + b01*w01 + b11*w11)
			dst.Pix[off+3] = 255
		}
	}
}

func ycbcrPixelRGB(src *image.YCbCr, x, y int) (float64, float64, float64) {
	yi := src.YOffset(x, y)
	ci := src.COffset(x, y)
	r, g, b := color.YCbCrToRGB(src.Y[yi], src.Cb[ci], src.Cr[ci])
	return float64(r), float64(g), float64(b)
}

func clampUint8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}
