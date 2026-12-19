package scanner

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"fuckburstmode/internal/rawparse"
)

// QuickScan performs a single non-recursive ReadDir pass over dir,
// pairing RAW and JPG files sharing the same case-insensitive filename stem.
func QuickScan(dir string) ([]LogicalPhoto, error) {
	cleanDir := filepath.Clean(dir)
	entries, err := os.ReadDir(cleanDir)
	if err != nil {
		return nil, err
	}

	byStem := make(map[string]*LogicalPhoto)
	order := make([]string, 0, len(entries))

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		ext := filepath.Ext(name)
		if !rawparse.IsSupportedExt(ext) {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			continue
		}

		stem := strings.TrimSuffix(name, ext)
		key := strings.ToLower(stem)
		fullPath := filepath.Join(cleanDir, name)
		fmt := rawparse.DetectFormat(fullPath)
		modMs := info.ModTime().UnixMilli()

		lp, exists := byStem[key]
		if !exists {
			lp = &LogicalPhoto{
				ID:       stablePhotoID(cleanDir, key),
				BaseName: stem,
				Dir:      cleanDir,
			}
			byStem[key] = lp
			order = append(order, key)
		}

		if rawparse.IsRawFormat(fmt) {
			if !lp.HasRaw {
				lp.HasRaw = true
				lp.RawPath = fullPath
				lp.RawFormat = fmt
				lp.RawSize = info.Size()
				lp.BaseName = stem
				lp.ModTimeMs = modMs
			}
		} else if fmt == rawparse.FormatJPG {
			if !lp.HasJpg {
				lp.HasJpg = true
				lp.JpgPath = fullPath
				lp.JpgSize = info.Size()
				if lp.ModTimeMs == 0 {
					lp.ModTimeMs = modMs
				}
			}
		}
	}

	photos := make([]LogicalPhoto, 0, len(order))
	for _, key := range order {
		photos = append(photos, *byStem[key])
	}

	sort.SliceStable(photos, func(i, j int) bool {
		li := strings.ToLower(photos[i].BaseName)
		lj := strings.ToLower(photos[j].BaseName)
		if li != lj {
			return li < lj
		}
		return photos[i].BaseName < photos[j].BaseName
	})

	return photos, nil
}

// EnrichMetadata concurrently inspects EXIF metadata and preview offsets for all photos,
// returning a new slice stably sorted by (EffectiveTimestampMs(), BaseName).
func EnrichMetadata(ctx context.Context, photos []LogicalPhoto, onProgress func(done, total int)) []LogicalPhoto {
	out := make([]LogicalPhoto, len(photos))
	copy(out, photos)
	total := len(out)
	if total == 0 {
		return out
	}

	workers := runtime.NumCPU()
	if workers < 1 {
		workers = 1
	}
	if workers > total {
		workers = total
	}

	var nextIdx atomic.Int64
	var doneCount atomic.Int64
	var progressMu sync.Mutex
	var wg sync.WaitGroup

	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				idx := int(nextIdx.Add(1) - 1)
				if idx >= total {
					return
				}

				target := out[idx].PreviewSourcePath()
				if target != "" {
					if meta, err := rawparse.Inspect(target); err == nil {
						out[idx].Meta = meta
						out[idx].MetaLoaded = true
					}
				}

				done := int(doneCount.Add(1))
				if onProgress != nil {
					progressMu.Lock()
					onProgress(done, total)
					progressMu.Unlock()
				}
			}
		}()
	}

	wg.Wait()

	sort.SliceStable(out, func(i, j int) bool {
		ti := out[i].EffectiveTimestampMs()
		tj := out[j].EffectiveTimestampMs()
		if ti != tj {
			return ti < tj
		}
		li := strings.ToLower(out[i].BaseName)
		lj := strings.ToLower(out[j].BaseName)
		if li != lj {
			return li < lj
		}
		return out[i].BaseName < out[j].BaseName
	})

	return out
}

func stablePhotoID(dir, lowerStem string) string {
	h := sha1.New()
	h.Write([]byte(dir))
	h.Write([]byte{0})
	h.Write([]byte(lowerStem))
	return hex.EncodeToString(h.Sum(nil))
}
