package rawparse

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// makeMinimalJPEG builds a valid minimal JPEG byte slice with SOF0 dimensions, optional EXIF Orientation, and desired min total size.
func makeMinimalJPEG(width, height int, exifOrient int, minSize int) []byte {
	var buf bytes.Buffer
	// SOI
	buf.Write([]byte{0xFF, 0xD8})

	if exifOrient > 0 {
		// Build minimal APP1 Exif TIFF with Orientation tag.
		var tiff bytes.Buffer
		tiff.WriteString("II")
		_ = binary.Write(&tiff, binary.LittleEndian, uint16(42))
		_ = binary.Write(&tiff, binary.LittleEndian, uint32(8)) // IFD0 at 8
		// 1 entry
		_ = binary.Write(&tiff, binary.LittleEndian, uint16(1))
		// Tag 0x0112 Orientation, SHORT(3), count 1, val
		_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0112))
		_ = binary.Write(&tiff, binary.LittleEndian, uint16(3))
		_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
		_ = binary.Write(&tiff, binary.LittleEndian, uint16(exifOrient))
		_ = binary.Write(&tiff, binary.LittleEndian, uint16(0))
		// nextIFD = 0
		_ = binary.Write(&tiff, binary.LittleEndian, uint32(0))

		app1Payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
		buf.Write([]byte{0xFF, 0xE1})
		_ = binary.Write(&buf, binary.BigEndian, uint16(len(app1Payload)+2))
		buf.Write(app1Payload)
	}

	// SOF0 (0xFF 0xC0)
	buf.Write([]byte{0xFF, 0xC0})
	_ = binary.Write(&buf, binary.BigEndian, uint16(11)) // length
	buf.WriteByte(8)                                     // precision
	_ = binary.Write(&buf, binary.BigEndian, uint16(height))
	_ = binary.Write(&buf, binary.BigEndian, uint16(width))
	buf.Write([]byte{1, 1, 0x11, 0})

	// SOS (0xFF 0xDA)
	buf.Write([]byte{0xFF, 0xDA, 0x00, 0x08, 0x01, 0x01, 0x00, 0x00, 0x3F, 0x00})

	// Pad entropy payload to reach minSize - 2 (for EOI).
	if buf.Len()+2 < minSize {
		pad := make([]byte, minSize-2-buf.Len())
		for i := range pad {
			pad[i] = 0xAA
		}
		buf.Write(pad)
	}
	// EOI
	buf.Write([]byte{0xFF, 0xD9})
	return buf.Bytes()
}

type ifdTagSpec struct {
	tag  uint16
	typ  uint16
	cnt  uint32
	data []byte // raw encoded value(s) in bo
}

// tiffBuilder builds valid LE or BE TIFF files with multiple IFDs and appended binary blobs.
type tiffBuilder struct {
	bo   binary.ByteOrder
	buf  bytes.Buffer
	cr2  bool
}

func newTIFFBuilder(bo binary.ByteOrder, cr2 bool) *tiffBuilder {
	b := &tiffBuilder{bo: bo, cr2: cr2}
	if bo == binary.LittleEndian {
		b.buf.WriteString("II")
	} else {
		b.buf.WriteString("MM")
	}
	_ = binary.Write(&b.buf, bo, uint16(42))
	// Placeholder for IFD0 offset (will be 8 or 16 for CR2).
	_ = binary.Write(&b.buf, bo, uint32(0))
	if cr2 {
		b.buf.Write([]byte{'C', 'R', 0x02, 0x00})
		_ = binary.Write(&b.buf, bo, uint32(0)) // rawIFD placeholder
	}
	return b
}

func (b *tiffBuilder) asciiTag(tag uint16, s string) ifdTagSpec {
	raw := append([]byte(s), 0)
	return ifdTagSpec{tag: tag, typ: 2, cnt: uint32(len(raw)), data: raw}
}

func (b *tiffBuilder) shortTag(tag uint16, vals ...uint16) ifdTagSpec {
	var raw bytes.Buffer
	for _, v := range vals {
		_ = binary.Write(&raw, b.bo, v)
	}
	return ifdTagSpec{tag: tag, typ: 3, cnt: uint32(len(vals)), data: raw.Bytes()}
}

func (b *tiffBuilder) longTag(tag uint16, vals ...uint32) ifdTagSpec {
	var raw bytes.Buffer
	for _, v := range vals {
		_ = binary.Write(&raw, b.bo, v)
	}
	return ifdTagSpec{tag: tag, typ: 4, cnt: uint32(len(vals)), data: raw.Bytes()}
}

func (b *tiffBuilder) rationalTag(tag uint16, num, den uint32) ifdTagSpec {
	var raw bytes.Buffer
	_ = binary.Write(&raw, b.bo, num)
	_ = binary.Write(&raw, b.bo, den)
	return ifdTagSpec{tag: tag, typ: 5, cnt: 1, data: raw.Bytes()}
}

func (b *tiffBuilder) appendBlob(data []byte) uint32 {
	off := uint32(b.buf.Len())
	b.buf.Write(data)
	return off
}

func (b *tiffBuilder) writeIFD(tags []ifdTagSpec, nextIFDOffset uint32) uint32 {
	ifdOff := uint32(b.buf.Len())
	// Reserve space for count + entries + nextIFD.
	ifdSize := 2 + len(tags)*12 + 4
	entryBuf := make([]byte, ifdSize)
	b.buf.Write(entryBuf)

	// Write out-of-line payloads after the IFD.
	type patch struct {
		entryIdx int
		valOff   uint32
	}
	var patches []patch
	for i, t := range tags {
		if len(t.data) > 4 {
			valOff := uint32(b.buf.Len())
			b.buf.Write(t.data)
			patches = append(patches, patch{entryIdx: i, valOff: valOff})
		}
	}

	raw := b.buf.Bytes()
	b.bo.PutUint16(raw[ifdOff:ifdOff+2], uint16(len(tags)))
	for i, t := range tags {
		pos := int(ifdOff) + 2 + i*12
		b.bo.PutUint16(raw[pos:pos+2], t.tag)
		b.bo.PutUint16(raw[pos+2:pos+4], t.typ)
		b.bo.PutUint32(raw[pos+4:pos+8], t.cnt)
		if len(t.data) <= 4 {
			copy(raw[pos+8:pos+12], t.data)
		}
	}
	for _, p := range patches {
		pos := int(ifdOff) + 2 + p.entryIdx*12
		b.bo.PutUint32(raw[pos+8:pos+12], p.valOff)
	}
	b.bo.PutUint32(raw[int(ifdOff)+2+len(tags)*12:int(ifdOff)+ifdSize], nextIFDOffset)
	return ifdOff
}

func (b *tiffBuilder) setIFD0(off uint32) {
	b.bo.PutUint32(b.buf.Bytes()[4:8], off)
}

func (b *tiffBuilder) patchNextIFD(ifdOff uint32, numTags int, nextOff uint32) {
	pos := int(ifdOff) + 2 + numTags*12
	b.bo.PutUint32(b.buf.Bytes()[pos:pos+4], nextOff)
}

func TestFormatsAndHelpers(t *testing.T) {
	if !IsSupportedExt(".JPG") || !IsSupportedExt(".jpeg") || !IsSupportedExt(".ARW") ||
		!IsSupportedExt(".cr2") || !IsSupportedExt(".CR3") || !IsSupportedExt(".nef") || !IsSupportedExt(".DNG") {
		t.Fatal("expected all supported extensions to return true")
	}
	if IsSupportedExt(".png") || IsSupportedExt(".txt") || IsSupportedExt("") {
		t.Fatal("unexpected true for unsupported extension")
	}
	if !IsRawFormat(FormatARW) || !IsRawFormat(FormatCR2) || !IsRawFormat(FormatCR3) ||
		!IsRawFormat(FormatNEF) || !IsRawFormat(FormatDNG) {
		t.Fatal("expected RAW formats to return true for IsRawFormat")
	}
	if IsRawFormat(FormatJPG) || IsRawFormat(FormatUnknown) {
		t.Fatal("expected JPG and Unknown to return false for IsRawFormat")
	}
	if DetectFormat("IMG_001.CR3") != FormatCR3 || DetectFormat("a.JPEG") != FormatJPG {
		t.Fatal("unexpected DetectFormat result")
	}
}

func TestInspectARW_LittleEndian_ExifIFD_SubSec_Orientation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "DSC0001.ARW")

	thumbJPEG := makeMinimalJPEG(160, 120, 0, 10*1024)
	previewJPEG := makeMinimalJPEG(1616, 1080, 0, 200*1024)

	tb := newTIFFBuilder(binary.LittleEndian, false)
	thumbOff := tb.appendBlob(thumbJPEG)
	previewOff := tb.appendBlob(previewJPEG)

	exifTags := []ifdTagSpec{
		tb.rationalTag(0x829A, 1, 2000),
		tb.rationalTag(0x829D, 28, 10),
		tb.shortTag(0x8827, 800),
		tb.asciiTag(0x9003, "2025:06:15 14:20:30"),
		tb.rationalTag(0x920A, 50, 1),
		tb.asciiTag(0x9291, "5"),
		tb.asciiTag(0xA434, "FE 50mm F1.4 GM"),
		tb.longTag(0x0201, previewOff),
		tb.longTag(0x0202, uint32(len(previewJPEG))),
	}
	exifOff := tb.writeIFD(exifTags, 0)

	ifd1Tags := []ifdTagSpec{
		tb.longTag(0x0201, thumbOff),
		tb.longTag(0x0202, uint32(len(thumbJPEG))),
	}
	ifd1Off := tb.writeIFD(ifd1Tags, 0)

	ifd0Tags := []ifdTagSpec{
		tb.asciiTag(0x010F, "SONY"),
		tb.asciiTag(0x0110, "ILCE-7M4"),
		tb.shortTag(0x0112, 6),
		tb.asciiTag(0x0132, "2025:06:15 14:20:30"),
		tb.longTag(0x8769, exifOff),
	}
	ifd0Off := tb.writeIFD(ifd0Tags, ifd1Off)
	tb.setIFD0(ifd0Off)

	if err := os.WriteFile(path, tb.buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}

	meta, err := Inspect(path)
	if err != nil {
		t.Fatalf("Inspect ARW failed: %v", err)
	}

	if meta.Format != FormatARW {
		t.Errorf("Format = %s, want ARW", meta.Format)
	}
	if meta.Make != "SONY" || meta.Model != "ILCE-7M4" || meta.Lens != "FE 50mm F1.4 GM" {
		t.Errorf("Camera/Lens mismatch: %+v", meta)
	}
	if meta.Orientation != 6 || meta.Preview.HasOwnOrientation || !meta.NeedsCSSRotation {
		t.Errorf("Orientation handling mismatch: orient=%d hasOwn=%v needsCSS=%v",
			meta.Orientation, meta.Preview.HasOwnOrientation, meta.NeedsCSSRotation)
	}
	wantTS := time.Date(2025, 6, 15, 14, 20, 30, 500*1e6, time.UTC).UnixMilli()
	if meta.SubSecMs != 500 || meta.TimestampMs != wantTS {
		t.Errorf("Timestamp mismatch: subsec=%d ts=%d want=%d", meta.SubSecMs, meta.TimestampMs, wantTS)
	}
	if meta.ExposureTime != "1/2000s" || meta.FNumber != 2.8 || meta.ISO != 800 || meta.FocalLength != 50 {
		t.Errorf("Exposure mismatch: %+v", meta)
	}
	if meta.Width != 1616 || meta.Height != 1080 {
		t.Errorf("Dimensions mismatch: %dx%d", meta.Width, meta.Height)
	}

	gotPreview, err := ReadRange(path, meta.Preview.Offset, meta.Preview.Length)
	if err != nil || !bytes.Equal(gotPreview, previewJPEG) {
		t.Errorf("Preview ReadRange mismatch: err=%v len=%d wantLen=%d", err, len(gotPreview), len(previewJPEG))
	}
	gotThumb, err := ReadRange(path, meta.Thumb.Offset, meta.Thumb.Length)
	if err != nil || !bytes.Equal(gotThumb, thumbJPEG) {
		t.Errorf("Thumb ReadRange mismatch: err=%v len=%d wantLen=%d", err, len(gotThumb), len(thumbJPEG))
	}
}

func TestInspectCR2_StripOffsets_OwnOrientation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "IMG_0001.CR2")

	previewJPEG := makeMinimalJPEG(5472, 3648, 6, 500*1024)
	thumbJPEG := makeMinimalJPEG(160, 120, 0, 12*1024)

	tb := newTIFFBuilder(binary.LittleEndian, true)
	previewOff := tb.appendBlob(previewJPEG)
	thumbOff := tb.appendBlob(thumbJPEG)

	exifTags := []ifdTagSpec{
		tb.rationalTag(0x829A, 1, 500),
		tb.rationalTag(0x829D, 40, 10),
		tb.shortTag(0x8827, 200),
		tb.asciiTag(0x9003, "2025:07:01 09:00:00"),
		tb.asciiTag(0x9291, "07"),
	}
	exifOff := tb.writeIFD(exifTags, 0)

	ifd1Tags := []ifdTagSpec{
		tb.longTag(0x0201, thumbOff),
		tb.longTag(0x0202, uint32(len(thumbJPEG))),
	}
	ifd1Off := tb.writeIFD(ifd1Tags, 0)

	ifd0Tags := []ifdTagSpec{
		tb.asciiTag(0x010F, "Canon"),
		tb.asciiTag(0x0110, "Canon EOS 5D Mark IV"),
		tb.longTag(0x0111, previewOff),
		tb.shortTag(0x0112, 6),
		tb.longTag(0x0117, uint32(len(previewJPEG))),
		tb.longTag(0x8769, exifOff),
	}
	ifd0Off := tb.writeIFD(ifd0Tags, ifd1Off)
	tb.setIFD0(ifd0Off)

	if err := os.WriteFile(path, tb.buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}

	meta, err := Inspect(path)
	if err != nil {
		t.Fatalf("Inspect CR2 failed: %v", err)
	}
	if meta.Format != FormatCR2 || meta.Model != "Canon EOS 5D Mark IV" {
		t.Errorf("CR2 meta mismatch: %+v", meta)
	}
	if meta.SubSecMs != 70 {
		t.Errorf("SubSecMs = %d, want 70", meta.SubSecMs)
	}
	if !meta.Preview.HasOwnOrientation || meta.NeedsCSSRotation {
		t.Errorf("Expected Preview.HasOwnOrientation=true and NeedsCSSRotation=false, got hasOwn=%v needsCSS=%v",
			meta.Preview.HasOwnOrientation, meta.NeedsCSSRotation)
	}
	if meta.Preview.Width != 5472 || meta.Preview.Height != 3648 {
		t.Errorf("Preview dims = %dx%d, want 5472x3648", meta.Preview.Width, meta.Preview.Height)
	}
	gotPreview, err := ReadRange(path, meta.Preview.Offset, meta.Preview.Length)
	if err != nil || !bytes.Equal(gotPreview, previewJPEG) {
		t.Errorf("CR2 preview ReadRange mismatch: err=%v", err)
	}
	gotThumb, err := ReadRange(path, meta.Thumb.Offset, meta.Thumb.Length)
	if err != nil || !bytes.Equal(gotThumb, thumbJPEG) {
		t.Errorf("CR2 thumb ReadRange mismatch: err=%v", err)
	}
}

func TestInspectNEF_BigEndian_SubIFDs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "DSC_1001.NEF")

	smallJPEG := makeMinimalJPEG(640, 424, 0, 24*1024)
	fullJPEG := makeMinimalJPEG(4000, 2667, 0, 520*1024)

	tb := newTIFFBuilder(binary.BigEndian, false)
	smallOff := tb.appendBlob(smallJPEG)
	fullOff := tb.appendBlob(fullJPEG)

	sub0Off := tb.writeIFD([]ifdTagSpec{
		tb.longTag(0x0201, smallOff),
		tb.longTag(0x0202, uint32(len(smallJPEG))),
	}, 0)
	sub1Off := tb.writeIFD([]ifdTagSpec{
		tb.longTag(0x0201, fullOff),
		tb.longTag(0x0202, uint32(len(fullJPEG))),
	}, 0)
	exifOff := tb.writeIFD([]ifdTagSpec{
		tb.rationalTag(0x829A, 5, 10),
		tb.rationalTag(0x829D, 56, 10),
		tb.shortTag(0x8827, 100),
		tb.asciiTag(0x9003, "2025:08:10 18:45:12"),
		tb.asciiTag(0x9291, "1234"),
	}, 0)

	ifd0Off := tb.writeIFD([]ifdTagSpec{
		tb.asciiTag(0x010F, "NIKON CORPORATION"),
		tb.asciiTag(0x0110, "NIKON Z 8"),
		tb.shortTag(0x0112, 8),
		tb.longTag(0x014A, sub0Off, sub1Off),
		tb.longTag(0x8769, exifOff),
	}, 0)
	tb.setIFD0(ifd0Off)

	if err := os.WriteFile(path, tb.buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}

	meta, err := Inspect(path)
	if err != nil {
		t.Fatalf("Inspect NEF failed: %v", err)
	}
	if meta.Format != FormatNEF || meta.Make != "NIKON CORPORATION" || meta.Model != "NIKON Z 8" {
		t.Errorf("NEF meta mismatch: %+v", meta)
	}
	if meta.ExposureTime != "0.5s" || meta.SubSecMs != 123 {
		t.Errorf("Exposure/SubSec mismatch: exp=%q subsec=%d", meta.ExposureTime, meta.SubSecMs)
	}
	if meta.Orientation != 8 || !meta.NeedsCSSRotation {
		t.Errorf("Expected Orientation=8, NeedsCSSRotation=true; got %d, %v", meta.Orientation, meta.NeedsCSSRotation)
	}
	gotPreview, err := ReadRange(path, meta.Preview.Offset, meta.Preview.Length)
	if err != nil || !bytes.Equal(gotPreview, fullJPEG) {
		t.Errorf("NEF preview mismatch: err=%v", err)
	}
	gotThumb, err := ReadRange(path, meta.Thumb.Offset, meta.Thumb.Length)
	if err != nil || !bytes.Equal(gotThumb, smallJPEG) {
		t.Errorf("NEF thumb mismatch: err=%v", err)
	}
}

func box32(typ string, payload []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(8+len(payload)))
	b.WriteString(typ)
	b.Write(payload)
	return b.Bytes()
}

func box64(typ string, payload []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(1))
	b.WriteString(typ)
	_ = binary.Write(&b, binary.BigEndian, uint64(16+len(payload)))
	b.Write(payload)
	return b.Bytes()
}

func uuidBox(uuid [16]byte, payload []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(8+16+len(payload)))
	b.WriteString("uuid")
	b.Write(uuid[:])
	b.Write(payload)
	return b.Bytes()
}

func TestInspectCR3_ISOBMFF(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "IMG_8888.CR3")

	thmbJPEG := makeMinimalJPEG(160, 120, 0, 14*1024)
	prvwJPEG := makeMinimalJPEG(1620, 1080, 0, 120*1024)
	mdatJPEG := makeMinimalJPEG(6000, 4000, 0, 600*1024)

	// CMT1 TIFF (IFD0)
	cmt1 := newTIFFBuilder(binary.LittleEndian, false)
	cmt1IFD := cmt1.writeIFD([]ifdTagSpec{
		cmt1.asciiTag(0x010F, "Canon"),
		cmt1.asciiTag(0x0110, "Canon EOS R5"),
		cmt1.shortTag(0x0112, 6),
	}, 0)
	cmt1.setIFD0(cmt1IFD)

	// CMT2 TIFF (ExifIFD)
	cmt2 := newTIFFBuilder(binary.LittleEndian, false)
	cmt2IFD := cmt2.writeIFD([]ifdTagSpec{
		cmt2.rationalTag(0x829A, 1, 1250),
		cmt2.rationalTag(0x829D, 28, 10),
		cmt2.shortTag(0x8827, 400),
		cmt2.asciiTag(0x9003, "2025:09:20 10:11:12"),
		cmt2.rationalTag(0x920A, 35, 1),
		cmt2.asciiTag(0x9291, "25"),
		cmt2.asciiTag(0xA434, "RF24-70mm F2.8 L IS USM"),
	}, 0)
	cmt2.setIFD0(cmt2IFD)

	// THMB box with 16-byte Canon header
	var thmbPayload bytes.Buffer
	_ = binary.Write(&thmbPayload, binary.BigEndian, uint32(0)) // version/flags
	_ = binary.Write(&thmbPayload, binary.BigEndian, uint16(160))
	_ = binary.Write(&thmbPayload, binary.BigEndian, uint16(120))
	_ = binary.Write(&thmbPayload, binary.BigEndian, uint32(len(thmbJPEG)))
	_ = binary.Write(&thmbPayload, binary.BigEndian, uint32(0))
	thmbPayload.Write(thmbJPEG)

	metaUUIDPayload := bytes.Join([][]byte{
		box32("CMT1", cmt1.buf.Bytes()),
		box32("CMT2", cmt2.buf.Bytes()),
		box32("THMB", thmbPayload.Bytes()),
	}, nil)
	metaUUID := uuidBox(canonMetaUUID, metaUUIDPayload)

	// PRVW box with 16-byte Canon header, wrapped with 4-byte prefix inside canonPreviewUUID.
	var prvwPayload bytes.Buffer
	_ = binary.Write(&prvwPayload, binary.BigEndian, uint32(0))
	_ = binary.Write(&prvwPayload, binary.BigEndian, uint16(1))
	_ = binary.Write(&prvwPayload, binary.BigEndian, uint16(1620))
	_ = binary.Write(&prvwPayload, binary.BigEndian, uint16(1080))
	_ = binary.Write(&prvwPayload, binary.BigEndian, uint16(1))
	_ = binary.Write(&prvwPayload, binary.BigEndian, uint32(len(prvwJPEG)))
	prvwPayload.Write(prvwJPEG)

	prvwUUIDPayload := append([]byte{0, 0, 0, 1}, box32("PRVW", prvwPayload.Bytes())...)
	prvwUUID := uuidBox(canonPreviewUUID, prvwUUIDPayload)

	// Build ftyp + prvwUUID, then compute mdat offset before writing moov (with co64).
	ftyp := box32("ftyp", []byte("crx \x00\x00\x00\x00crx isom"))

	// Build stsz and placeholder co64 to know exact moov size.
	var stszPayload bytes.Buffer
	_ = binary.Write(&stszPayload, binary.BigEndian, uint32(0))                  // version/flags
	_ = binary.Write(&stszPayload, binary.BigEndian, uint32(0))                  // uniform size = 0
	_ = binary.Write(&stszPayload, binary.BigEndian, uint32(1))                  // sample count = 1
	_ = binary.Write(&stszPayload, binary.BigEndian, uint32(len(mdatJPEG)))      // sample 0 size
	stszBox := box32("stsz", stszPayload.Bytes())

	makeMoov := func(mdatSampleOffset uint64) []byte {
		var co64Payload bytes.Buffer
		_ = binary.Write(&co64Payload, binary.BigEndian, uint32(0))
		_ = binary.Write(&co64Payload, binary.BigEndian, uint32(1))
		_ = binary.Write(&co64Payload, binary.BigEndian, mdatSampleOffset)
		co64Box := box32("co64", co64Payload.Bytes())

		stbl := box32("stbl", append(stszBox, co64Box...))
		minf := box32("minf", stbl)
		mdia := box32("mdia", minf)
		trak := box32("trak", mdia)
		return box64("moov", append(metaUUID, trak...))
	}

	dummyMoov := makeMoov(0)
	// mdat uses 64-bit box header (16 bytes) to also verify 64-bit ISOBMFF boxes.
	mdatSampleOffset := uint64(len(ftyp) + len(dummyMoov) + len(prvwUUID) + 16)
	moov := makeMoov(mdatSampleOffset)
	mdat := box64("mdat", mdatJPEG)

	var fileBuf bytes.Buffer
	fileBuf.Write(ftyp)
	fileBuf.Write(moov)
	fileBuf.Write(prvwUUID)
	fileBuf.Write(mdat)

	if err := os.WriteFile(path, fileBuf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}

	meta, err := Inspect(path)
	if err != nil {
		t.Fatalf("Inspect CR3 failed: %v", err)
	}
	if meta.Format != FormatCR3 {
		t.Errorf("Format = %s, want CR3", meta.Format)
	}
	if meta.Make != "Canon" || meta.Model != "Canon EOS R5" || meta.Lens != "RF24-70mm F2.8 L IS USM" {
		t.Errorf("CR3 camera/lens mismatch: %+v", meta)
	}
	if meta.SubSecMs != 250 || meta.ExposureTime != "1/1250s" || meta.FNumber != 2.8 || meta.ISO != 400 || meta.FocalLength != 35 {
		t.Errorf("CR3 EXIF mismatch: %+v", meta)
	}
	if meta.Orientation != 6 || !meta.NeedsCSSRotation {
		t.Errorf("CR3 orientation mismatch: orient=%d needsCSS=%v", meta.Orientation, meta.NeedsCSSRotation)
	}
	if meta.Width != 6000 || meta.Height != 4000 {
		t.Errorf("CR3 dims = %dx%d, want 6000x4000", meta.Width, meta.Height)
	}
	gotPreview, err := ReadRange(path, meta.Preview.Offset, meta.Preview.Length)
	if err != nil || !bytes.Equal(gotPreview, mdatJPEG) {
		t.Errorf("CR3 preview ReadRange mismatch: err=%v len=%d want=%d", err, len(gotPreview), len(mdatJPEG))
	}
	gotThumb, err := ReadRange(path, meta.Thumb.Offset, meta.Thumb.Length)
	if err != nil || !bytes.Equal(gotThumb, thmbJPEG) {
		t.Errorf("CR3 thumb ReadRange mismatch: err=%v len=%d want=%d", err, len(gotThumb), len(thmbJPEG))
	}
}

func TestInspectJPG_APP1_SOF0_IFD1Thumb(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "DSC0001.JPG")

	thumbJPEG := makeMinimalJPEG(160, 120, 0, 9*1024)

	// Build APP1 TIFF block (starting at offset 0 of TIFF header).
	tb := newTIFFBuilder(binary.LittleEndian, false)
	thumbOff := tb.appendBlob(thumbJPEG)

	exifOff := tb.writeIFD([]ifdTagSpec{
		tb.rationalTag(0x829A, 1, 1000),
		tb.rationalTag(0x829D, 14, 10),
		tb.shortTag(0x8827, 160),
		tb.asciiTag(0x9003, "2025:10:05 08:30:15"),
		tb.rationalTag(0x920A, 85, 1),
		tb.asciiTag(0x9291, "8"),
		tb.asciiTag(0xA434, "FE 85mm F1.4 GM"),
	}, 0)
	ifd1Off := tb.writeIFD([]ifdTagSpec{
		tb.longTag(0x0201, thumbOff),
		tb.longTag(0x0202, uint32(len(thumbJPEG))),
	}, 0)
	ifd0Off := tb.writeIFD([]ifdTagSpec{
		tb.asciiTag(0x010F, "SONY"),
		tb.asciiTag(0x0110, "ILCE-7RV"),
		tb.shortTag(0x0112, 6),
		tb.longTag(0x8769, exifOff),
	}, ifd1Off)
	tb.setIFD0(ifd0Off)

	var jpg bytes.Buffer
	jpg.Write([]byte{0xFF, 0xD8})
	app1 := append([]byte("Exif\x00\x00"), tb.buf.Bytes()...)
	jpg.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&jpg, binary.BigEndian, uint16(len(app1)+2))
	jpg.Write(app1)
	// SOF0 4000x3000
	jpg.Write([]byte{0xFF, 0xC0})
	_ = binary.Write(&jpg, binary.BigEndian, uint16(11))
	jpg.WriteByte(8)
	_ = binary.Write(&jpg, binary.BigEndian, uint16(3000))
	_ = binary.Write(&jpg, binary.BigEndian, uint16(4000))
	jpg.Write([]byte{1, 1, 0x11, 0})
	jpg.Write([]byte{0xFF, 0xDA, 0x00, 0x08, 0x01, 0x01, 0x00, 0x00, 0x3F, 0x00, 0x11, 0x22, 0xFF, 0xD9})

	if err := os.WriteFile(path, jpg.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}

	meta, err := Inspect(path)
	if err != nil {
		t.Fatalf("Inspect JPG failed: %v", err)
	}
	if meta.Format != FormatJPG || meta.Width != 4000 || meta.Height != 3000 {
		t.Errorf("JPG dims/format mismatch: %+v", meta)
	}
	if meta.SubSecMs != 800 || meta.Orientation != 6 || !meta.Preview.HasOwnOrientation || meta.NeedsCSSRotation {
		t.Errorf("JPG EXIF/orientation mismatch: subsec=%d orient=%d hasOwn=%v needsCSS=%v",
			meta.SubSecMs, meta.Orientation, meta.Preview.HasOwnOrientation, meta.NeedsCSSRotation)
	}
	if meta.Preview.Offset != 0 || meta.Preview.Length != int64(jpg.Len()) {
		t.Errorf("JPG preview loc mismatch: %+v want len=%d", meta.Preview, jpg.Len())
	}
	gotThumb, err := ReadRange(path, meta.Thumb.Offset, meta.Thumb.Length)
	if err != nil || !bytes.Equal(gotThumb, thumbJPEG) {
		t.Errorf("JPG IFD1 thumb ReadRange mismatch: err=%v len=%d want=%d", err, len(gotThumb), len(thumbJPEG))
	}
}

func TestReadRangeBounds(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.bin")
	if err := os.WriteFile(path, []byte("0123456789"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadRange(path, -1, 2); err == nil {
		t.Error("expected error for negative offset")
	}
	if _, err := ReadRange(path, 8, 5); err == nil {
		t.Error("expected error for out-of-bounds read")
	}
	b, err := ReadRange(path, 2, 4)
	if err != nil || string(b) != "2345" {
		t.Errorf("ReadRange(2,4) = %q, %v", string(b), err)
	}
}
