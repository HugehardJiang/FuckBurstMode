package scanner

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fuckburstmode/internal/rawparse"
)

func buildTestJPG(dateTimeOriginal, subSec, makeStr, modelStr string) []byte {
	var tiff bytes.Buffer
	tiff.WriteString("II")
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(42))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8))

	// Build ExifIFD after IFD0.
	// IFD0: Make, Model, ExifIFD
	// ExifIFD: DateTimeOriginal, SubSecTimeOriginal
	type tag struct {
		id   uint16
		typ  uint16
		cnt  uint32
		data []byte
	}
	var ifd0Buf, exifBuf bytes.Buffer
	writeIFD := func(tags []tag, baseOff uint32) []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.LittleEndian, uint16(len(tags)))
		dataOff := baseOff + uint32(2+len(tags)*12+4)
		var extra bytes.Buffer
		for _, tg := range tags {
			_ = binary.Write(&b, binary.LittleEndian, tg.id)
			_ = binary.Write(&b, binary.LittleEndian, tg.typ)
			_ = binary.Write(&b, binary.LittleEndian, tg.cnt)
			if len(tg.data) <= 4 {
				var inline [4]byte
				copy(inline[:], tg.data)
				b.Write(inline[:])
			} else {
				_ = binary.Write(&b, binary.LittleEndian, dataOff+uint32(extra.Len()))
				extra.Write(tg.data)
			}
		}
		_ = binary.Write(&b, binary.LittleEndian, uint32(0))
		b.Write(extra.Bytes())
		return b.Bytes()
	}

	makeBytes := append([]byte(makeStr), 0)
	modelBytes := append([]byte(modelStr), 0)
	dtBytes := append([]byte(dateTimeOriginal), 0)
	subBytes := append([]byte(subSec), 0)

	// Calculate IFD0 size to place ExifIFD right after IFD0.
	ifd0Dummy := writeIFD([]tag{
		{0x010F, 2, uint32(len(makeBytes)), makeBytes},
		{0x0110, 2, uint32(len(modelBytes)), modelBytes},
		{0x8769, 4, 1, []byte{0, 0, 0, 0}},
	}, 8)
	exifOff := uint32(8 + len(ifd0Dummy))

	var exifOffBytes [4]byte
	binary.LittleEndian.PutUint32(exifOffBytes[:], exifOff)
	ifd0Bytes := writeIFD([]tag{
		{0x010F, 2, uint32(len(makeBytes)), makeBytes},
		{0x0110, 2, uint32(len(modelBytes)), modelBytes},
		{0x8769, 4, 1, exifOffBytes[:]},
	}, 8)
	exifBytes := writeIFD([]tag{
		{0x9003, 2, uint32(len(dtBytes)), dtBytes},
		{0x9291, 2, uint32(len(subBytes)), subBytes},
	}, exifOff)

	_ = ifd0Buf
	_ = exifBuf
	tiff.Write(ifd0Bytes)
	tiff.Write(exifBytes)

	var jpg bytes.Buffer
	jpg.Write([]byte{0xFF, 0xD8})
	app1 := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	jpg.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&jpg, binary.BigEndian, uint16(len(app1)+2))
	jpg.Write(app1)
	jpg.Write([]byte{0xFF, 0xC0, 0x00, 0x0B, 8, 0, 100, 0, 200, 1, 1, 0x11, 0})
	jpg.Write([]byte{0xFF, 0xDA, 0x00, 0x08, 0x01, 0x01, 0x00, 0x00, 0x3F, 0x00, 0xFF, 0xD9})
	return jpg.Bytes()
}

func buildTestARW(dateTimeOriginal, subSec, makeStr, modelStr string) []byte {
	// Reuse the same TIFF structure as standalone ARW.
	jpg := buildTestJPG(dateTimeOriginal, subSec, makeStr, modelStr)
	// Strip JPEG SOI+APP1 header (2 + 2 + 2 + 6 = 12 bytes) up to APP1 length.
	app1Len := int(binary.BigEndian.Uint16(jpg[4:6]))
	return jpg[12 : 4+app1Len]
}

func TestQuickScan_PairingAndFiltering(t *testing.T) {
	dir := t.TempDir()

	// Create mixed RAW+JPG with different casing, pure RAW, pure JPG, subdir, unsupported file.
	if err := os.Mkdir(filepath.Join(dir, "subdir.jpg"), 0755); err != nil {
		t.Fatal(err)
	}
	write := func(name string, content []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0644); err != nil {
			t.Fatal(err)
		}
	}

	write("DSC002.arw", buildTestARW("2025:01:01 10:00:02", "0", "SONY", "ILCE-7M4"))
	write("dsc002.JPG", buildTestJPG("2025:01:01 10:00:02", "0", "SONY", "ILCE-7M4"))
	write("DSC001.ARW", buildTestARW("2025:01:01 10:00:05", "0", "SONY", "ILCE-7M4"))
	write("DSC003.jpeg", buildTestJPG("2025:01:01 10:00:01", "5", "Canon", "Canon EOS R5"))
	write("notes.txt", []byte("ignore me"))
	write("DSC002.xmp", []byte("<xmp/>"))

	photos, err := QuickScan(dir)
	if err != nil {
		t.Fatalf("QuickScan failed: %v", err)
	}
	if len(photos) != 3 {
		t.Fatalf("len(photos) = %d, want 3", len(photos))
	}

	// Sorted initially by BaseName: DSC001, DSC002, DSC003
	if photos[0].BaseName != "DSC001" || !photos[0].HasRaw || photos[0].HasJpg {
		t.Errorf("photos[0] mismatch: %+v", photos[0])
	}
	if photos[0].RawFormat != rawparse.FormatARW {
		t.Errorf("photos[0].RawFormat = %s, want ARW", photos[0].RawFormat)
	}

	if photos[1].BaseName != "DSC002" || !photos[1].HasRaw || !photos[1].HasJpg {
		t.Errorf("photos[1] pairing mismatch: %+v", photos[1])
	}
	if photos[1].PreviewSourcePath() != filepath.Join(dir, "dsc002.JPG") {
		t.Errorf("PreviewSourcePath = %q, want dsc002.JPG", photos[1].PreviewSourcePath())
	}

	if photos[2].BaseName != "DSC003" || photos[2].HasRaw || !photos[2].HasJpg {
		t.Errorf("photos[2] mismatch: %+v", photos[2])
	}

	// Verify stable IDs across rescan.
	photos2, err := QuickScan(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := range photos {
		if photos[i].ID != photos2[i].ID {
			t.Errorf("ID unstable at %d: %s != %s", i, photos[i].ID, photos2[i].ID)
		}
	}
}

func TestEnrichMetadata_ConcurrentAndSort(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, content []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0644); err != nil {
			t.Fatal(err)
		}
	}

	// Timestamps intentionally out of filename order:
	// DSC003 -> 10:00:01.500
	// DSC002 -> 10:00:02.100 (paired RAW+JPG)
	// DSC001 -> 10:00:05.000 (pure RAW)
	write("DSC001.ARW", buildTestARW("2025:01:01 10:00:05", "0", "SONY", "ILCE-7M4"))
	write("DSC002.ARW", buildTestARW("2025:01:01 10:00:02", "1", "SONY", "ILCE-7M4"))
	write("DSC002.JPG", buildTestJPG("2025:01:01 10:00:02", "1", "SONY", "ILCE-7M4"))
	write("DSC003.JPG", buildTestJPG("2025:01:01 10:00:01", "5", "Canon", "Canon EOS R5"))

	scanned, err := QuickScan(dir)
	if err != nil {
		t.Fatal(err)
	}

	var progressCalls int
	lastDone := 0
	enriched := EnrichMetadata(context.Background(), scanned, func(done, total int) {
		progressCalls++
		if total != 3 {
			t.Errorf("total = %d, want 3", total)
		}
		if done <= lastDone {
			t.Errorf("non-monotonic progress: done=%d lastDone=%d", done, lastDone)
		}
		lastDone = done
	})

	if progressCalls != 3 || lastDone != 3 {
		t.Errorf("progressCalls=%d lastDone=%d, want 3/3", progressCalls, lastDone)
	}

	if len(enriched) != 3 {
		t.Fatalf("len(enriched) = %d, want 3", len(enriched))
	}
	wantOrder := []string{"DSC003", "DSC002", "DSC001"}
	for i, want := range wantOrder {
		if enriched[i].BaseName != want {
			t.Errorf("enriched[%d].BaseName = %s, want %s", i, enriched[i].BaseName, want)
		}
		if !enriched[i].MetaLoaded {
			t.Errorf("enriched[%d].MetaLoaded = false", i)
		}
	}

	wantT0 := time.Date(2025, 1, 1, 10, 0, 1, 500*1e6, time.UTC).UnixMilli()
	if enriched[0].EffectiveTimestampMs() != wantT0 {
		t.Errorf("enriched[0].EffectiveTimestampMs() = %d, want %d", enriched[0].EffectiveTimestampMs(), wantT0)
	}
	if enriched[1].Meta.Format != rawparse.FormatJPG {
		t.Errorf("paired photo expected JPG fast path, got %s", enriched[1].Meta.Format)
	}
}

func TestQuickScan_AdditionalBrandRawPairing(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, content []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	jpg := buildTestJPG("2026:01:01 10:00:00", "0", "TEST", "CAM")
	write("DSCF0001.RAF", []byte("FUJIFILMCCD-RAW 0201"))
	write("dscf0001.jpg", jpg)
	write("P1000002.RW2", []byte{'I', 'I', 0x55, 0x00, 0x08, 0, 0, 0})
	write("P1000002.JPG", jpg)
	write("PA010003.ORF", []byte{'I', 'I', 'R', 'O', 0x08, 0, 0, 0})
	write("PA010003.JPG", jpg)
	write("B0000004.3FR", buildTestARW("2026:01:01 10:00:00", "0", "Hasselblad", "X2D"))
	write("B0000004.JPG", jpg)

	photos, err := QuickScan(dir)
	if err != nil {
		t.Fatalf("QuickScan failed: %v", err)
	}
	if len(photos) != 4 {
		t.Fatalf("len(photos) = %d, want 4", len(photos))
	}

	want := map[string]rawparse.Format{
		"DSCF0001": rawparse.FormatRAF,
		"P1000002": rawparse.FormatRW2,
		"PA010003": rawparse.FormatORF,
		"B0000004": rawparse.Format3FR,
	}
	for _, p := range photos {
		wantFmt, ok := want[p.BaseName]
		if !ok {
			t.Errorf("unexpected photo %q", p.BaseName)
			continue
		}
		if !p.HasRaw || !p.HasJpg {
			t.Errorf("%s expected HasRaw && HasJpg, got HasRaw=%v HasJpg=%v", p.BaseName, p.HasRaw, p.HasJpg)
		}
		if p.RawFormat != wantFmt {
			t.Errorf("%s RawFormat = %s, want %s", p.BaseName, p.RawFormat, wantFmt)
		}
	}
}
