package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"fuckburstmode/internal/burst"
	"fuckburstmode/internal/rawparse"
	"fuckburstmode/internal/scanner"
	"fuckburstmode/internal/session"
	"fuckburstmode/internal/settle"
)

func TestMillionPhotosScale(t *testing.T) {
	const totalPhotos = 1_000_000
	const burstSize = 8

	store := session.NewStoreWithDir(t.TempDir())
	app := NewAppWithStore(store)
	defer app.shutdown(context.Background())

	tBuild := time.Now()
	const sharedDir = `F:\MassiveShoot`
	photos := make([]scanner.LogicalPhoto, totalPhotos)
	baseTs := int64(1760000000000)

	for i := 0; i < totalPhotos; i++ {
		burstIdx := i / burstSize
		frameIdx := i % burstSize
		ts := baseTs + int64(burstIdx)*5000 + int64(frameIdx)*100
		id := fmt.Sprintf("p%07d", i)
		photos[i] = scanner.LogicalPhoto{
			ID:         id,
			BaseName:   id,
			Dir:        sharedDir,
			RawPath:    sharedDir + `\` + id + `.ARW`,
			JpgPath:    sharedDir + `\` + id + `.JPG`,
			HasRaw:     true,
			HasJpg:     true,
			RawFormat:  rawparse.FormatARW,
			RawSize:    35_000_000,
			JpgSize:    8_000_000,
			ModTimeMs:  ts,
			MetaLoaded: true,
			Meta: rawparse.PhotoMeta{
				Format:      rawparse.FormatARW,
				TimestampMs: ts,
				Make:        "SONY",
				Model:       "ILCE-9M3",
			},
		}
	}
	t.Logf("Constructed %d RAW+JPG pairs in %v", totalPhotos, time.Since(tBuild))

	tCluster := time.Now()
	groups := burst.Cluster(photos, 650)
	clusterDur := time.Since(tCluster)
	t.Logf("Clustered %d photos into %d bursts in %v", totalPhotos, len(groups), clusterDur)
	if len(groups) != totalPhotos/burstSize {
		t.Fatalf("expected %d bursts, got %d", totalPhotos/burstSize, len(groups))
	}

	tInstall := time.Now()
	app.mu.Lock()
	app.folderPath = sharedDir
	app.installIndexLocked(photos, groups)
	app.dataVersion = 1
	app.mu.Unlock()
	t.Logf("Installed single-source index in %v", time.Since(tInstall))

	// 1. Burst window at #62,500 (middle of 125,000 bursts)
	t0 := time.Now()
	bw := app.GetBurstWindow(62_500, 40)
	dBurstWin := time.Since(t0)
	if len(bw.Items) != 40 || bw.Total != totalPhotos/burstSize {
		t.Fatalf("unexpected burst window: len=%d total=%d", len(bw.Items), bw.Total)
	}
	t.Logf("GetBurstWindow(62500, 40): %v", dBurstWin)
	if dBurstWin > 5*time.Millisecond {
		t.Fatalf("GetBurstWindow too slow at 1M scale: %v", dBurstWin)
	}

	// 2. Photo window at the very end (#999,950 .. #999,999)
	t0 = time.Now()
	pw := app.GetPhotoWindow("all", "", 999_950, 50)
	dPhotoWin := time.Since(t0)
	if len(pw.Items) != 50 || pw.Total != totalPhotos {
		t.Fatalf("unexpected photo window: len=%d total=%d", len(pw.Items), pw.Total)
	}
	t.Logf("GetPhotoWindow(all, 999950, 50): %v", dPhotoWin)
	if dPhotoWin > 5*time.Millisecond {
		t.Fatalf("GetPhotoWindow too slow at 1M scale: %v", dPhotoWin)
	}

	// 3. StepPhoto & StepBurst & SetMark & KeepPicksRejectRest & Undo & Redo near #999,960
	targetID := pw.Items[10].Photo.ID
	t0 = time.Now()
	stepped, err := app.StepPhoto(targetID, 1, "all")
	dStep := time.Since(t0)
	if err != nil || stepped.Index != 999_961 {
		t.Fatalf("StepPhoto failed: %+v err=%v", stepped, err)
	}
	t.Logf("StepPhoto(@999960): %v", dStep)

	t0 = time.Now()
	markRes := app.SetMark(targetID, string(session.MarkPick))
	dMark := time.Since(t0)
	if markRes.PickedCount != 1 || len(markRes.Changed) != 1 {
		t.Fatalf("unexpected mark delta: %+v", markRes)
	}
	t.Logf("SetMark(@999960): %v (delta size=%d)", dMark, len(markRes.Changed))

	burstID := pw.Items[10].BurstID
	t0 = time.Now()
	keepRes := app.KeepPicksRejectRest(burstID)
	dKeep := time.Since(t0)
	if keepRes.AffectedCount != burstSize-1 {
		t.Fatalf("expected %d rejected, got %d", burstSize-1, keepRes.AffectedCount)
	}
	t.Logf("KeepPicksRejectRest(@999960): %v (rejected=%d)", dKeep, keepRes.AffectedCount)

	t0 = time.Now()
	app.Undo()
	dUndo := time.Since(t0)
	t0 = time.Now()
	app.Redo()
	dRedo := time.Since(t0)
	t.Logf("Undo: %v, Redo: %v", dUndo, dRedo)

	// 4. Dry-run settlement preview across all 1,000,000 pairs
	t0 = time.Now()
	preview, err := app.PreviewSettlement(settle.SettleRequest{
		Mode:       settle.ModeCopyPicks,
		TargetDir:  t.TempDir(),
		BundleMode: settle.BundleBoth,
	})
	dDry := time.Since(t0)
	if err != nil || preview.PickedPhotos != 1 || preview.RawFiles != 1 || preview.JpgFiles != 1 {
		t.Fatalf("unexpected 1M DryRun preview: %+v err=%v", preview, err)
	}
	t.Logf("PreviewSettlement(1M pairs): %v (saved=%.4f%%)", dDry, preview.SavedPercent)
}
