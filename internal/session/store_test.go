package session

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestStoreSessionPersistenceAndSourceUntouched(t *testing.T) {
	configDir := t.TempDir()
	photoDir := t.TempDir()
	store := NewStoreWithDir(configDir)

	// Load non-existent session returns empty initialized SessionData.
	loaded, err := store.LoadSession(photoDir)
	if err != nil {
		t.Fatalf("LoadSession empty failed: %v", err)
	}
	if loaded.FolderPath != filepath.Clean(photoDir) {
		t.Fatalf("FolderPath = %q, want %q", loaded.FolderPath, filepath.Clean(photoDir))
	}
	if loaded.States == nil || len(loaded.States) != 0 {
		t.Fatalf("expected empty initialized States map, got %#v", loaded.States)
	}

	// Save session with marks and ratings.
	loaded.BurstThresholdMs = 750
	loaded.LastPhotoID = "p002"
	loaded.States["p001"] = PhotoState{Mark: MarkPick, Rating: 5}
	loaded.States["p002"] = PhotoState{Mark: MarkReject, Rating: 1}

	if err := store.SaveSession(loaded); err != nil {
		t.Fatalf("SaveSession failed: %v", err)
	}

	// Verify source photo directory remained completely empty.
	entries, err := os.ReadDir(photoDir)
	if err != nil {
		t.Fatalf("ReadDir(photoDir) failed: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("source photo directory was modified: %v", entries)
	}

	// Reload and verify data + no leftover temp files.
	reloaded, err := store.LoadSession(photoDir)
	if err != nil {
		t.Fatalf("LoadSession reload failed: %v", err)
	}
	if reloaded.BurstThresholdMs != 750 || reloaded.LastPhotoID != "p002" {
		t.Fatalf("unexpected metadata: %+v", reloaded)
	}
	if reloaded.UpdatedAt == 0 {
		t.Fatalf("expected UpdatedAt to be populated")
	}
	if reloaded.States["p001"] != (PhotoState{Mark: MarkPick, Rating: 5}) {
		t.Fatalf("p001 state mismatch: %+v", reloaded.States["p001"])
	}
	if reloaded.States["p002"] != (PhotoState{Mark: MarkReject, Rating: 1}) {
		t.Fatalf("p002 state mismatch: %+v", reloaded.States["p002"])
	}

	sessionFiles, err := os.ReadDir(filepath.Join(configDir, sessionsDirName))
	if err != nil {
		t.Fatalf("ReadDir(sessions) failed: %v", err)
	}
	if len(sessionFiles) != 1 {
		t.Fatalf("expected exactly 1 session file, got %d", len(sessionFiles))
	}
}

func TestStoreRecentFoldersLimitAndDeduplication(t *testing.T) {
	store := NewStoreWithDir(t.TempDir())

	recent, err := store.ListRecent()
	if err != nil {
		t.Fatalf("ListRecent empty failed: %v", err)
	}
	if len(recent) != 0 {
		t.Fatalf("expected 0 recent entries, got %d", len(recent))
	}

	// Add 12 folders; only latest 10 should remain.
	folders := make([]string, 12)
	for i := 0; i < 12; i++ {
		folders[i] = filepath.Join(t.TempDir(), fmt.Sprintf("shoot_%02d", i))
		if err := store.TouchRecent(folders[i], i+10); err != nil {
			t.Fatalf("TouchRecent(%d) failed: %v", i, err)
		}
		time.Sleep(2 * time.Millisecond)
	}

	recent, err = store.ListRecent()
	if err != nil {
		t.Fatalf("ListRecent failed: %v", err)
	}
	if len(recent) != 10 {
		t.Fatalf("expected 10 recent entries, got %d", len(recent))
	}
	if recent[0].Path != filepath.Clean(folders[11]) || recent[0].PhotoCount != 21 {
		t.Fatalf("most recent entry mismatch: %+v", recent[0])
	}

	// Touching an existing entry moves it to front without duplicating.
	if err := store.TouchRecent(folders[5], 99); err != nil {
		t.Fatalf("TouchRecent existing failed: %v", err)
	}
	recent, err = store.ListRecent()
	if err != nil {
		t.Fatalf("ListRecent failed: %v", err)
	}
	if len(recent) != 10 {
		t.Fatalf("expected 10 entries after re-touch, got %d", len(recent))
	}
	if recent[0].Path != filepath.Clean(folders[5]) || recent[0].PhotoCount != 99 {
		t.Fatalf("expected folders[5] at front with count 99, got %+v", recent[0])
	}
}

func TestStoreConcurrentAccess(t *testing.T) {
	store := NewStoreWithDir(t.TempDir())
	photoDir := t.TempDir()

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			s := SessionData{
				FolderPath: photoDir,
				States: map[string]PhotoState{
					fmt.Sprintf("id-%d", n): {Mark: MarkPick, Rating: 4},
				},
			}
			if err := store.SaveSession(s); err != nil {
				t.Errorf("concurrent SaveSession failed: %v", err)
			}
			if _, err := store.LoadSession(photoDir); err != nil {
				t.Errorf("concurrent LoadSession failed: %v", err)
			}
		}(i)
	}
	wg.Wait()
}

func TestHistoryUndoRedoSingleAndBatch(t *testing.T) {
	h := NewHistory()
	states := map[string]PhotoState{}

	if h.CanUndo() || h.CanRedo() {
		t.Fatalf("new history should not allow undo or redo")
	}

	// Step 1: Single photo pick.
	before1 := map[string]PhotoState{"p1": states["p1"]}
	states["p1"] = PhotoState{Mark: MarkPick, Rating: 3}
	after1 := map[string]PhotoState{"p1": states["p1"]}
	h.Record("pick p1", before1, after1)

	// Step 2: Batch reject p2 and p3, update p1 rating.
	before2 := map[string]PhotoState{
		"p1": states["p1"],
		"p2": states["p2"],
		"p3": states["p3"],
	}
	states["p1"] = PhotoState{Mark: MarkPick, Rating: 5}
	states["p2"] = PhotoState{Mark: MarkReject}
	states["p3"] = PhotoState{Mark: MarkReject}
	after2 := map[string]PhotoState{
		"p1": states["p1"],
		"p2": states["p2"],
		"p3": states["p3"],
	}
	h.Record("batch cull", before2, after2)

	// External mutation of input map must not affect recorded history.
	after2["p1"] = PhotoState{Mark: MarkReject, Rating: 1}

	if !h.CanUndo() || h.CanRedo() {
		t.Fatalf("expected CanUndo=true, CanRedo=false")
	}

	// Undo batch step.
	label, changed := h.Undo(states)
	if !changed || label != "batch cull" {
		t.Fatalf("Undo batch = (%q, %v), want (%q, true)", label, changed, "batch cull")
	}
	if states["p1"] != (PhotoState{Mark: MarkPick, Rating: 3}) {
		t.Fatalf("p1 after undo batch = %+v", states["p1"])
	}
	if _, ok := states["p2"]; ok {
		t.Fatalf("expected p2 removed after undo batch, got %+v", states["p2"])
	}
	if _, ok := states["p3"]; ok {
		t.Fatalf("expected p3 removed after undo batch, got %+v", states["p3"])
	}

	// Undo single step.
	label, changed = h.Undo(states)
	if !changed || label != "pick p1" {
		t.Fatalf("Undo single = (%q, %v), want (%q, true)", label, changed, "pick p1")
	}
	if len(states) != 0 {
		t.Fatalf("expected empty states after full undo, got %#v", states)
	}
	if h.CanUndo() || !h.CanRedo() {
		t.Fatalf("expected CanUndo=false, CanRedo=true")
	}

	// Redo single step.
	label, changed = h.Redo(states)
	if !changed || label != "pick p1" {
		t.Fatalf("Redo single = (%q, %v)", label, changed)
	}
	if states["p1"] != (PhotoState{Mark: MarkPick, Rating: 3}) {
		t.Fatalf("p1 after redo single = %+v", states["p1"])
	}

	// Recording a new action while redo branch exists must discard redo tail.
	before3 := map[string]PhotoState{"p4": states["p4"]}
	states["p4"] = PhotoState{Mark: MarkPick}
	after3 := map[string]PhotoState{"p4": states["p4"]}
	h.Record("pick p4", before3, after3)

	if h.CanRedo() {
		t.Fatalf("expected CanRedo=false after branching record")
	}

	// Undo new action, then redo it.
	label, changed = h.Undo(states)
	if !changed || label != "pick p4" {
		t.Fatalf("Undo p4 = (%q, %v)", label, changed)
	}
	if _, ok := states["p4"]; ok {
		t.Fatalf("expected p4 deleted on undo")
	}
	label, changed = h.Redo(states)
	if !changed || label != "pick p4" || states["p4"].Mark != MarkPick {
		t.Fatalf("Redo p4 failed: (%q, %v) state=%+v", label, changed, states["p4"])
	}

	h.Clear()
	if h.CanUndo() || h.CanRedo() {
		t.Fatalf("expected empty history after Clear")
	}
}
