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
	"fuckburstmode/internal/scanner"
	"fuckburstmode/internal/session"
	"fuckburstmode/internal/settle"
	"fuckburstmode/internal/tutorial"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// FolderSnapshot is returned when opening a directory and emitted on metadata completion.
type FolderSnapshot struct {
	FolderPath       string                        `json:"folderPath"`
	SessionGen       int64                         `json:"sessionGen"`
	Photos           []scanner.LogicalPhoto        `json:"photos"`
	Bursts           []burst.BurstGroup            `json:"bursts"`
	States           map[string]session.PhotoState `json:"states"`
	BurstThresholdMs int64                         `json:"burstThresholdMs"`
	LastPhotoID      string                        `json:"lastPhotoId"`
	CanUndo          bool                          `json:"canUndo"`
	CanRedo          bool                          `json:"canRedo"`
	MetaComplete     bool                          `json:"metaComplete"`
	IsTutorialSample bool                          `json:"isTutorialSample"`
}

// MutationResult returns the updated states, undo/redo availability, and optional next cursor.
type MutationResult struct {
	States        map[string]session.PhotoState `json:"states"`
	CanUndo       bool                          `json:"canUndo"`
	CanRedo       bool                          `json:"canRedo"`
	NextPhotoID   string                        `json:"nextPhotoId,omitempty"`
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
type App struct {
	ctx        context.Context
	hasRuntime bool

	store        *session.Store
	history      *session.History
	cache        *media.LRUCache
	mediaHandler *media.Handler
	prefetcher   *media.Prefetcher

	mu               sync.RWMutex
	sessionGen       int64
	folderPath       string
	photos           []scanner.LogicalPhoto
	bursts           []burst.BurstGroup
	states           map[string]session.PhotoState
	burstThresholdMs int64
	lastPhotoID      string
	metaComplete     bool
	scanCancel       context.CancelFunc
	enrichDone       chan struct{}
	saveTimer        *time.Timer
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
	handler := media.NewHandler(cache)
	prefetcher := media.NewPrefetcher(handler, 4)

	return &App{
		store:            store,
		history:          session.NewHistory(),
		cache:            cache,
		mediaHandler:     handler,
		prefetcher:       prefetcher,
		states:           make(map[string]session.PhotoState),
		burstThresholdMs: burst.DefaultThresholdMs,
	}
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

// OpenFolder scans dir immediately, restores cached session state, and enriches EXIF in background.
func (a *App) OpenFolder(dir string) (FolderSnapshot, error) {
	return a.openFolderInternal(dir, true, false)
}

// OpenTutorialSample generates (if needed) and opens a clean 3-burst sports culling sandbox.
func (a *App) OpenTutorialSample() (FolderSnapshot, error) {
	dir, err := tutorial.EnsureSampleFolder(a.store.BaseDir())
	if err != nil {
		return FolderSnapshot{}, err
	}
	_ = a.store.DeleteSession(dir)
	return a.openFolderInternal(dir, false, true)
}

func (a *App) openFolderInternal(dir string, recordRecent bool, isTutorial bool) (FolderSnapshot, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return FolderSnapshot{}, errors.New("folder path is empty")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return FolderSnapshot{}, err
	}
	if !info.IsDir() {
		dir = filepath.Dir(dir)
	}
	absDir, err := filepath.Abs(dir)
	if err == nil {
		dir = absDir
	}

	// Flush any previous session before switching
	a.FlushSession()

	photos, err := scanner.QuickScan(dir)
	if err != nil {
		return FolderSnapshot{}, err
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
	a.folderPath = dir
	a.photos = photos
	a.bursts = initialBursts
	a.states = cloneStates(sessData.States)
	a.burstThresholdMs = sessData.BurstThresholdMs
	a.lastPhotoID = sessData.LastPhotoID
	a.metaComplete = len(photos) == 0
	doneCh := make(chan struct{})
	a.enrichDone = doneCh
	a.history.Clear()
	a.cache.Clear()
	a.mu.Unlock()

	a.mediaHandler.SetPhotos(photos)
	a.prefetcher.SetPhotos(photos)
	if len(photos) > 0 {
		a.prefetcher.SetActive(0)
	}

	if recordRecent {
		_ = a.store.TouchRecent(dir, len(photos))
	}

	snapshot := FolderSnapshot{
		FolderPath:       dir,
		SessionGen:       gen,
		Photos:           photos,
		Bursts:           initialBursts,
		States:           cloneStates(sessData.States),
		BurstThresholdMs: sessData.BurstThresholdMs,
		LastPhotoID:      sessData.LastPhotoID,
		CanUndo:          false,
		CanRedo:          false,
		MetaComplete:     len(photos) == 0,
		IsTutorialSample: isTutorial,
	}

	if len(photos) == 0 {
		close(doneCh)
		return snapshot, nil
	}

	// Background worker pool for EXIF & embedded JPEG preview offset discovery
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
			if done == total || now.Sub(lastEmit) >= 80*time.Millisecond {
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
		a.photos = enriched
		a.bursts = reclustered
		a.metaComplete = true
		statesCopy := cloneStates(a.states)
		canUndo := a.history.CanUndo()
		canRedo := a.history.CanRedo()
		folder := a.folderPath
		lastID := a.lastPhotoID
		a.mu.Unlock()

		a.mediaHandler.SetPhotos(enriched)
		a.prefetcher.SetPhotos(enriched)
		a.prefetcher.SetActive(0)

		a.emit("scan:complete", FolderSnapshot{
			FolderPath:       folder,
			SessionGen:       sessionGen,
			Photos:           enriched,
			Bursts:           reclustered,
			States:           statesCopy,
			BurstThresholdMs: currentThreshold,
			LastPhotoID:      lastID,
			CanUndo:          canUndo,
			CanRedo:          canRedo,
			MetaComplete:     true,
			IsTutorialSample: isTutorial,
		})
	}(scanCtx, gen, sessData.BurstThresholdMs, photos, doneCh)

	return snapshot, nil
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

// ReclusterBursts updates burst sensitivity threshold and returns recomputed groups.
func (a *App) ReclusterBursts(thresholdMs int64) []burst.BurstGroup {
	if thresholdMs <= 0 {
		thresholdMs = burst.DefaultThresholdMs
	}
	a.mu.Lock()
	a.burstThresholdMs = thresholdMs
	reclustered := burst.Cluster(a.photos, thresholdMs)
	a.bursts = reclustered
	a.mu.Unlock()

	a.scheduleSave()
	return reclustered
}

// SetMark updates the pick/reject mark for a single photo.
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
		res := a.buildMutationResultLocked("", 0, "")
		a.mu.Unlock()
		return res
	}

	before := map[string]session.PhotoState{photoID: prev}
	after := map[string]session.PhotoState{photoID: next}
	applyPhotoState(a.states, photoID, next)
	a.lastPhotoID = photoID
	a.history.Record("mark", before, after)
	res := a.buildMutationResultLocked("", 1, "")
	a.mu.Unlock()

	a.scheduleSave()
	return res
}

// SetRating updates the 0-5 star rating for a single photo.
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
		res := a.buildMutationResultLocked("", 0, "")
		a.mu.Unlock()
		return res
	}

	before := map[string]session.PhotoState{photoID: prev}
	after := map[string]session.PhotoState{photoID: next}
	applyPhotoState(a.states, photoID, next)
	a.lastPhotoID = photoID
	a.history.Record("rating", before, after)
	res := a.buildMutationResultLocked("", 1, "")
	a.mu.Unlock()

	a.scheduleSave()
	return res
}

// KeepPicksRejectRest keeps picked photos in burstID, marks all non-picked photos in that burst as reject,
// and returns the first photo ID of the next burst.
func (a *App) KeepPicksRejectRest(burstID string) MutationResult {
	a.mu.Lock()
	b, nextFirstID := a.findBurstLocked(burstID)
	if b == nil {
		res := a.buildMutationResultLocked("", 0, "未找到对应连拍组")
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
		res := a.buildMutationResultLocked("", 0, "当前连拍组尚未标选任何照片，请先按 E 挑选至少 1 张")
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
		applyPhotoState(a.states, pid, nxt)
		affected++
	}
	if affected > 0 {
		a.history.Record("keep_picks_reject_rest", before, after)
	}
	if nextFirstID != "" {
		a.lastPhotoID = nextFirstID
	}
	res := a.buildMutationResultLocked(nextFirstID, affected, "")
	a.mu.Unlock()

	if affected > 0 {
		a.scheduleSave()
	}
	return res
}

// RejectBurst marks every photo in burstID as reject and returns the first photo ID of the next burst.
func (a *App) RejectBurst(burstID string) MutationResult {
	a.mu.Lock()
	b, nextFirstID := a.findBurstLocked(burstID)
	if b == nil {
		res := a.buildMutationResultLocked("", 0, "未找到对应连拍组")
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
		applyPhotoState(a.states, pid, nxt)
		affected++
	}
	if affected > 0 {
		a.history.Record("reject_burst", before, after)
	}
	if nextFirstID != "" {
		a.lastPhotoID = nextFirstID
	}
	res := a.buildMutationResultLocked(nextFirstID, affected, "")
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
		res := a.buildMutationResultLocked("", 0, "")
		a.mu.Unlock()
		return res
	}

	before := cloneStates(a.states)
	after := make(map[string]session.PhotoState, len(before))
	for pid := range before {
		after[pid] = session.PhotoState{}
	}
	a.states = make(map[string]session.PhotoState)
	a.history.Record("clear_all", before, after)
	res := a.buildMutationResultLocked("", len(before), "")
	a.mu.Unlock()

	a.scheduleSave()
	return res
}

// Undo reverts the last mark/rating/batch mutation.
func (a *App) Undo() MutationResult {
	a.mu.Lock()
	label, ok := a.history.Undo(a.states)
	affected := 0
	if ok {
		affected = 1
	}
	res := a.buildMutationResultLocked("", affected, label)
	a.mu.Unlock()

	if ok {
		a.scheduleSave()
	}
	return res
}

// Redo reapplies the next undone mutation.
func (a *App) Redo() MutationResult {
	a.mu.Lock()
	label, ok := a.history.Redo(a.states)
	affected := 0
	if ok {
		affected = 1
	}
	res := a.buildMutationResultLocked("", affected, label)
	a.mu.Unlock()

	if ok {
		a.scheduleSave()
	}
	return res
}

// NotifyActivePhoto updates last active photo cursor and triggers predictive backend prefetching.
func (a *App) NotifyActivePhoto(index int, direction int) {
	a.mu.Lock()
	if index >= 0 && index < len(a.photos) {
		a.lastPhotoID = a.photos[index].ID
	}
	a.mu.Unlock()

	a.prefetcher.SetActive(index)
}

// PreviewSettlement calculates a zero-side-effect dry-run summary for the settlement request.
func (a *App) PreviewSettlement(req settle.SettleRequest) (settle.SettlePreview, error) {
	a.mu.RLock()
	photos := make([]scanner.LogicalPhoto, len(a.photos))
	copy(photos, a.photos)
	states := cloneStates(a.states)
	a.mu.RUnlock()

	return settle.DryRun(photos, states, req), nil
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

	// If move_split moved files on disk, refresh directory snapshot so UI stays consistent.
	if req.Mode == settle.ModeMoveSplit {
		a.mu.RLock()
		folder := a.folderPath
		a.mu.RUnlock()
		if folder != "" && gen > 0 {
			if snap, reloadErr := a.OpenFolder(folder); reloadErr == nil {
				a.emit("scan:complete", snap)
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
	a.saveTimer = time.AfterFunc(300*time.Millisecond, func() {
		a.FlushSession()
	})
}

func (a *App) findBurstLocked(burstID string) (*burst.BurstGroup, string) {
	for i := range a.bursts {
		if a.bursts[i].ID == burstID {
			var nextFirst string
			if i+1 < len(a.bursts) && len(a.bursts[i+1].PhotoIDs) > 0 {
				nextFirst = a.bursts[i+1].PhotoIDs[0]
			}
			return &a.bursts[i], nextFirst
		}
	}
	return nil, ""
}

func (a *App) buildMutationResultLocked(nextPhotoID string, affected int, msg string) MutationResult {
	return MutationResult{
		States:        cloneStates(a.states),
		CanUndo:       a.history.CanUndo(),
		CanRedo:       a.history.CanRedo(),
		NextPhotoID:   nextPhotoID,
		AffectedCount: affected,
		Message:       msg,
	}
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
