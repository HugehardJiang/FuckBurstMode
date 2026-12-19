package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	"fuckburstmode/internal/burst"
	"fuckburstmode/internal/media"
	"fuckburstmode/internal/rawparse"
	"fuckburstmode/internal/scanner"
	"fuckburstmode/internal/session"
	"fuckburstmode/internal/settle"
	"fuckburstmode/internal/tutorial"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	defaultWindowLimit = 80
	maxWindowLimit     = 240
)

// FolderSummary is the lightweight (<1KB) folder state returned to the frontend even for 1,000,000+ photos.
type FolderSummary struct {
	FolderPath       string     `json:"folderPath"`
	SessionGen       int64      `json:"sessionGen"`
	DataVersion      int64      `json:"dataVersion"`
	TotalCount       int        `json:"totalCount"`
	BurstCount       int        `json:"burstCount"`
	PickedCount      int        `json:"pickedCount"`
	RejectedCount    int        `json:"rejectedCount"`
	BurstThresholdMs int64      `json:"burstThresholdMs"`
	ActivePhoto      *PhotoView `json:"activePhoto,omitempty"`
	CanUndo          bool       `json:"canUndo"`
	CanRedo          bool       `json:"canRedo"`
	MetaComplete     bool       `json:"metaComplete"`
	IsTutorialSample bool       `json:"isTutorialSample"`
}

// PhotoView wraps a single LogicalPhoto with its live triage state, burst context, and prefetch neighbors.
type PhotoView struct {
	Photo           scanner.LogicalPhoto `json:"photo"`
	State           session.PhotoState   `json:"state"`
	Index           int                  `json:"index"`
	FilteredIndex   int                  `json:"filteredIndex"`
	FilteredTotal   int                  `json:"filteredTotal"`
	BurstID         string               `json:"burstId"`
	BurstIndex      int                  `json:"burstIndex"`
	BurstCount      int                  `json:"burstCount"`
	BurstPicksCount int                  `json:"burstPicksCount"`
	BurstDurationMs int64                `json:"burstDurationMs"`
	NeighborIDs     []string             `json:"neighborIds,omitempty"`
}

// BurstSummary is a lightweight summary row for the virtualized left BurstRail.
type BurstSummary struct {
	ID            string `json:"id"`
	Index         int    `json:"index"`
	PhotoCount    int    `json:"photoCount"`
	CoverPhotoID  string `json:"coverPhotoId"`
	CoverBaseName string `json:"coverBaseName"`
	FirstPhotoID  string `json:"firstPhotoId"`
	StartTimeMs   int64  `json:"startTimeMs"`
	DurationMs    int64  `json:"durationMs"`
	PickCount     int    `json:"pickCount"`
	RejectCount   int    `json:"rejectCount"`
}

// BurstWindowResult returns a constant-size page of BurstSummary rows.
type BurstWindowResult struct {
	Offset      int            `json:"offset"`
	Total       int            `json:"total"`
	DataVersion int64          `json:"dataVersion"`
	Items       []BurstSummary `json:"items"`
}

// PhotoWindowResult returns a constant-size page of PhotoView items for timeline or contact sheet.
type PhotoWindowResult struct {
	Offset      int         `json:"offset"`
	Total       int         `json:"total"`
	DataVersion int64       `json:"dataVersion"`
	Items       []PhotoView `json:"items"`
}

// MutationResult returns O(1) incremental counts, version, undo availability, and optional next cursor.
type MutationResult struct {
	Changed       map[string]session.PhotoState `json:"changed,omitempty"`
	FullReset     bool                          `json:"fullReset,omitempty"`
	PickedCount   int                           `json:"pickedCount"`
	RejectedCount int                           `json:"rejectedCount"`
	DataVersion   int64                         `json:"dataVersion"`
	CanUndo       bool                          `json:"canUndo"`
	CanRedo       bool                          `json:"canRedo"`
	NextPhoto     *PhotoView                    `json:"nextPhoto,omitempty"`
	AffectedCount int                           `json:"affectedCount"`
	Message       string                        `json:"message,omitempty"`
}

// ScanProgressPayload reports background metadata enrichment progress.
type ScanProgressPayload struct {
	SessionGen int64 `json:"sessionGen"`
	Done       int   `json:"done"`
	Total      int   `json:"total"`
}

// SettleProgressPayload reports settlement progress.
type SettleProgressPayload struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// App is the main Wails application controller.
// It owns the single-source-of-truth compact photo index shared zero-copy with media.Handler & media.Prefetcher.
type App struct {
	ctx        context.Context
	hasRuntime bool

	store        *session.Store
	history      *session.History
	cache        *media.LRUCache
	diskThumbs   *media.DiskThumbCache
	mediaHandler *media.Handler
	prefetcher   *media.Prefetcher

	mu               sync.RWMutex
	sessionGen       int64
	dataVersion      int64
	folderPath       string
	photos           []scanner.LogicalPhoto
	idToIdx          map[string]int32
	bursts           []burst.BurstGroup
	burstIDToIdx     map[string]int32
	photoToBurst     []int32
	states           map[string]session.PhotoState
	pickedCount      int
	rejectedCount    int
	filterCache      map[string][]int32
	burstThresholdMs int64
	lastPhotoID      string
	metaComplete     bool
	isTutorialSample bool
	scanCancel       context.CancelFunc
	enrichDone       chan struct{}
	saveTimer        *time.Timer
	saveMu           sync.Mutex
}

// NewApp creates an App backed by the default OS config directory.
func NewApp() (*App, error) {
	store, err := session.NewStore()
	if err != nil {
		return nil, err
	}
	return NewAppWithStore(store), nil
}

// NewAppWithStore creates an App with an explicit session store (used in tests).
func NewAppWithStore(store *session.Store) *App {
	cache := media.NewLRUCache(media.DefaultCacheBytes)
	diskThumbs := media.NewDiskThumbCache(filepath.Join(store.BaseDir(), "thumbcache"))
	handler := media.NewHandler(cache)
	handler.SetDiskThumbCache(diskThumbs)
	prefetcher := media.NewPrefetcher(handler, 0)

	app := &App{
		store:            store,
		history:          session.NewHistory(),
		cache:            cache,
		diskThumbs:       diskThumbs,
		mediaHandler:     handler,
		prefetcher:       prefetcher,
		idToIdx:          make(map[string]int32),
		burstIDToIdx:     make(map[string]int32),
		states:           make(map[string]session.PhotoState),
		filterCache:      make(map[string][]int32),
		burstThresholdMs: burst.DefaultThresholdMs,
	}
	handler.SetPhotoSource(app)
	prefetcher.SetPhotoSource(app)
	return app
}

// --- media.PhotoSource zero-copy implementation ---

func (a *App) GetPhotoByID(id string) (scanner.LogicalPhoto, bool) {
	a.mu.RLock()
	idx, ok := a.idToIdx[id]
	if !ok || int(idx) >= len(a.photos) {
		a.mu.RUnlock()
		return scanner.LogicalPhoto{}, false
	}
	p := a.photos[idx]
	a.mu.RUnlock()
	return p, true
}

func (a *App) GetPhotoByIndex(idx int) (scanner.LogicalPhoto, bool) {
	a.mu.RLock()
	if idx < 0 || idx >= len(a.photos) {
		a.mu.RUnlock()
		return scanner.LogicalPhoto{}, false
	}
	p := a.photos[idx]
	a.mu.RUnlock()
	return p, true
}

func (a *App) PhotoCount() int {
	a.mu.RLock()
	n := len(a.photos)
	a.mu.RUnlock()
	return n
}

func (a *App) UpdatePhotoMeta(id string, meta rawparse.PhotoMeta) {
	a.mu.Lock()
	if idx, ok := a.idToIdx[id]; ok && int(idx) < len(a.photos) {
		a.photos[idx].Meta = meta
		a.photos[idx].MetaLoaded = true
	}
	a.mu.Unlock()
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.hasRuntime = true
	wailsruntime.OnFileDrop(ctx, func(x, y int, paths []string) {
		if len(paths) > 0 {
			a.emit("files:dropped", paths)
		}
	})
}

func (a *App) shutdown(ctx context.Context) {
	a.mu.Lock()
	if a.scanCancel != nil {
		a.scanCancel()
		a.scanCancel = nil
	}
	a.mu.Unlock()
	a.FlushSession()
	a.prefetcher.Close()
	a.diskThumbs.Close()
}

// MediaMiddleware intercepts /media/* requests for direct zero-base64 JPEG binary streaming.
func (a *App) MediaMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/media/") {
			a.mediaHandler.ServeHTTP(w, r)
			return
		}
		if next != nil {
			next.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
}

func (a *App) emit(eventName string, data ...interface{}) {
	if a.hasRuntime && a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, eventName, data...)
	}
}

// OpenFolderDialog prompts the user to select a photo folder.
func (a *App) OpenFolderDialog() (string, error) {
	if !a.hasRuntime || a.ctx == nil {
		return "", errors.New("desktop runtime not initialized")
	}
	return wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "选择要选片的照片文件夹",
	})
}

// OpenTargetFolderDialog prompts the user to choose an export destination directory.
func (a *App) OpenTargetFolderDialog() (string, error) {
	if !a.hasRuntime || a.ctx == nil {
		return "", errors.New("desktop runtime not initialized")
	}
	return wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title:                "选择入选照片导出目标文件夹",
		CanCreateDirectories: true,
	})
}

// GetRecentFolders returns up to 10 recently opened folders.
func (a *App) GetRecentFolders() ([]session.RecentFolder, error) {
	return a.store.ListRecent()
}

// OpenFolder scans dir immediately, restores cached session state, returns a tiny FolderSummary,
// and enriches EXIF metadata in the background.
func (a *App) OpenFolder(dir string) (FolderSummary, error) {
	return a.openFolderInternal(dir, true, false)
}

// OpenTutorialSample generates (if needed) and opens a clean 3-burst sports culling sandbox.
func (a *App) OpenTutorialSample() (FolderSummary, error) {
	dir, err := tutorial.EnsureSampleFolder(a.store.BaseDir())
	if err != nil {
		return FolderSummary{}, err
	}
	_ = a.store.DeleteSession(dir)
	return a.openFolderInternal(dir, false, true)
}

func (a *App) openFolderInternal(dir string, recordRecent bool, isTutorial bool) (FolderSummary, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return FolderSummary{}, errors.New("folder path is empty")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return FolderSummary{}, err
	}
	if !info.IsDir() {
		dir = filepath.Dir(dir)
	}
	absDir, err := filepath.Abs(dir)
	if err == nil {
		dir = absDir
	}

	a.FlushSession()

	photos, err := scanner.QuickScan(dir)
	if err != nil {
		return FolderSummary{}, err
	}

	sessData, err := a.store.LoadSession(dir)
	if err != nil {
		sessData = session.SessionData{
			FolderPath:       dir,
			BurstThresholdMs: burst.DefaultThresholdMs,
			States:           make(map[string]session.PhotoState),
		}
	}
	if sessData.BurstThresholdMs <= 0 {
		sessData.BurstThresholdMs = burst.DefaultThresholdMs
	}
	if sessData.States == nil {
		sessData.States = make(map[string]session.PhotoState)
	}

	initialBursts := burst.Cluster(photos, sessData.BurstThresholdMs)

	a.mu.Lock()
	if a.scanCancel != nil {
		a.scanCancel()
	}
	scanCtx, cancel := context.WithCancel(context.Background())
	a.scanCancel = cancel
	a.sessionGen++
	gen := a.sessionGen
	a.dataVersion++
	a.folderPath = dir
	a.states = cloneStates(sessData.States)
	a.recountStatesLocked()
	a.filterCache = make(map[string][]int32)
	a.burstThresholdMs = sessData.BurstThresholdMs
	a.lastPhotoID = sessData.LastPhotoID
	a.metaComplete = len(photos) == 0
	a.isTutorialSample = isTutorial
	a.installIndexLocked(photos, initialBursts)
	doneCh := make(chan struct{})
	a.enrichDone = doneCh
	a.history.Clear()
	a.cache.Clear()

	summary := a.buildSummaryLocked()
	a.mu.Unlock()

	a.prefetcher.SetPhotoSource(a)
	if len(photos) > 0 {
		a.prefetcher.SetActiveWithDirection(0, 1)
	}

	if recordRecent {
		_ = a.store.TouchRecent(dir, len(photos))
	}

	if len(photos) == 0 {
		close(doneCh)
		return summary, nil
	}

	go func(ctx context.Context, sessionGen int64, thresholdMs int64, initial []scanner.LogicalPhoto, finished chan struct{}) {
		defer close(finished)
		var lastEmit time.Time
		var emitMu sync.Mutex

		enriched := scanner.EnrichMetadata(ctx, initial, func(done, total int) {
			if ctx.Err() != nil {
				return
			}
			emitMu.Lock()
			now := time.Now()
			if done == total || now.Sub(lastEmit) >= 120*time.Millisecond {
				lastEmit = now
				emitMu.Unlock()
				a.emit("scan:progress", ScanProgressPayload{
					SessionGen: sessionGen,
					Done:       done,
					Total:      total,
				})
				return
			}
			emitMu.Unlock()
		})

		if ctx.Err() != nil {
			return
		}

		a.mu.Lock()
		if a.sessionGen != sessionGen {
			a.mu.Unlock()
			return
		}
		currentThreshold := a.burstThresholdMs
		if currentThreshold <= 0 {
			currentThreshold = thresholdMs
		}
		reclustered := burst.Cluster(enriched, currentThreshold)
		a.installIndexLocked(enriched, reclustered)
		a.metaComplete = true
		a.dataVersion++
		a.filterCache = make(map[string][]int32)
		completedSummary := a.buildSummaryLocked()
		a.mu.Unlock()

		a.prefetcher.SetPhotoSource(a)
		a.prefetcher.SetActiveWithDirection(0, 1)

		a.emit("scan:complete", completedSummary)
	}(scanCtx, gen, sessData.BurstThresholdMs, photos, doneCh)

	return summary, nil
}

// WaitForEnrich blocks until background metadata inspection finishes (primarily for tests).
func (a *App) WaitForEnrich(ctx context.Context) error {
	a.mu.RLock()
	ch := a.enrichDone
	a.mu.RUnlock()
	if ch == nil {
		return nil
	}
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ReclusterBursts updates burst sensitivity threshold and returns a lightweight FolderSummary.
func (a *App) ReclusterBursts(thresholdMs int64) FolderSummary {
	if thresholdMs <= 0 {
		thresholdMs = burst.DefaultThresholdMs
	}
	a.mu.Lock()
	a.burstThresholdMs = thresholdMs
	reclustered := burst.Cluster(a.photos, thresholdMs)
	a.installBurstIndexLocked(reclustered)
	a.dataVersion++
	summary := a.buildSummaryLocked()
	a.mu.Unlock()

	a.scheduleSave()
	return summary
}

// GetBurstWindow returns a constant-size page of BurstSummary rows for virtualized scrolling.
func (a *App) GetBurstWindow(offset int, limit int) BurstWindowResult {
	limit = clampLimit(limit)
	a.mu.RLock()
	defer a.mu.RUnlock()

	total := len(a.bursts)
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return BurstWindowResult{
			Offset:      offset,
			Total:       total,
			DataVersion: a.dataVersion,
			Items:       []BurstSummary{},
		}
	}
	end := offset + limit
	if end > total {
		end = total
	}

	items := make([]BurstSummary, 0, end-offset)
	for i := offset; i < end; i++ {
		b := &a.bursts[i]
		picks := 0
		rejects := 0
		firstPickID := ""
		for _, pid := range b.PhotoIDs {
			m := a.states[pid].Mark
			if m == session.MarkPick {
				picks++
				if firstPickID == "" {
					firstPickID = pid
				}
			} else if m == session.MarkReject {
				rejects++
			}
		}
		coverID := firstPickID
		if coverID == "" {
			coverID = b.CoverPhotoID
		}
		if coverID == "" && len(b.PhotoIDs) > 0 {
			coverID = b.PhotoIDs[0]
		}
		coverBase := ""
		if cIdx, ok := a.idToIdx[coverID]; ok && int(cIdx) < len(a.photos) {
			coverBase = a.photos[cIdx].BaseName
		}
		firstID := ""
		if len(b.PhotoIDs) > 0 {
			firstID = b.PhotoIDs[0]
		}
		items = append(items, BurstSummary{
			ID:            b.ID,
			Index:         b.Index,
			PhotoCount:    len(b.PhotoIDs),
			CoverPhotoID:  coverID,
			CoverBaseName: coverBase,
			FirstPhotoID:  firstID,
			StartTimeMs:   b.StartTimeMs,
			DurationMs:    b.DurationMs,
			PickCount:     picks,
			RejectCount:   rejects,
		})
	}

	return BurstWindowResult{
		Offset:      offset,
		Total:       total,
		DataVersion: a.dataVersion,
		Items:       items,
	}
}

// GetPhotoWindow returns a constant-size page of PhotoView items for either a burst or a filtered library view.
func (a *App) GetPhotoWindow(filter string, burstID string, offset int, limit int) PhotoWindowResult {
	limit = clampLimit(limit)
	a.mu.Lock()
	defer a.mu.Unlock()

	if offset < 0 {
		offset = 0
	}

	// Specific burst timeline window
	if burstID != "" {
		bIdx, ok := a.burstIDToIdx[burstID]
		if !ok || int(bIdx) >= len(a.bursts) {
			return PhotoWindowResult{Offset: offset, Total: 0, DataVersion: a.dataVersion, Items: []PhotoView{}}
		}
		b := &a.bursts[bIdx]
		total := len(b.PhotoIDs)
		if offset >= total {
			return PhotoWindowResult{Offset: offset, Total: total, DataVersion: a.dataVersion, Items: []PhotoView{}}
		}
		end := offset + limit
		if end > total {
			end = total
		}
		items := make([]PhotoView, 0, end-offset)
		for i := offset; i < end; i++ {
			if pIdx, ok := a.idToIdx[b.PhotoIDs[i]]; ok {
				items = append(items, a.buildPhotoViewLocked(int(pIdx), i, total, false))
			}
		}
		return PhotoWindowResult{Offset: offset, Total: total, DataVersion: a.dataVersion, Items: items}
	}

	// Full library window (O(1) slice indexing for "all", lazy cached []int32 for filtered modes)
	if filter == "" || filter == "all" {
		total := len(a.photos)
		if offset >= total {
			return PhotoWindowResult{Offset: offset, Total: total, DataVersion: a.dataVersion, Items: []PhotoView{}}
		}
		end := offset + limit
		if end > total {
			end = total
		}
		items := make([]PhotoView, 0, end-offset)
		for i := offset; i < end; i++ {
			items = append(items, a.buildPhotoViewLocked(i, i, total, false))
		}
		return PhotoWindowResult{Offset: offset, Total: total, DataVersion: a.dataVersion, Items: items}
	}

	indices := a.getFilteredIndicesLocked(filter)
	total := len(indices)
	if offset >= total {
		return PhotoWindowResult{Offset: offset, Total: total, DataVersion: a.dataVersion, Items: []PhotoView{}}
	}
	end := offset + limit
	if end > total {
		end = total
	}
	items := make([]PhotoView, 0, end-offset)
	for i := offset; i < end; i++ {
		items = append(items, a.buildPhotoViewLocked(int(indices[i]), i, total, false))
	}
	return PhotoWindowResult{Offset: offset, Total: total, DataVersion: a.dataVersion, Items: items}
}

// GetPhotoView fetches a single PhotoView with burst stats and prefetch neighbors.
func (a *App) GetPhotoView(photoID string, filter string) (PhotoView, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(a.photos) == 0 {
		return PhotoView{}, errors.New("no photos loaded")
	}
	idx, ok := a.idToIdx[photoID]
	if !ok {
		return PhotoView{}, errors.New("photo not found")
	}
	a.lastPhotoID = photoID
	fIdx, fTotal := a.filteredPosLocked(int(idx), filter)
	return a.buildPhotoViewLocked(int(idx), fIdx, fTotal, true), nil
}

// StepPhoto moves delta frames relative to currentPhotoID inside the active filter in O(1) time.
func (a *App) StepPhoto(currentPhotoID string, delta int, filter string) (PhotoView, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(a.photos) == 0 {
		return PhotoView{}, errors.New("no photos loaded")
	}

	if filter == "" || filter == "all" {
		total := len(a.photos)
		curIdx := 0
		if idx, ok := a.idToIdx[currentPhotoID]; ok {
			curIdx = int(idx)
		}
		nextIdx := curIdx + delta
		if nextIdx < 0 {
			nextIdx = 0
		}
		if nextIdx >= total {
			nextIdx = total - 1
		}
		a.lastPhotoID = a.photos[nextIdx].ID
		return a.buildPhotoViewLocked(nextIdx, nextIdx, total, true), nil
	}

	indices := a.getFilteredIndicesLocked(filter)
	total := len(indices)
	if total == 0 {
		return PhotoView{}, errors.New("no matching photos")
	}
	fCur := 0
	if idx, ok := a.idToIdx[currentPhotoID]; ok {
		if pos := findInt32(indices, idx); pos >= 0 {
			fCur = pos
		}
	}
	fNext := fCur + delta
	if fNext < 0 {
		fNext = 0
	}
	if fNext >= total {
		fNext = total - 1
	}
	targetIdx := int(indices[fNext])
	a.lastPhotoID = a.photos[targetIdx].ID
	return a.buildPhotoViewLocked(targetIdx, fNext, total, true), nil
}

// StepBurst jumps delta bursts and returns the first photo of the destination burst in O(1) time.
func (a *App) StepBurst(currentBurstIdx int, delta int, filter string) (PhotoView, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	totalBursts := len(a.bursts)
	if totalBursts == 0 {
		return PhotoView{}, errors.New("no bursts loaded")
	}
	nextB := currentBurstIdx + delta
	if nextB < 0 {
		nextB = 0
	}
	if nextB >= totalBursts {
		nextB = totalBursts - 1
	}
	b := &a.bursts[nextB]
	if len(b.PhotoIDs) == 0 {
		return PhotoView{}, errors.New("empty burst")
	}
	idx, ok := a.idToIdx[b.PhotoIDs[0]]
	if !ok {
		return PhotoView{}, errors.New("burst cover missing")
	}
	a.lastPhotoID = a.photos[idx].ID
	fIdx, fTotal := a.filteredPosLocked(int(idx), filter)
	return a.buildPhotoViewLocked(int(idx), fIdx, fTotal, true), nil
}

// JumpToEdge returns the first (end=false) or last (end=true) photo in the active filter in O(1) time.
func (a *App) JumpToEdge(end bool, filter string) (PhotoView, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(a.photos) == 0 {
		return PhotoView{}, errors.New("no photos loaded")
	}
	if filter == "" || filter == "all" {
		total := len(a.photos)
		idx := 0
		if end {
			idx = total - 1
		}
		a.lastPhotoID = a.photos[idx].ID
		return a.buildPhotoViewLocked(idx, idx, total, true), nil
	}
	indices := a.getFilteredIndicesLocked(filter)
	total := len(indices)
	if total == 0 {
		return PhotoView{}, errors.New("no matching photos")
	}
	fIdx := 0
	if end {
		fIdx = total - 1
	}
	targetIdx := int(indices[fIdx])
	a.lastPhotoID = a.photos[targetIdx].ID
	return a.buildPhotoViewLocked(targetIdx, fIdx, total, true), nil
}

// GetCompareViews selects 2–4 photos from the active burst (or adjacent shots) for side-by-side comparison.
func (a *App) GetCompareViews(activePhotoID string, filter string) []PhotoView {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(a.photos) == 0 {
		return []PhotoView{}
	}
	idx, ok := a.idToIdx[activePhotoID]
	if !ok {
		idx = 0
	}

	chosen := make([]int, 0, 4)
	addUnique := func(i int) {
		if i < 0 || i >= len(a.photos) || len(chosen) >= 4 {
			return
		}
		for _, existing := range chosen {
			if existing == i {
				return
			}
		}
		chosen = append(chosen, i)
	}

	addUnique(int(idx))
	if int(idx) < len(a.photoToBurst) {
		bIdx := int(a.photoToBurst[idx])
		if bIdx >= 0 && bIdx < len(a.bursts) && len(a.bursts[bIdx].PhotoIDs) > 1 {
			b := &a.bursts[bIdx]
			posInBurst := 0
			for i, pid := range b.PhotoIDs {
				if pid == a.photos[idx].ID {
					posInBurst = i
				}
				if a.states[pid].Mark == session.MarkPick {
					if pIdx, ok := a.idToIdx[pid]; ok {
						addUnique(int(pIdx))
					}
				}
			}
			for off := 1; off < len(b.PhotoIDs) && len(chosen) < 4; off++ {
				if posInBurst+off < len(b.PhotoIDs) {
					if pIdx, ok := a.idToIdx[b.PhotoIDs[posInBurst+off]]; ok {
						addUnique(int(pIdx))
					}
				}
				if posInBurst-off >= 0 {
					if pIdx, ok := a.idToIdx[b.PhotoIDs[posInBurst-off]]; ok {
						addUnique(int(pIdx))
					}
				}
			}
		}
	}

	if len(chosen) < 2 {
		if int(idx)+1 < len(a.photos) {
			addUnique(int(idx) + 1)
		} else if int(idx)-1 >= 0 {
			addUnique(int(idx) - 1)
		}
	}

	out := make([]PhotoView, 0, len(chosen))
	for _, i := range chosen {
		fIdx, fTotal := a.filteredPosLocked(i, filter)
		out = append(out, a.buildPhotoViewLocked(i, fIdx, fTotal, false))
	}
	return out
}

// SetMark updates the pick/reject mark for a single photo in O(1) time.
func (a *App) SetMark(photoID string, markStr string) MutationResult {
	mark := session.Mark(markStr)
	if mark != session.MarkUnmarked && mark != session.MarkPick && mark != session.MarkReject {
		mark = session.MarkUnmarked
	}

	a.mu.Lock()
	prev := a.states[photoID]
	next := prev
	next.Mark = mark
	if prev == next {
		res := a.buildDeltaResultLocked(nil, nil, 0, "")
		a.mu.Unlock()
		return res
	}

	before := map[string]session.PhotoState{photoID: prev}
	after := map[string]session.PhotoState{photoID: next}
	a.applyStateWithCountLocked(photoID, prev, next)
	a.lastPhotoID = photoID
	a.history.Record("mark", before, after)
	a.dataVersion++
	a.filterCache = make(map[string][]int32)
	res := a.buildDeltaResultLocked(after, nil, 1, "")
	a.mu.Unlock()

	a.scheduleSave()
	return res
}

// SetRating updates the 0-5 star rating for a single photo in O(1) time.
func (a *App) SetRating(photoID string, rating int) MutationResult {
	if rating < 0 {
		rating = 0
	}
	if rating > 5 {
		rating = 5
	}

	a.mu.Lock()
	prev := a.states[photoID]
	next := prev
	next.Rating = rating
	if prev == next {
		res := a.buildDeltaResultLocked(nil, nil, 0, "")
		a.mu.Unlock()
		return res
	}

	before := map[string]session.PhotoState{photoID: prev}
	after := map[string]session.PhotoState{photoID: next}
	a.applyStateWithCountLocked(photoID, prev, next)
	a.lastPhotoID = photoID
	a.history.Record("rating", before, after)
	a.dataVersion++
	res := a.buildDeltaResultLocked(after, nil, 1, "")
	a.mu.Unlock()

	a.scheduleSave()
	return res
}

// PickBurst marks every photo in burstID as pick in a single atomic batch command.
func (a *App) PickBurst(burstID string) MutationResult {
	a.mu.Lock()
	b, _ := a.findBurstLocked(burstID)
	if b == nil {
		res := a.buildDeltaResultLocked(nil, nil, 0, "未找到对应连拍组")
		a.mu.Unlock()
		return res
	}

	before := make(map[string]session.PhotoState)
	after := make(map[string]session.PhotoState)
	affected := 0
	for _, pid := range b.PhotoIDs {
		cur := a.states[pid]
		if cur.Mark == session.MarkPick {
			continue
		}
		nxt := cur
		nxt.Mark = session.MarkPick
		before[pid] = cur
		after[pid] = nxt
		a.applyStateWithCountLocked(pid, cur, nxt)
		affected++
	}
	if affected > 0 {
		a.history.Record("pick_burst", before, after)
		a.dataVersion++
		a.filterCache = make(map[string][]int32)
	}
	res := a.buildDeltaResultLocked(after, nil, affected, "")
	a.mu.Unlock()

	if affected > 0 {
		a.scheduleSave()
	}
	return res
}

// KeepPicksRejectRest keeps picked photos in burstID, marks all non-picked photos in that burst as reject,
// and returns the next burst's first PhotoView.
func (a *App) KeepPicksRejectRest(burstID string) MutationResult {
	a.mu.Lock()
	b, nextFirstID := a.findBurstLocked(burstID)
	if b == nil {
		res := a.buildDeltaResultLocked(nil, nil, 0, "未找到对应连拍组")
		a.mu.Unlock()
		return res
	}

	pickCount := 0
	for _, pid := range b.PhotoIDs {
		if a.states[pid].Mark == session.MarkPick {
			pickCount++
		}
	}
	if pickCount == 0 {
		res := a.buildDeltaResultLocked(nil, nil, 0, "当前连拍组尚未标选任何照片，请先按 E 挑选至少 1 张")
		a.mu.Unlock()
		return res
	}

	before := make(map[string]session.PhotoState)
	after := make(map[string]session.PhotoState)
	affected := 0
	for _, pid := range b.PhotoIDs {
		cur := a.states[pid]
		if cur.Mark == session.MarkPick || cur.Mark == session.MarkReject {
			continue
		}
		nxt := cur
		nxt.Mark = session.MarkReject
		before[pid] = cur
		after[pid] = nxt
		a.applyStateWithCountLocked(pid, cur, nxt)
		affected++
	}
	if affected > 0 {
		a.history.Record("keep_picks_reject_rest", before, after)
		a.dataVersion++
		a.filterCache = make(map[string][]int32)
	}
	var nextView *PhotoView
	if nextFirstID != "" {
		a.lastPhotoID = nextFirstID
		if nIdx, ok := a.idToIdx[nextFirstID]; ok {
			v := a.buildPhotoViewLocked(int(nIdx), int(nIdx), len(a.photos), true)
			nextView = &v
		}
	}
	res := a.buildDeltaResultLocked(after, nextView, affected, "")
	a.mu.Unlock()

	if affected > 0 {
		a.scheduleSave()
	}
	return res
}

// RejectBurst marks every photo in burstID as reject and returns the next burst's first PhotoView.
func (a *App) RejectBurst(burstID string) MutationResult {
	a.mu.Lock()
	b, nextFirstID := a.findBurstLocked(burstID)
	if b == nil {
		res := a.buildDeltaResultLocked(nil, nil, 0, "未找到对应连拍组")
		a.mu.Unlock()
		return res
	}

	before := make(map[string]session.PhotoState)
	after := make(map[string]session.PhotoState)
	affected := 0
	for _, pid := range b.PhotoIDs {
		cur := a.states[pid]
		if cur.Mark == session.MarkReject {
			continue
		}
		nxt := cur
		nxt.Mark = session.MarkReject
		before[pid] = cur
		after[pid] = nxt
		a.applyStateWithCountLocked(pid, cur, nxt)
		affected++
	}
	if affected > 0 {
		a.history.Record("reject_burst", before, after)
		a.dataVersion++
		a.filterCache = make(map[string][]int32)
	}
	var nextView *PhotoView
	if nextFirstID != "" {
		a.lastPhotoID = nextFirstID
		if nIdx, ok := a.idToIdx[nextFirstID]; ok {
			v := a.buildPhotoViewLocked(int(nIdx), int(nIdx), len(a.photos), true)
			nextView = &v
		}
	}
	res := a.buildDeltaResultLocked(after, nextView, affected, "")
	a.mu.Unlock()

	if affected > 0 {
		a.scheduleSave()
	}
	return res
}

// ClearAllMarks clears all marks and ratings (fully undoable).
func (a *App) ClearAllMarks() MutationResult {
	a.mu.Lock()
	if len(a.states) == 0 {
		res := a.buildResetResultLocked(0, "")
		a.mu.Unlock()
		return res
	}

	before := cloneStates(a.states)
	after := make(map[string]session.PhotoState, len(before))
	for pid := range before {
		after[pid] = session.PhotoState{}
	}
	a.states = make(map[string]session.PhotoState)
	a.pickedCount = 0
	a.rejectedCount = 0
	a.filterCache = make(map[string][]int32)
	a.dataVersion++
	a.history.Record("clear_all", before, after)
	res := a.buildResetResultLocked(len(before), "")
	a.mu.Unlock()

	a.scheduleSave()
	return res
}

// Undo reverts the last mark/rating/batch mutation without serializing the full states map.
func (a *App) Undo() MutationResult {
	a.mu.Lock()
	label, ok := a.history.Undo(a.states)
	affected := 0
	if ok {
		affected = 1
		a.recountStatesLocked()
		a.filterCache = make(map[string][]int32)
		a.dataVersion++
	}
	res := a.buildResetResultLocked(affected, label)
	a.mu.Unlock()

	if ok {
		a.scheduleSave()
	}
	return res
}

// Redo reapplies the next undone mutation without serializing the full states map.
func (a *App) Redo() MutationResult {
	a.mu.Lock()
	label, ok := a.history.Redo(a.states)
	affected := 0
	if ok {
		affected = 1
		a.recountStatesLocked()
		a.filterCache = make(map[string][]int32)
		a.dataVersion++
	}
	res := a.buildResetResultLocked(affected, label)
	a.mu.Unlock()

	if ok {
		a.scheduleSave()
	}
	return res
}

// NotifyActivePhoto updates last active photo cursor and triggers directional predictive backend prefetching.
func (a *App) NotifyActivePhoto(index int, direction int) {
	a.mu.Lock()
	if index >= 0 && index < len(a.photos) {
		a.lastPhotoID = a.photos[index].ID
	}
	a.mu.Unlock()

	a.prefetcher.SetActiveWithDirection(index, direction)
}

// PreviewSettlement calculates a zero-side-effect dry-run summary for the settlement request.
func (a *App) PreviewSettlement(req settle.SettleRequest) (settle.SettlePreview, error) {
	a.mu.RLock()
	photos := a.photos
	states := a.states
	preview := settle.DryRun(photos, states, req)
	a.mu.RUnlock()
	return preview, nil
}

// ExecuteSettlement performs the requested settlement mode (copy_picks / move_split / write_xmp).
func (a *App) ExecuteSettlement(req settle.SettleRequest) (settle.SettleResult, error) {
	a.FlushSession()

	a.mu.RLock()
	photos := make([]scanner.LogicalPhoto, len(a.photos))
	copy(photos, a.photos)
	states := cloneStates(a.states)
	gen := a.sessionGen
	a.mu.RUnlock()

	res, err := settle.Execute(context.Background(), photos, states, req, func(done, total int) {
		a.emit("settle:progress", SettleProgressPayload{
			Done:  done,
			Total: total,
		})
	})
	if err != nil {
		return res, err
	}

	if req.Mode == settle.ModeMoveSplit {
		a.mu.RLock()
		folder := a.folderPath
		a.mu.RUnlock()
		if folder != "" && gen > 0 {
			if summary, reloadErr := a.OpenFolder(folder); reloadErr == nil {
				a.emit("scan:complete", summary)
			}
		}
	}

	return res, nil
}

// RevealInFileManager opens the target folder or file in the OS file explorer.
func (a *App) RevealInFileManager(path string) error {
	clean := filepath.Clean(path)
	if clean == "" || clean == "." {
		return errors.New("empty path")
	}
	var cmd *exec.Cmd
	switch goruntime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", clean)
	case "darwin":
		cmd = exec.Command("open", clean)
	default:
		cmd = exec.Command("xdg-open", clean)
	}
	return cmd.Start()
}

// WindowMinimise minimizes the native application window.
func (a *App) WindowMinimise() {
	if !a.hasRuntime || a.ctx == nil {
		return
	}
	wailsruntime.WindowMinimise(a.ctx)
}

// WindowToggleMaximise toggles maximized/normal window state and returns the new state.
func (a *App) WindowToggleMaximise() bool {
	if !a.hasRuntime || a.ctx == nil {
		return false
	}
	wailsruntime.WindowToggleMaximise(a.ctx)
	return wailsruntime.WindowIsMaximised(a.ctx)
}

// WindowIsMaximised reports whether the native window is currently maximized.
func (a *App) WindowIsMaximised() bool {
	if !a.hasRuntime || a.ctx == nil {
		return false
	}
	return wailsruntime.WindowIsMaximised(a.ctx)
}

// WindowClose closes the application window cleanly.
func (a *App) WindowClose() {
	if !a.hasRuntime || a.ctx == nil {
		return
	}
	wailsruntime.Quit(a.ctx)
}

// FlushSession immediately writes any pending session state to the local app cache.
func (a *App) FlushSession() {
	a.saveMu.Lock()
	defer a.saveMu.Unlock()

	a.mu.Lock()
	if a.saveTimer != nil {
		a.saveTimer.Stop()
		a.saveTimer = nil
	}
	if a.folderPath == "" {
		a.mu.Unlock()
		return
	}
	data := session.SessionData{
		FolderPath:       a.folderPath,
		BurstThresholdMs: a.burstThresholdMs,
		States:           cloneStates(a.states),
		LastPhotoID:      a.lastPhotoID,
	}
	a.mu.Unlock()

	_ = a.store.SaveSession(data)
}

func (a *App) scheduleSave() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.folderPath == "" {
		return
	}
	if a.saveTimer != nil {
		a.saveTimer.Stop()
	}
	delay := 300 * time.Millisecond
	if len(a.states) >= 5000 {
		delay = 1500 * time.Millisecond
	}
	a.saveTimer = time.AfterFunc(delay, func() {
		a.FlushSession()
	})
}

// --- Internal index & view builders ---

func (a *App) installIndexLocked(photos []scanner.LogicalPhoto, bursts []burst.BurstGroup) {
	a.photos = photos
	idMap := make(map[string]int32, len(photos))
	for i := range photos {
		idMap[photos[i].ID] = int32(i)
	}
	a.idToIdx = idMap
	a.installBurstIndexLocked(bursts)
}

func (a *App) installBurstIndexLocked(bursts []burst.BurstGroup) {
	a.bursts = bursts
	bMap := make(map[string]int32, len(bursts))
	pToB := make([]int32, len(a.photos))
	for i := range pToB {
		pToB[i] = -1
	}
	for bi := range bursts {
		b := &bursts[bi]
		bMap[b.ID] = int32(bi)
		for _, pid := range b.PhotoIDs {
			if pIdx, ok := a.idToIdx[pid]; ok {
				pToB[pIdx] = int32(bi)
			}
		}
	}
	a.burstIDToIdx = bMap
	a.photoToBurst = pToB
}

func (a *App) applyStateWithCountLocked(id string, prev, next session.PhotoState) {
	if prev.Mark == session.MarkPick {
		a.pickedCount--
	} else if prev.Mark == session.MarkReject {
		a.rejectedCount--
	}
	if next.Mark == session.MarkPick {
		a.pickedCount++
	} else if next.Mark == session.MarkReject {
		a.rejectedCount++
	}
	applyPhotoState(a.states, id, next)
}

func (a *App) recountStatesLocked() {
	picks := 0
	rejects := 0
	for _, st := range a.states {
		if st.Mark == session.MarkPick {
			picks++
		} else if st.Mark == session.MarkReject {
			rejects++
		}
	}
	a.pickedCount = picks
	a.rejectedCount = rejects
}

func (a *App) getFilteredIndicesLocked(filter string) []int32 {
	if cached, ok := a.filterCache[filter]; ok {
		return cached
	}
	out := make([]int32, 0)
	for i := range a.photos {
		m := a.states[a.photos[i].ID].Mark
		switch filter {
		case "pick":
			if m == session.MarkPick {
				out = append(out, int32(i))
			}
		case "reject":
			if m == session.MarkReject {
				out = append(out, int32(i))
			}
		case "unmarked":
			if m == session.MarkUnmarked {
				out = append(out, int32(i))
			}
		}
	}
	a.filterCache[filter] = out
	return out
}

func (a *App) filteredPosLocked(photoIdx int, filter string) (int, int) {
	if filter == "" || filter == "all" {
		return photoIdx, len(a.photos)
	}
	indices := a.getFilteredIndicesLocked(filter)
	return findInt32(indices, int32(photoIdx)), len(indices)
}

func (a *App) buildSummaryLocked() FolderSummary {
	var active *PhotoView
	if len(a.photos) > 0 {
		idx := 0
		if a.lastPhotoID != "" {
			if found, ok := a.idToIdx[a.lastPhotoID]; ok {
				idx = int(found)
			}
		}
		v := a.buildPhotoViewLocked(idx, idx, len(a.photos), true)
		active = &v
	}

	return FolderSummary{
		FolderPath:       a.folderPath,
		SessionGen:       a.sessionGen,
		DataVersion:      a.dataVersion,
		TotalCount:       len(a.photos),
		BurstCount:       len(a.bursts),
		PickedCount:      a.pickedCount,
		RejectedCount:    a.rejectedCount,
		BurstThresholdMs: a.burstThresholdMs,
		ActivePhoto:      active,
		CanUndo:          a.history.CanUndo(),
		CanRedo:          a.history.CanRedo(),
		MetaComplete:     a.metaComplete,
		IsTutorialSample: a.isTutorialSample,
	}
}

func (a *App) buildPhotoViewLocked(idx int, filteredIdx, filteredTotal int, withNeighbors bool) PhotoView {
	p := a.photos[idx]
	v := PhotoView{
		Photo:         p,
		State:         a.states[p.ID],
		Index:         idx,
		FilteredIndex: filteredIdx,
		FilteredTotal: filteredTotal,
	}
	if idx < len(a.photoToBurst) {
		bIdx := int(a.photoToBurst[idx])
		if bIdx >= 0 && bIdx < len(a.bursts) {
			b := &a.bursts[bIdx]
			v.BurstID = b.ID
			v.BurstIndex = b.Index
			v.BurstCount = len(b.PhotoIDs)
			v.BurstDurationMs = b.DurationMs
			picks := 0
			for _, pid := range b.PhotoIDs {
				if a.states[pid].Mark == session.MarkPick {
					picks++
				}
			}
			v.BurstPicksCount = picks
		}
	}
	if withNeighbors {
		start := idx - 3
		if start < 0 {
			start = 0
		}
		end := idx + 12
		if end >= len(a.photos) {
			end = len(a.photos) - 1
		}
		neighbors := make([]string, 0, end-start+1)
		for i := start; i <= end; i++ {
			neighbors = append(neighbors, a.photos[i].ID)
		}
		v.NeighborIDs = neighbors
	}
	return v
}

func (a *App) findBurstLocked(burstID string) (*burst.BurstGroup, string) {
	bIdx, ok := a.burstIDToIdx[burstID]
	if !ok || int(bIdx) >= len(a.bursts) {
		return nil, ""
	}
	nextFirst := ""
	if int(bIdx)+1 < len(a.bursts) && len(a.bursts[bIdx+1].PhotoIDs) > 0 {
		nextFirst = a.bursts[bIdx+1].PhotoIDs[0]
	}
	return &a.bursts[bIdx], nextFirst
}

func (a *App) buildResetResultLocked(affected int, msg string) MutationResult {
	return MutationResult{
		FullReset:     true,
		PickedCount:   a.pickedCount,
		RejectedCount: a.rejectedCount,
		DataVersion:   a.dataVersion,
		CanUndo:       a.history.CanUndo(),
		CanRedo:       a.history.CanRedo(),
		AffectedCount: affected,
		Message:       msg,
	}
}

func (a *App) buildDeltaResultLocked(changed map[string]session.PhotoState, nextPhoto *PhotoView, affected int, msg string) MutationResult {
	return MutationResult{
		Changed:       changed,
		FullReset:     false,
		PickedCount:   a.pickedCount,
		RejectedCount: a.rejectedCount,
		DataVersion:   a.dataVersion,
		CanUndo:       a.history.CanUndo(),
		CanRedo:       a.history.CanRedo(),
		NextPhoto:     nextPhoto,
		AffectedCount: affected,
		Message:       msg,
	}
}

func clampLimit(limit int) int {
	if limit <= 0 {
		return defaultWindowLimit
	}
	if limit > maxWindowLimit {
		return maxWindowLimit
	}
	return limit
}

func findInt32(slice []int32, target int32) int {
	lo, hi := 0, len(slice)-1
	for lo <= hi {
		mid := lo + (hi-lo)/2
		if slice[mid] == target {
			return mid
		}
		if slice[mid] < target {
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	return -1
}

func applyPhotoState(states map[string]session.PhotoState, id string, st session.PhotoState) {
	if st.Mark == "" && st.Rating == 0 {
		delete(states, id)
		return
	}
	states[id] = st
}

func cloneStates(src map[string]session.PhotoState) map[string]session.PhotoState {
	out := make(map[string]session.PhotoState, len(src))
	for k, v := range src {
		if v.Mark == "" && v.Rating == 0 {
			continue
		}
		out[k] = v
	}
	return out
}
