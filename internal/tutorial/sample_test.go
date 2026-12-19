package tutorial

import (
	"context"
	"testing"

	"fuckburstmode/internal/burst"
	"fuckburstmode/internal/scanner"
)

func TestEnsureSampleFolderCreatesThreeSportsBurstsAndBundle(t *testing.T) {
	base := t.TempDir()
	dir, err := EnsureSampleFolder(base)
	if err != nil {
		t.Fatalf("EnsureSampleFolder: %v", err)
	}

	photos, err := scanner.QuickScan(dir)
	if err != nil {
		t.Fatalf("QuickScan: %v", err)
	}
	if len(photos) != 10 {
		t.Fatalf("expected 10 logical photos, got %d", len(photos))
	}

	bundledCount := 0
	for _, p := range photos {
		if p.HasRaw && p.HasJpg {
			bundledCount++
		}
	}
	if bundledCount != 1 {
		t.Fatalf("expected 1 RAW+JPG bundled photo (DUNK_003), got %d", bundledCount)
	}

	enriched := scanner.EnrichMetadata(context.Background(), photos, nil)
	groups := burst.Cluster(enriched, 650)
	if len(groups) != 3 {
		t.Fatalf("expected 3 sports bursts, got %d", len(groups))
	}
	if len(groups[0].PhotoIDs) != 4 || len(groups[1].PhotoIDs) != 3 || len(groups[2].PhotoIDs) != 3 {
		t.Fatalf("unexpected burst frame counts: %+v", groups)
	}
}
