package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fuckburstmode/internal/session"
	"fuckburstmode/internal/settle"
)

func buildRealJPEG(t *testing.T, w, h int, col color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, col)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("jpeg encode: %v", err)
	}
	return buf.Bytes()
}

// buildTIFFWithExif creates a valid LE TIFF (ARW/NEF) embedding previewJPEG and EXIF timestamps.
func buildTIFFWithExif(t *testing.T, makeStr, modelStr, dtOrig, subSec string, previewJPEG []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	bo := binary.LittleEndian

	buf.WriteString("II")
	_ = binary.Write(&buf, bo, uint16(42))
	_ = binary.Write(&buf, bo, uint32(8)) // IFD0 starts at 8

	// Reserve IFD0 (5 tags: Make, Model, JPEGInterchangeFormat, JPEGInterchangeFormatLength, ExifIFD)
	ifd0Start := buf.Len()
	const numIFD0 = 5
	buf.Write(make([]byte, 2+numIFD0*12+4))

	// ExifIFD (2 tags: DateTimeOriginal, SubSecTimeOriginal)
	exifIFDOff := uint32(buf.Len())
	const numExif = 2
	buf.Write(make([]byte, 2+numExif*12+4))

	writeASCII := func(s string) (uint32, uint32) {
		raw := append([]byte(s), 0)
		off := uint32(buf.Len())
		buf.Write(raw)
		return off, uint32(len(raw))
	}

	makeOff, makeCnt := writeASCII(makeStr)
	modelOff, modelCnt := writeASCII(modelStr)
	dtOff, dtCnt := writeASCII(dtOrig)
	subOff, subCnt := writeASCII(subSec)

	previewOff := uint32(buf.Len())
	buf.Write(previewJPEG)
	previewLen := uint32(len(previewJPEG))

	raw := buf.Bytes()

	writeEntry := func(base int, idx int, tag, typ uint16, cnt, val uint32) {
		p := base + 2 + idx*12
		bo.PutUint16(raw[p:p+2], tag)
		bo.PutUint16(raw[p+2:p+4], typ)
		bo.PutUint32(raw[p+4:p+8], cnt)
		bo.PutUint32(raw[p+8:p+12], val)
	}

	bo.PutUint16(raw[ifd0Start:ifd0Start+2], numIFD0)
	writeEntry(ifd0Start, 0, 0x010F, 2, makeCnt, makeOff)
	writeEntry(ifd0Start, 1, 0x0110, 2, modelCnt, modelOff)
	writeEntry(ifd0Start, 2, 0x0201, 4, 1, previewOff)
	writeEntry(ifd0Start, 3, 0x0202, 4, 1, previewLen)
	writeEntry(ifd0Start, 4, 0x8769, 4, 1, exifIFDOff)

	bo.PutUint16(raw[exifIFDOff:exifIFDOff+2], numExif)
	writeEntry(int(exifIFDOff), 0, 0x9003, 2, dtCnt, dtOff)
	if subCnt <= 4 {
		var packed [4]byte
		copy(packed[:], append([]byte(subSec), 0))
		writeEntry(int(exifIFDOff), 1, 0x9291, 2, subCnt, bo.Uint32(packed[:]))
	} else {
		writeEntry(int(exifIFDOff), 1, 0x9291, 2, subCnt, subOff)
	}

	return raw
}

// injectAPP1Exif inserts an APP1 Exif header right after SOI of an existing JPEG.
func injectAPP1Exif(t *testing.T, baseJPG []byte, makeStr, modelStr, dtOrig, subSec string) []byte {
	t.Helper()
	tiff := buildTIFFWithExif(t, makeStr, modelStr, dtOrig, subSec, buildRealJPEG(t, 120, 80, color.RGBA{R: 50, G: 100, B: 150, A: 255}))
	app1Payload := append([]byte("Exif\x00\x00"), tiff...)
	var out bytes.Buffer
	out.Write([]byte{0xFF, 0xD8})
	out.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(app1Payload)+2))
	out.Write(app1Payload)
	out.Write(baseJPG[2:])
	return out.Bytes()
}

// buildCR3WithExif creates a minimal ISOBMFF CR3 containing Canon CMT1/CMT2 + PRVW JPEG.
func buildCR3WithExif(t *testing.T, makeStr, modelStr, dtOrig, subSec string, previewJPEG []byte) []byte {
	t.Helper()
	wrapBox := func(typ string, payload []byte) []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.BigEndian, uint32(8+len(payload)))
		b.WriteString(typ)
		b.Write(payload)
		return b.Bytes()
	}
	wrapUUID := func(uuidHex []byte, payload []byte) []byte {
		var b bytes.Buffer
		_ = binary.Write(&b, binary.BigEndian, uint32(8+16+len(payload)))
		b.WriteString("uuid")
		b.Write(uuidHex)
		b.Write(payload)
		return b.Bytes()
	}

	ftyp := wrapBox("ftyp", []byte("crx \x00\x00\x00\x00crx "))

	// CMT1 + CMT2 TIFF blocks
	tiff := buildTIFFWithExif(t, makeStr, modelStr, dtOrig, subSec, previewJPEG)
	cmt1 := wrapBox("CMT1", tiff)
	canonMetaUUID := []byte{0x85, 0xc0, 0xb6, 0x87, 0x82, 0x0f, 0x11, 0xe0, 0x81, 0x11, 0xf4, 0xce, 0x46, 0x2b, 0x6a, 0x48}
	metaBox := wrapUUID(canonMetaUUID, cmt1)

	moov := wrapBox("moov", metaBox)

	// PRVW box: 4 bytes header + 2B width + 2B height + 4B size + JPEG
	var prvwPayload bytes.Buffer
	prvwPayload.Write([]byte{0, 0, 0, 1})
	_ = binary.Write(&prvwPayload, binary.BigEndian, uint16(800))
	_ = binary.Write(&prvwPayload, binary.BigEndian, uint16(600))
	_ = binary.Write(&prvwPayload, binary.BigEndian, uint32(len(previewJPEG)))
	prvwPayload.Write(previewJPEG)
	prvwBox := wrapBox("PRVW", prvwPayload.Bytes())
	canonPrvwUUID := []byte{0xea, 0xf4, 0x2b, 0x5e, 0x1c, 0x98, 0x4b, 0x88, 0xb9, 0xfb, 0xb7, 0xdc, 0x40, 0x6e, 0x4d, 0x16}
	prvwUUIDBox := wrapUUID(canonPrvwUUID, prvwBox)

	var out bytes.Buffer
	out.Write(ftyp)
	out.Write(moov)
	out.Write(prvwUUIDBox)
	return out.Bytes()
}

func TestEndToEndCullingAndSettlement(t *testing.T) {
	photoDir := filepath.Join(t.TempDir(), "sports_shoot")
	if err := os.MkdirAll(photoDir, 0o755); err != nil {
		t.Fatalf("mkdir photoDir: %v", err)
	}
	storeDir := filepath.Join(t.TempDir(), "app_config")
	store := session.NewStoreWithDir(storeDir)
	app := NewAppWithStore(store)
	defer app.shutdown(context.Background())

	img1 := buildRealJPEG(t, 800, 600, color.RGBA{R: 220, G: 60, B: 60, A: 255})
	img2 := buildRealJPEG(t, 800, 600, color.RGBA{R: 60, G: 220, B: 60, A: 255})
	img3 := buildRealJPEG(t, 800, 600, color.RGBA{R: 60, G: 60, B: 220, A: 255})

	// Burst 1: Sony ARW + JPG bundled pairs (150ms apart)
	if err := os.WriteFile(filepath.Join(photoDir, "DSC0001.ARW"), buildTIFFWithExif(t, "SONY", "ILCE-9M3", "2026:12:17 15:00:00", "100", img1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(photoDir, "DSC0001.JPG"), injectAPP1Exif(t, img1, "SONY", "ILCE-9M3", "2026:12:17 15:00:00", "100"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(photoDir, "DSC0002.ARW"), buildTIFFWithExif(t, "SONY", "ILCE-9M3", "2026:12:17 15:00:00", "250", img2), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(photoDir, "DSC0002.jpg"), injectAPP1Exif(t, img2, "SONY", "ILCE-9M3", "2026:12:17 15:00:00", "250"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Burst 2: Canon CR3 pure RAW (3s later, 200ms apart)
	if err := os.WriteFile(filepath.Join(photoDir, "IMG_0010.CR3"), buildCR3WithExif(t, "Canon", "EOS R3", "2026:12:17 15:00:03", "050", img3), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(photoDir, "IMG_0011.CR3"), buildCR3WithExif(t, "Canon", "EOS R3", "2026:12:17 15:00:03", "250", img1), 0o644); err != nil {
		t.Fatal(err)
	}

	// Burst 3: Nikon NEF single shot (4s later)
	if err := os.WriteFile(filepath.Join(photoDir, "NIK_0100.NEF"), buildTIFFWithExif(t, "NIKON", "Z9", "2026:12:17 15:00:07", "500", img2), 0o644); err != nil {
		t.Fatal(err)
	}

	sum, err := app.OpenFolder(photoDir)
	if err != nil {
		t.Fatalf("OpenFolder: %v", err)
	}
	if sum.TotalCount != 5 {
		t.Fatalf("expected 5 bundled LogicalPhotos, got %d", sum.TotalCount)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := app.WaitForEnrich(ctx); err != nil {
		t.Fatalf("WaitForEnrich: %v", err)
	}

	// Recluster at 650ms: expect 3 bursts ([DSC0001, DSC0002], [IMG_0010, IMG_0011], [NIK_0100])
	sum = app.ReclusterBursts(650)
	if sum.BurstCount != 3 {
		t.Fatalf("expected 3 bursts, got %d: %+v", sum.BurstCount, sum)
	}
	bWin := app.GetBurstWindow(0, 10)
	if len(bWin.Items) != 3 || bWin.Items[0].PhotoCount != 2 || bWin.Items[1].PhotoCount != 2 || bWin.Items[2].PhotoCount != 1 {
		t.Fatalf("unexpected burst window: %+v", bWin.Items)
	}

	pWin := app.GetPhotoWindow("all", bWin.Items[0].ID, 0, 10)
	if len(pWin.Items) != 2 {
		t.Fatalf("expected 2 photos in burst[0], got %d", len(pWin.Items))
	}
	dsc1ID := pWin.Items[0].Photo.ID
	dsc2ID := pWin.Items[1].Photo.ID
	b1FirstID := bWin.Items[1].FirstPhotoID
	b2FirstID := bWin.Items[2].FirstPhotoID

	// Pick DSC0002 (bundled ARW+JPG), then KeepPicksRejectRest on burst[0]
	res := app.SetMark(dsc2ID, string(session.MarkPick))
	if res.Changed[dsc2ID].Mark != session.MarkPick || res.PickedCount != 1 {
		t.Fatalf("expected DSC0002 marked pick in incremental delta: %+v", res)
	}

	keepRes := app.KeepPicksRejectRest(bWin.Items[0].ID)
	if keepRes.AffectedCount != 1 {
		t.Fatalf("expected 1 photo rejected in burst[0], got %d", keepRes.AffectedCount)
	}
	if keepRes.NextPhoto == nil || keepRes.NextPhoto.Photo.ID != b1FirstID {
		t.Fatalf("expected next cursor %s, got %+v", b1FirstID, keepRes.NextPhoto)
	}

	// Undo & Redo via O(1) GetPhotoView check
	app.Undo()
	v1, err := app.GetPhotoView(dsc1ID, "all")
	if err != nil || v1.State.Mark != session.MarkUnmarked {
		t.Fatalf("expected undo to restore DSC0001 unmarked, got %+v err=%v", v1.State, err)
	}
	app.Redo()
	v1, err = app.GetPhotoView(dsc1ID, "all")
	if err != nil || v1.State.Mark != session.MarkReject {
		t.Fatalf("expected redo to restore DSC0001 reject, got %+v err=%v", v1.State, err)
	}

	// Verify HTTP /media/preview/{id} and /media/thumb/{id} serve valid JPEGs for CR3 and ARW+JPG
	mw := app.MediaMiddleware(nil)
	for _, pid := range []string{dsc2ID, b1FirstID, b2FirstID} {
		req := httptest.NewRequest(http.MethodGet, "/media/preview/"+pid, nil)
		rec := httptest.NewRecorder()
		mw.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("preview %s status=%d", pid, rec.Code)
		}
		body := rec.Body.Bytes()
		if len(body) < 100 || body[0] != 0xFF || body[1] != 0xD8 {
			t.Fatalf("preview %s invalid JPEG bytes (len=%d)", pid, len(body))
		}

		tReq := httptest.NewRequest(http.MethodGet, "/media/thumb/"+pid, nil)
		tRec := httptest.NewRecorder()
		mw.ServeHTTP(tRec, tReq)
		if tRec.Code != http.StatusOK {
			t.Fatalf("thumb %s status=%d", pid, tRec.Code)
		}
		tBody := tRec.Body.Bytes()
		if len(tBody) < 50 || tBody[0] != 0xFF || tBody[1] != 0xD8 {
			t.Fatalf("thumb %s invalid JPEG bytes (len=%d)", pid, len(tBody))
		}
	}

	// Also mark IMG_0010.CR3 as pick and NIK_0100.NEF as reject
	app.SetMark(b1FirstID, string(session.MarkPick))
	app.RejectBurst(bWin.Items[2].ID)

	// 1. copy_picks settlement (must leave photoDir untouched and bundle ARW+JPG)
	exportDir := filepath.Join(t.TempDir(), "exported")
	copyReq := settle.SettleRequest{
		Mode:       settle.ModeCopyPicks,
		TargetDir:  exportDir,
		BundleMode: settle.BundleBoth,
	}
	preview, err := app.PreviewSettlement(copyReq)
	if err != nil {
		t.Fatalf("PreviewSettlement: %v", err)
	}
	if preview.PickedPhotos != 2 || preview.RawFiles != 2 || preview.JpgFiles != 1 {
		t.Fatalf("unexpected dry-run preview: %+v", preview)
	}
	copyRes, err := app.ExecuteSettlement(copyReq)
	if err != nil {
		t.Fatalf("ExecuteSettlement copy_picks: %v", err)
	}
	if copyRes.FilesWritten != 3 {
		t.Fatalf("expected 3 exported files (DSC0002.ARW, DSC0002.jpg, IMG_0010.CR3), got %d", copyRes.FilesWritten)
	}
	for _, name := range []string{"DSC0002.ARW", "DSC0002.jpg", "IMG_0010.CR3"} {
		if _, err := os.Stat(filepath.Join(exportDir, name)); err != nil {
			t.Fatalf("missing exported file %s: %v", name, err)
		}
	}
	// Verify original photoDir still has exact 7 original files and zero sidecars
	origEntries, _ := os.ReadDir(photoDir)
	if len(origEntries) != 7 {
		t.Fatalf("source directory mutated during copy_picks! entries=%d", len(origEntries))
	}

	// 2. write_xmp settlement
	xmpRes, err := app.ExecuteSettlement(settle.SettleRequest{Mode: settle.ModeWriteXMP})
	if err != nil {
		t.Fatalf("ExecuteSettlement write_xmp: %v", err)
	}
	if xmpRes.FilesWritten == 0 {
		t.Fatalf("expected XMP sidecars written")
	}
	xmpBytes, err := os.ReadFile(filepath.Join(photoDir, "DSC0002.xmp"))
	if err != nil || !strings.Contains(string(xmpBytes), `xmpDM:pick="1"`) {
		t.Fatalf("expected DSC0002.xmp with pick=1, err=%v", err)
	}

	// 3. move_split settlement
	moveRes, err := app.ExecuteSettlement(settle.SettleRequest{
		Mode:      settle.ModeMoveSplit,
		MoveScope: settle.MoveScopePicksAndRejects,
	})
	if err != nil {
		t.Fatalf("ExecuteSettlement move_split: %v", err)
	}
	if moveRes.ProcessedPhotos < 4 {
		t.Fatalf("expected at least 4 moved photos, got %d", moveRes.ProcessedPhotos)
	}
	if _, err := os.Stat(filepath.Join(photoDir, "_Selected", "DSC0002.ARW")); err != nil {
		t.Fatalf("expected DSC0002.ARW in _Selected: %v", err)
	}
	if _, err := os.Stat(filepath.Join(photoDir, "_Rejected", "NIK_0100.NEF")); err != nil {
		t.Fatalf("expected NIK_0100.NEF in _Rejected: %v", err)
	}
}
