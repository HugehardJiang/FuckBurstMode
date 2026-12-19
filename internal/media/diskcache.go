package media

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DiskThumbCache stores pre-generated ~420px JPEG thumbnails in the app's local config directory
// so reopening a folder serves thumbnails with zero CPU decoding. Source photo folders are never touched.
type DiskThumbCache struct {
	dir    string
	writes chan diskWriteJob
	closed bool
}

type diskWriteJob struct {
	path string
	data []byte
}

// NewDiskThumbCache initializes a local thumbnail cache directory with an async background writer.
func NewDiskThumbCache(dir string) *DiskThumbCache {
	clean := filepath.Clean(dir)
	if clean == "" || clean == "." {
		return nil
	}
	if err := os.MkdirAll(clean, 0o755); err != nil {
		return nil
	}
	dc := &DiskThumbCache{
		dir:    clean,
		writes: make(chan diskWriteJob, 128),
	}
	go dc.writerLoop()
	return dc
}

func (d *DiskThumbCache) keyPath(photoID string, modTimeMs int64) string {
	// Sanitize photoID for filesystem safety.
	safe := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, photoID)
	return filepath.Join(d.dir, fmt.Sprintf("%s_%d.jpg", safe, modTimeMs))
}

// Get reads a cached thumbnail JPEG from disk if present.
func (d *DiskThumbCache) Get(photoID string, modTimeMs int64) ([]byte, bool) {
	if d == nil || photoID == "" {
		return nil, false
	}
	data, err := os.ReadFile(d.keyPath(photoID, modTimeMs))
	if err != nil || !looksLikeJPEG(data) {
		return nil, false
	}
	return data, true
}

// PutAsync enqueues a thumbnail JPEG for non-blocking background persistence.
func (d *DiskThumbCache) PutAsync(photoID string, modTimeMs int64, data []byte) {
	if d == nil || photoID == "" || len(data) == 0 || d.closed {
		return
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	select {
	case d.writes <- diskWriteJob{path: d.keyPath(photoID, modTimeMs), data: cp}:
	default:
		// Drop write when disk queue is saturated; memory LRU still serves it.
	}
}

func (d *DiskThumbCache) writerLoop() {
	for job := range d.writes {
		tmp := job.path + ".tmp"
		if err := os.WriteFile(tmp, job.data, 0o644); err == nil {
			_ = os.Rename(tmp, job.path)
		} else {
			_ = os.Remove(tmp)
		}
	}
}

// Close flushes pending writes and stops the background writer goroutine.
func (d *DiskThumbCache) Close() {
	if d == nil || d.closed {
		return
	}
	d.closed = true
	close(d.writes)
}
