package media

import (
	"runtime"
	"sync"
	"sync/atomic"

	"fuckburstmode/internal/scanner"
)

const (
	prefetchPreviewNear  = 4
	prefetchPreviewFar   = 18
	prefetchThumbNear    = 16
	prefetchThumbFar     = 48
	defaultPreviewQueue  = 64
	defaultThumbQueue    = 128
)

type prefetchKind uint8

const (
	prefetchPreview prefetchKind = iota
	prefetchThumb
)

type prefetchJob struct {
	gen  uint64
	id   string
	kind prefetchKind
}

// Prefetcher warms previews and thumbs around the active index with directional bias
// and dual priority queues so preview warming is never stalled by thumbnail generation.
type Prefetcher struct {
	handler     *Handler
	gen         atomic.Uint64
	mu          sync.Mutex
	source      PhotoSource
	photos      []scanner.LogicalPhoto
	previewJobs chan prefetchJob
	thumbJobs   chan prefetchJob
	stopCh      chan struct{}
	wg          sync.WaitGroup
	closed      atomic.Bool
}

// SetPhotoSource binds a zero-copy shared photo source and cancels stale queued work.
func (p *Prefetcher) SetPhotoSource(src PhotoSource) {
	p.mu.Lock()
	p.source = src
	p.photos = nil
	p.mu.Unlock()

	p.gen.Add(1)
	p.drainQueues()
}

// NewPrefetcher starts workers goroutines (defaults to clamp(NumCPU, 4, 8) if workers <= 0).
func NewPrefetcher(handler *Handler, workers int) *Prefetcher {
	if workers <= 0 {
		workers = runtime.NumCPU()
		if workers < 4 {
			workers = 4
		}
		if workers > 8 {
			workers = 8
		}
	}
	p := &Prefetcher{
		handler:     handler,
		previewJobs: make(chan prefetchJob, defaultPreviewQueue),
		thumbJobs:   make(chan prefetchJob, defaultThumbQueue),
		stopCh:      make(chan struct{}),
	}
	for i := 0; i < workers; i++ {
		p.wg.Add(1)
		go p.worker()
	}
	return p
}

// SetPhotos updates the ordered list of photos and cancels any stale queued work.
func (p *Prefetcher) SetPhotos(photos []scanner.LogicalPhoto) {
	cp := make([]scanner.LogicalPhoto, len(photos))
	copy(cp, photos)

	p.mu.Lock()
	p.photos = cp
	p.mu.Unlock()

	p.gen.Add(1)
	p.drainQueues()
}

// SetActive cancels prior stale work and queues forward-biased jobs around index.
func (p *Prefetcher) SetActive(index int) {
	p.SetActiveWithDirection(index, 1)
}

// SetActiveWithDirection cancels stale work and biases prefetching along direction (+1 or -1).
func (p *Prefetcher) SetActiveWithDirection(index int, direction int) {
	if p.closed.Load() {
		return
	}

	p.mu.Lock()
	src := p.source
	photos := p.photos
	p.mu.Unlock()

	var count int
	var idAt func(int) string
	if src != nil {
		count = src.PhotoCount()
		idAt = func(i int) string {
			lp, ok := src.GetPhotoByIndex(i)
			if !ok {
				return ""
			}
			return lp.ID
		}
	} else {
		count = len(photos)
		idAt = func(i int) string { return photos[i].ID }
	}

	if count == 0 || index < 0 || index >= count {
		return
	}

	gen := p.gen.Add(1)
	p.drainQueues()

	previews, thumbs := buildDirectionalPlan(count, idAt, index, direction, gen)
	for _, job := range previews {
		if p.gen.Load() != gen || p.closed.Load() {
			return
		}
		select {
		case p.previewJobs <- job:
		default:
			break
		}
	}
	for _, job := range thumbs {
		if p.gen.Load() != gen || p.closed.Load() {
			return
		}
		select {
		case p.thumbJobs <- job:
		default:
			return
		}
	}
}

// Close shuts down the prefetch worker pool and waits for active workers to exit.
func (p *Prefetcher) Close() {
	if p.closed.Swap(true) {
		return
	}
	p.gen.Add(1)
	close(p.stopCh)
	p.wg.Wait()
}

func (p *Prefetcher) drainQueues() {
	for {
		select {
		case <-p.previewJobs:
		default:
			goto drainThumbs
		}
	}
drainThumbs:
	for {
		select {
		case <-p.thumbJobs:
		default:
			return
		}
	}
}

func (p *Prefetcher) worker() {
	defer p.wg.Done()
	for {
		// Always prioritize high-priority previewJobs before touching thumbJobs.
		select {
		case <-p.stopCh:
			return
		case job := <-p.previewJobs:
			if job.gen == p.gen.Load() {
				_ = p.handler.WarmPreview(job.id)
			}
			continue
		default:
		}

		select {
		case <-p.stopCh:
			return
		case job := <-p.previewJobs:
			if job.gen == p.gen.Load() {
				_ = p.handler.WarmPreview(job.id)
			}
		case job := <-p.thumbJobs:
			if job.gen == p.gen.Load() {
				_ = p.handler.WarmThumb(job.id)
			}
		}
	}
}

// buildDirectionalPlan biases [-4, +18] when moving forward and [-18, +4] when moving backward.
func buildDirectionalPlan(count int, idAt func(int) string, active, direction int, gen uint64) ([]prefetchJob, []prefetchJob) {
	dir := 1
	if direction < 0 {
		dir = -1
	}

	buildWindow := func(aheadCount, backCount int, kind prefetchKind) []prefetchJob {
		out := make([]prefetchJob, 0, aheadCount+backCount+1)
		seen := make(map[int]struct{}, aheadCount+backCount+1)
		enqueue := func(idx int) {
			if idx < 0 || idx >= count {
				return
			}
			if _, ok := seen[idx]; ok {
				return
			}
			id := idAt(idx)
			if id == "" {
				return
			}
			seen[idx] = struct{}{}
			out = append(out, prefetchJob{
				gen:  gen,
				id:   id,
				kind: kind,
			})
		}

		enqueue(active)
		maxStep := aheadCount
		if backCount > maxStep {
			maxStep = backCount
		}
		for step := 1; step <= maxStep; step++ {
			if step <= aheadCount {
				enqueue(active + step*dir)
			}
			if step <= backCount {
				enqueue(active - step*dir)
			}
		}
		return out
	}

	return buildWindow(prefetchPreviewFar, prefetchPreviewNear, prefetchPreview),
		buildWindow(prefetchThumbFar, prefetchThumbNear, prefetchThumb)
}
