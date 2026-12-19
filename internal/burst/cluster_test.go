package burst

import (
	"testing"

	"fuckburstmode/internal/rawparse"
	"fuckburstmode/internal/scanner"
)

func makePhoto(id, baseName string, tsMs int64, makeStr, modelStr string) scanner.LogicalPhoto {
	return scanner.LogicalPhoto{
		ID:       id,
		BaseName: baseName,
		Meta: rawparse.PhotoMeta{
			TimestampMs: tsMs,
			Make:        makeStr,
			Model:       modelStr,
		},
	}
}

func TestCluster_Empty(t *testing.T) {
	groups := Cluster(nil, 0)
	if groups == nil || len(groups) != 0 {
		t.Fatalf("expected non-nil empty slice, got %+v", groups)
	}
}

func TestCluster_MultiBurstAndSingles(t *testing.T) {
	photos := []scanner.LogicalPhoto{
		makePhoto("p1", "DSC001", 1000, "SONY", "ILCE-7M4"),
		makePhoto("p2", "DSC002", 1200, "SONY", "ILCE-7M4"),
		makePhoto("p3", "DSC003", 1850, "SONY", "ILCE-7M4"), // exact 650ms boundary -> joins
		makePhoto("p4", "DSC004", 2501, "SONY", "ILCE-7M4"), // 651ms -> single
		makePhoto("p5", "DSC005", 5000, "SONY", "ILCE-7M4"),
		makePhoto("p6", "DSC006", 5150, "SONY", "ILCE-7M4"),
	}

	groups := Cluster(photos, 0) // defaults to 650ms
	if len(groups) != 3 {
		t.Fatalf("len(groups) = %d, want 3", len(groups))
	}

	if len(groups[0].PhotoIDs) != 3 || groups[0].CoverPhotoID != "p1" || groups[0].DurationMs != 850 {
		t.Errorf("group 0 mismatch: %+v", groups[0])
	}
	if len(groups[1].PhotoIDs) != 1 || groups[1].CoverPhotoID != "p4" || groups[1].DurationMs != 0 {
		t.Errorf("group 1 mismatch: %+v", groups[1])
	}
	if len(groups[2].PhotoIDs) != 2 || groups[2].CoverPhotoID != "p5" || groups[2].DurationMs != 150 {
		t.Errorf("group 2 mismatch: %+v", groups[2])
	}
	for i, g := range groups {
		if g.Index != i || g.CameraKey != "SONY ILCE-7M4" {
			t.Errorf("group %d metadata mismatch: %+v", i, g)
		}
	}
}

func TestCluster_DualCameraInterleaving(t *testing.T) {
	// Two cameras firing bursts simultaneously within 100ms of each other.
	photos := []scanner.LogicalPhoto{
		makePhoto("a1", "DSC001", 1000, "SONY", "ILCE-7M4"),
		makePhoto("b1", "IMG_001", 1050, "Canon", "Canon EOS R5"),
		makePhoto("a2", "DSC002", 1200, "SONY", "ILCE-7M4"),
		makePhoto("b2", "IMG_002", 1250, "Canon", "Canon EOS R5"),
		makePhoto("a3", "DSC003", 1400, "SONY", "ILCE-7M4"),
		// Next Canon shot is 700ms after b2 (1250 -> 1950), so starts a new Canon single.
		makePhoto("b3", "IMG_003", 1950, "Canon", "Canon EOS R5"),
	}

	groups := Cluster(photos, 650)
	if len(groups) != 3 {
		t.Fatalf("len(groups) = %d, want 3 (got %+v)", len(groups), groups)
	}

	if len(groups[0].PhotoIDs) != 3 || groups[0].CameraKey != "SONY ILCE-7M4" {
		t.Errorf("expected Sony burst of 3, got %+v", groups[0])
	}
	if len(groups[1].PhotoIDs) != 2 || groups[1].CameraKey != "Canon EOS R5" {
		t.Errorf("expected Canon burst of 2, got %+v", groups[1])
	}
	if len(groups[2].PhotoIDs) != 1 || groups[2].CoverPhotoID != "b3" {
		t.Errorf("expected Canon single b3, got %+v", groups[2])
	}
}

func TestCluster_DynamicThresholdReclustering(t *testing.T) {
	// Unsorted input to verify Cluster sorts cleanly too.
	photos := []scanner.LogicalPhoto{
		makePhoto("p4", "DSC004", 2400, "SONY", "ILCE-7M4"),
		makePhoto("p2", "DSC002", 1300, "SONY", "ILCE-7M4"),
		makePhoto("p1", "DSC001", 1000, "SONY", "ILCE-7M4"),
		makePhoto("p3", "DSC003", 2000, "SONY", "ILCE-7M4"),
	}

	// Gaps: 300ms (1000->1300), 700ms (1300->2000), 400ms (2000->2400)
	tight := Cluster(photos, 250)
	if len(tight) != 4 {
		t.Errorf("tight(250ms) len = %d, want 4", len(tight))
	}

	medium := Cluster(photos, 500)
	if len(medium) != 2 {
		t.Errorf("medium(500ms) len = %d, want 2", len(medium))
	}

	wide := Cluster(photos, 1000)
	if len(wide) != 1 || len(wide[0].PhotoIDs) != 4 || wide[0].DurationMs != 1400 {
		t.Errorf("wide(1000ms) mismatch: %+v", wide)
	}
}

func TestCluster_EmptyCameraCompatibility(t *testing.T) {
	photos := []scanner.LogicalPhoto{
		makePhoto("p1", "DSC001", 1000, "", ""),
		makePhoto("p2", "DSC002", 1200, "SONY", "ILCE-7M4"),
		makePhoto("p3", "DSC003", 1400, "", ""),
	}

	groups := Cluster(photos, 650)
	if len(groups) != 1 || len(groups[0].PhotoIDs) != 3 || groups[0].CameraKey != "SONY ILCE-7M4" {
		t.Errorf("expected compatible merge into 1 group, got %+v", groups)
	}
}
