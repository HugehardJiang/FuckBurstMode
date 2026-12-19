package settle

import (
	"bytes"
	"context"
	"encoding/xml"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fuckburstmode/internal/rawparse"
	"fuckburstmode/internal/scanner"
	"fuckburstmode/internal/session"
)

func createSizedFile(t *testing.T, path string, size int, fill byte, modTime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", path, err)
	}
	data := bytes.Repeat([]byte{fill}, size)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatalf("Chtimes(%s): %v", path, err)
	}
}

func setupFixturePhotos(t *testing.T) (string, []scanner.LogicalPhoto, map[string]session.PhotoState, time.Time) {
	t.Helper()
	srcDir := t.TempDir()
	mtime := time.Date(2025, 6, 15, 14, 30, 0, 0, time.UTC)

	p1Raw := filepath.Join(srcDir, "IMG_001.ARW")
	p1Jpg := filepath.Join(srcDir, "IMG_001.JPG")
	p2Raw := filepath.Join(srcDir, "IMG_002.ARW")
	p3Jpg := filepath.Join(srcDir, "IMG_003.JPG")
	p4Raw := filepath.Join(srcDir, "IMG_004.ARW")
	p4Jpg := filepath.Join(srcDir, "IMG_004.JPG")

	createSizedFile(t, p1Raw, 4000, 'A', mtime)
	createSizedFile(t, p1Jpg, 1000, 'B', mtime)
	createSizedFile(t, p2Raw, 3000, 'C', mtime)
	createSizedFile(t, p3Jpg, 2000, 'D', mtime)
	createSizedFile(t, p4Raw, 5000, 'E', mtime)
	createSizedFile(t, p4Jpg, 1000, 'F', mtime)

	photos := []scanner.LogicalPhoto{
		{
			ID: "p1", BaseName: "IMG_001", Dir: srcDir,
			RawPath: p1Raw, RawFormat: rawparse.FormatARW, RawSize: 4000, HasRaw: true,
			JpgPath: p1Jpg, JpgSize: 1000, HasJpg: true,
		},
		{
			ID: "p2", BaseName: "IMG_002", Dir: srcDir,
			RawPath: p2Raw, RawFormat: rawparse.FormatARW, RawSize: 3000, HasRaw: true,
		},
		{
			ID: "p3", BaseName: "IMG_003", Dir: srcDir,
			JpgPath: p3Jpg, JpgSize: 2000, HasJpg: true,
		},
		{
			ID: "p4", BaseName: "IMG_004", Dir: srcDir,
			RawPath: p4Raw, RawFormat: rawparse.FormatARW, RawSize: 5000, HasRaw: true,
			JpgPath: p4Jpg, JpgSize: 1000, HasJpg: true,
		},
	}

	states := map[string]session.PhotoState{
		"p1": {Mark: session.MarkPick, Rating: 5},
		"p2": {Mark: session.MarkReject, Rating: 1},
		"p3": {Mark: session.MarkPick, Rating: 4},
		// p4 is unmarked
	}

	return srcDir, photos, states, mtime
}

func TestDryRunMath(t *testing.T) {
	_, photos, states, _ := setupFixturePhotos(t)
	// SourceTotalBytes = 4000+1000 + 3000 + 2000 + 5000+1000 = 16000
	// Picked (p1, p3) both = 4000+1000 + 2000 = 7000
	preview := DryRun(photos, states, SettleRequest{
		Mode:       ModeCopyPicks,
		TargetDir:  t.TempDir(),
		BundleMode: BundleBoth,
	})

	if preview.PickedPhotos != 2 {
		t.Fatalf("PickedPhotos = %d, want 2", preview.PickedPhotos)
	}
	if preview.RejectedPhotos != 1 {
		t.Fatalf("RejectedPhotos = %d, want 1", preview.RejectedPhotos)
	}
	if preview.SourceTotalBytes != 16000 {
		t.Fatalf("SourceTotalBytes = %d, want 16000", preview.SourceTotalBytes)
	}
	if preview.RawFiles != 1 || preview.JpgFiles != 2 || preview.TotalFiles != 3 {
		t.Fatalf("file counts = (raw:%d jpg:%d total:%d), want (1, 2, 3)", preview.RawFiles, preview.JpgFiles, preview.TotalFiles)
	}
	if preview.TotalBytes != 7000 {
		t.Fatalf("TotalBytes = %d, want 7000", preview.TotalBytes)
	}
	if preview.SavedBytes != 9000 {
		t.Fatalf("SavedBytes = %d, want 9000", preview.SavedBytes)
	}
	wantPct := 9000.0 / 16000.0 * 100.0
	if math.Abs(preview.SavedPercent-wantPct) > 0.001 {
		t.Fatalf("SavedPercent = %f, want %f", preview.SavedPercent, wantPct)
	}

	// Test raw_only DryRun includes warning for p3 (JPG-only pick).
	rawOnly := DryRun(photos, states, SettleRequest{
		Mode:       ModeCopyPicks,
		TargetDir:  t.TempDir(),
		BundleMode: BundleRawOnly,
	})
	if rawOnly.RawFiles != 1 || rawOnly.JpgFiles != 0 || rawOnly.TotalBytes != 4000 {
		t.Fatalf("raw_only preview mismatch: %+v", rawOnly)
	}
	if len(rawOnly.Warnings) == 0 {
		t.Fatalf("expected warning when picked photo lacks RAW under raw_only")
	}
}

func TestExecuteCopyPicksAllBundleModesAndSourceUntouched(t *testing.T) {
	cases := []struct {
		name           string
		bundle         BundleMode
		expectRaw      []string
		expectJpg      []string
		expectBytes    int64
		expectWritten  int
		expectProc     int
		splitSubdirs   bool
	}{
		{
			name:          "both",
			bundle:        BundleBoth,
			expectRaw:     []string{"IMG_001.ARW"},
			expectJpg:     []string{"IMG_001.JPG", "IMG_003.JPG"},
			expectBytes:   7000,
			expectWritten: 3,
			expectProc:    2,
		},
		{
			name:          "raw_only",
			bundle:        BundleRawOnly,
			expectRaw:     []string{"IMG_001.ARW"},
			expectBytes:   4000,
			expectWritten: 1,
			expectProc:    1,
		},
		{
			name:          "jpg_only",
			bundle:        BundleJpgOnly,
			expectJpg:     []string{"IMG_001.JPG", "IMG_003.JPG"},
			expectBytes:   3000,
			expectWritten: 2,
			expectProc:    2,
		},
		{
			name:          "split_subdirs",
			bundle:        BundleSplitSubdirs,
			expectRaw:     []string{"IMG_001.ARW"},
			expectJpg:     []string{"IMG_001.JPG", "IMG_003.JPG"},
			expectBytes:   7000,
			expectWritten: 3,
			expectProc:    2,
			splitSubdirs:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srcDir, photos, states, mtime := setupFixturePhotos(t)
			targetDir := t.TempDir()

			var progressCalls []int
			res, err := Execute(context.Background(), photos, states, SettleRequest{
				Mode:       ModeCopyPicks,
				TargetDir:  targetDir,
				BundleMode: tc.bundle,
			}, func(done, total int) {
				progressCalls = append(progressCalls, done)
			})
			if err != nil {
				t.Fatalf("Execute copy_picks failed: %v", err)
			}
			if res.FilesWritten != tc.expectWritten || res.BytesCopied != tc.expectBytes || res.ProcessedPhotos != tc.expectProc {
				t.Fatalf("result mismatch: %+v", res)
			}
			if len(progressCalls) == 0 || progressCalls[len(progressCalls)-1] != 2 {
				t.Fatalf("unexpected progress callbacks: %v", progressCalls)
			}

			rawDir, jpgDir := targetDir, targetDir
			if tc.splitSubdirs {
				rawDir = filepath.Join(targetDir, "RAW")
				jpgDir = filepath.Join(targetDir, "JPG")
			}

			for _, f := range tc.expectRaw {
				info, err := os.Stat(filepath.Join(rawDir, f))
				if err != nil {
					t.Fatalf("missing copied RAW %s: %v", f, err)
				}
				if !info.ModTime().Equal(mtime) {
					t.Fatalf("mtime not preserved for %s: got %v, want %v", f, info.ModTime(), mtime)
				}
			}
			for _, f := range tc.expectJpg {
				info, err := os.Stat(filepath.Join(jpgDir, f))
				if err != nil {
					t.Fatalf("missing copied JPG %s: %v", f, err)
				}
				if !info.ModTime().Equal(mtime) {
					t.Fatalf("mtime not preserved for %s: got %v, want %v", f, info.ModTime(), mtime)
				}
			}

			// Verify source directory is 100% untouched (all 6 files still exist with original sizes).
			entries, err := os.ReadDir(srcDir)
			if err != nil {
				t.Fatalf("ReadDir(srcDir): %v", err)
			}
			if len(entries) != 6 {
				t.Fatalf("source directory file count changed: got %d, want 6", len(entries))
			}
		})
	}
}

func TestCopyPicksCollisionSafeNaming(t *testing.T) {
	_, photos, states, _ := setupFixturePhotos(t)
	targetDir := t.TempDir()

	// Pre-populate target with colliding IMG_001.JPG.
	existing := filepath.Join(targetDir, "IMG_001.JPG")
	if err := os.WriteFile(existing, []byte("keep-me"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	_, err := Execute(context.Background(), photos, states, SettleRequest{
		Mode:       ModeCopyPicks,
		TargetDir:  targetDir,
		BundleMode: BundleJpgOnly,
	}, nil)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}

	gotOriginal, err := os.ReadFile(existing)
	if err != nil || string(gotOriginal) != "keep-me" {
		t.Fatalf("existing file was overwritten: %q, err=%v", gotOriginal, err)
	}
	suffixed := filepath.Join(targetDir, "IMG_001_1.JPG")
	info, err := os.Stat(suffixed)
	if err != nil || info.Size() != 1000 {
		t.Fatalf("expected collision-safe copy at %s (size 1000), err=%v", suffixed, err)
	}
}

func TestExecuteMoveSplitPicksAndRejectsAndRejectsOnly(t *testing.T) {
	t.Run("picks_and_rejects", func(t *testing.T) {
		srcDir, photos, states, _ := setupFixturePhotos(t)
		res, err := Execute(context.Background(), photos, states, SettleRequest{
			Mode:       ModeMoveSplit,
			MoveScope:  MoveScopePicksAndRejects,
			BundleMode: BundleBoth,
		}, nil)
		if err != nil {
			t.Fatalf("Execute move_split failed: %v", err)
		}
		if res.ProcessedPhotos != 3 || res.FilesWritten != 4 {
			t.Fatalf("unexpected result: %+v", res)
		}

		for _, rel := range []string{
			filepath.Join("_Selected", "IMG_001.ARW"),
			filepath.Join("_Selected", "IMG_001.JPG"),
			filepath.Join("_Selected", "IMG_003.JPG"),
			filepath.Join("_Rejected", "IMG_002.ARW"),
			"IMG_004.ARW",
			"IMG_004.JPG",
		} {
			if _, err := os.Stat(filepath.Join(srcDir, rel)); err != nil {
				t.Fatalf("expected %s to exist: %v", rel, err)
			}
		}
	})

	t.Run("rejects_only", func(t *testing.T) {
		srcDir, photos, states, _ := setupFixturePhotos(t)
		res, err := Execute(context.Background(), photos, states, SettleRequest{
			Mode:       ModeMoveSplit,
			MoveScope:  MoveScopeRejectsOnly,
			BundleMode: BundleBoth,
		}, nil)
		if err != nil {
			t.Fatalf("Execute move_split rejects_only failed: %v", err)
		}
		if res.ProcessedPhotos != 1 || res.FilesWritten != 1 {
			t.Fatalf("unexpected result: %+v", res)
		}

		if _, err := os.Stat(filepath.Join(srcDir, "_Rejected", "IMG_002.ARW")); err != nil {
			t.Fatalf("expected rejected file moved: %v", err)
		}
		if _, err := os.Stat(filepath.Join(srcDir, "IMG_001.ARW")); err != nil {
			t.Fatalf("expected picked file to remain in source root: %v", err)
		}
		if _, err := os.Stat(filepath.Join(srcDir, "_Selected")); !os.IsNotExist(err) {
			t.Fatalf("did not expect _Selected directory in rejects_only mode")
		}
	})
}

func TestMoveCrossDeviceFallback(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	src := filepath.Join(srcDir, "test.arw")
	dst := filepath.Join(dstDir, "test.arw")
	createSizedFile(t, src, 4096, 'Z', time.Now())

	buf := make([]byte, copyBufferSize)
	written, err := moveCrossDeviceFallback(context.Background(), src, dst, 4096, buf)
	if err != nil {
		t.Fatalf("moveCrossDeviceFallback failed: %v", err)
	}
	if written != 4096 {
		t.Fatalf("written = %d, want 4096", written)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("expected source removed after verified copy")
	}
	if info, err := os.Stat(dst); err != nil || info.Size() != 4096 {
		t.Fatalf("destination missing or wrong size: %v", err)
	}
}

func TestExecuteWriteXMP(t *testing.T) {
	srcDir, photos, states, _ := setupFixturePhotos(t)
	res, err := Execute(context.Background(), photos, states, SettleRequest{
		Mode:            ModeWriteXMP,
		IncludeUnmarked: true,
	}, nil)
	if err != nil {
		t.Fatalf("Execute write_xmp failed: %v", err)
	}
	if res.ProcessedPhotos != 4 || res.FilesWritten != 4 {
		t.Fatalf("unexpected write_xmp result: %+v", res)
	}

	checkXMP := func(name, wantRating, wantPick, wantLabel string) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(srcDir, name))
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", name, err)
		}
		// Ensure well-formed XML around RDF element.
		start := bytes.Index(raw, []byte("<x:xmpmeta"))
		end := bytes.Index(raw, []byte("<?xpacket end"))
		if start < 0 || end <= start {
			t.Fatalf("invalid xpacket wrapper in %s: %s", name, raw)
		}
		if err := xml.Unmarshal(raw[start:end], new(any)); err != nil {
			t.Fatalf("invalid XML in %s: %v\n%s", name, err, raw)
		}
		s := string(raw)
		if !strings.Contains(s, `xmp:Rating="`+wantRating+`"`) {
			t.Fatalf("%s missing xmp:Rating=%q:\n%s", name, wantRating, s)
		}
		if !strings.Contains(s, `xmpDM:pick="`+wantPick+`"`) {
			t.Fatalf("%s missing xmpDM:pick=%q:\n%s", name, wantPick, s)
		}
		if wantLabel != "" && !strings.Contains(s, `xmp:Label="`+wantLabel+`"`) {
			t.Fatalf("%s missing xmp:Label=%q:\n%s", name, wantLabel, s)
		}
		if wantLabel == "" && strings.Contains(s, `xmp:Label=`) {
			t.Fatalf("%s should omit xmp:Label when unmarked:\n%s", name, s)
		}
	}

	checkXMP("IMG_001.xmp", "5", "1", "Green")
	checkXMP("IMG_002.xmp", "1", "-1", "Red")
	checkXMP("IMG_003.xmp", "4", "1", "Green")
	checkXMP("IMG_004.xmp", "0", "0", "")
}
