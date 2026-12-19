package media

import (
	"sync"
	"sync/atomic"

	"fuckburstmode/internal/scanner"
)

const (
	prefetchPreviewBack  = 4
	prefetchPreviewAhead = 14
	prefetchThumbBack    = 16
	prefetchThumbAhead   = 40
	defaultPrefetchQueue = 128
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

// Prefetcher warms previews in [-4, +14] and wider thumbs around the active index
// using a bounded worker pool, cancelling stale work via an atomic generation counter.
type Prefetcher struct {
	handler *Handler
	gen     atomic.Uint64
	mu      sync.Mutex
	photos  []scanner.LogicalPhoto
	jobs    chan prefetchJob
	stopCh  chan struct{}
	wg      sync.WaitGroup
	closed  atomic.Bool
}

// NewPrefetcher starts workers goroutines (defaults to 4 if workers <= 0).
func NewPrefetcher(handler *Handler, workers int) *Prefetcher {
	if workers <= 0 {
		workers = 4
	}
	p := &Prefetcher{
		handler: handler,
		jobs:    make(chan prefetchJob, defaultPrefetchQueue),
		stopCh:  make(chan struct{}),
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
	p.drainQueue()
}

// SetActive cancels prior stale work and queues prioritized preview and thumbnail jobs around index.
func (p *Prefetcher) SetActive(index int) {
	if p.closed.Load() {
		return
	}

	p.mu.Lock()
	photos := p.photos
	p.mu.Unlock()

	if len(photos) == 0 || index < 0 || index >= len(photos) {
		return
	}

	gen := p.gen.Add(1)
	p.drainQueue()

	plan := buildPrefetchPlan(photos, index, gen)
	for _, job := range plan {
		if p.gen.Load() != gen || p.closed.Load() {
			return
		}
		select {
		case p.jobs <- job:
		default:
			// Queue is saturated; drop lowest-priority tail jobs.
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

func (p *Prefetcher) drainQueue() {
	for {
		select {
		case <-p.jobs:
		default:
			return
		}
	}
}

func (p *Prefetcher) worker() {
	defer p.wg.Done()
	for {
		select {
		case <-p.stopCh:
			return
		case job := <-p.jobs:
			if job.gen != p.gen.Load() {
				continue
			}
			switch job.kind {
			case prefetchPreview:
				_ = p.handler.WarmPreview(job.id)
			case prefetchThumb:
				_ = p.handler.WarmThumb(job.id)
			}
		}
	}
}

// buildPrefetchPlan returns forward-biased previews in [-4, +14] followed by wider thumbs.
func buildPrefetchPlan(photos []scanner.LogicalPhoto, active int, gen uint64) []prefetchJob {
	jobs := make([]prefetchJob, 0, prefetchPreviewBack+prefetchPreviewAhead+prefetchThumbBack+prefetchThumbAhead+2)

	addWindow := func(back, ahead int, kind prefetchKind) {
		seen := make(map[int]struct{}, back+ahead+1)
		// Active item first, then interleave forward-biased offsets.
		enqueue := func(idx int) {
			if idx < 0 || idx >= len(photos) {
				return
			}
			if _, ok := seen[idx]; ok {
				return
			}
			seen[idx] = struct{}{}
			jobs = append(jobs, prefetchJob{
				gen:  gen,
				id:   photos[idx].ID,
				kind: kind,
			})
		}

		enqueue(active)
		maxStep := ahead
		if back > maxStep {
			maxStep = back
		}
		for step := 1; step <= maxStep; step++ {
			if step <= ahead {
				enqueue(active + step)
			}
			if step <= back {
				enqueue(active - step)
			}
		}
	}

	addWindow(prefetchPreviewBack, prefetchPreviewAhead, prefetchPreview)
	addWindow(prefetchThumbBack, prefetchThumbAhead, prefetchThumb)
	return jobs
}
