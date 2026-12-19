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
	supported := []string{
		".JPG", ".jpeg", ".ARW", ".cr2", ".CR3", ".nef", ".NRW", ".DNG",
		".raf", ".RW2", ".rwl", ".ORF", ".pef", ".3FR", ".iiq",
	}
	for _, ext := range supported {
		if !IsSupportedExt(ext) {
			t.Fatalf("expected %q to be supported", ext)
		}
	}
	if IsSupportedExt(".png") || IsSupportedExt(".txt") || IsSupportedExt("") {
		t.Fatal("unexpected true for unsupported extension")
	}
	rawFormats := []Format{
		FormatARW, FormatCR2, FormatCR3, FormatNEF, FormatNRW, FormatDNG,
		FormatRAF, FormatRW2, FormatRWL, FormatORF, FormatPEF, Format3FR, FormatIIQ,
	}
	for _, f := range rawFormats {
		if !IsRawFormat(f) {
			t.Fatalf("expected %s to return true for IsRawFormat", f)
		}
	}
	if IsRawFormat(FormatJPG) || IsRawFormat(FormatUnknown) {
		t.Fatal("expected JPG and Unknown to return false for IsRawFormat")
	}
	if DetectFormat("IMG_001.CR3") != FormatCR3 || DetectFormat("a.JPEG") != FormatJPG ||
		DetectFormat("DSCF0001.RAF") != FormatRAF || DetectFormat("P1000001.RW2") != FormatRW2 ||
		DetectFormat("L1000001.RWL") != FormatRWL || DetectFormat("PA010001.ORF") != FormatORF ||
		DetectFormat("IMGP0001.PEF") != FormatPEF || DetectFormat("B0000001.3FR") != Format3FR ||
		DetectFormat("CF000001.IIQ") != FormatIIQ || DetectFormat("DSCN0001.NRW") != FormatNRW {
		t.Fatal("unexpected DetectFormat extension result")
	}

	// Extensionless magic-byte detection
	dir := t.TempDir()
	magicCases := []struct {
		name string
		data []byte
		want Format
	}{
		{"noext_raf", []byte("FUJIFILMCCD-RAW 0201"), FormatRAF},
		{"noext_rw2_le", []byte{'I', 'I', 0x55, 0x00, 0x08, 0, 0, 0}, FormatRW2},
		{"noext_rw2_be", []byte{'M', 'M', 0x00, 0x55, 0, 0, 0, 0x08}, FormatRW2},
		{"noext_orf_iiro", []byte{'I', 'I', 'R', 'O', 0x08, 0, 0, 0}, FormatORF},
		{"noext_orf_iirs", []byte{'I', 'I', 'R', 'S', 0x08, 0, 0, 0}, FormatORF},
		{"noext_orf_mmor", []byte{'M', 'M', 'O', 'R', 0, 0, 0, 0x08}, FormatORF},
	}
	for _, tc := range magicCases {
		p := filepath.Join(dir, tc.name)
		if err := os.WriteFile(p, tc.data, 0o644); err != nil {
			t.Fatal(err)
		}
		if got := DetectFormat(p); got != tc.want {
			t.Errorf("DetectFormat(%s) = %s, want %s", tc.name, got, tc.want)
		}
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

func makeJPEGWithExif(width, height int, makeStr, modelStr, lensStr, dtOrig, subSec string, orient uint16, thumbJPEG []byte) []byte {
	tb := newTIFFBuilder(binary.LittleEndian, false)
	var ifd1Off uint32
	if len(thumbJPEG) > 0 {
		thumbOff := tb.appendBlob(thumbJPEG)
		ifd1Off = tb.writeIFD([]ifdTagSpec{
			tb.longTag(0x0201, thumbOff),
			tb.longTag(0x0202, uint32(len(thumbJPEG))),
		}, 0)
	}
	exifTags := []ifdTagSpec{
		tb.rationalTag(0x829A, 1, 1000),
		tb.rationalTag(0x829D, 20, 10),
		tb.shortTag(0x8827, 400),
		tb.asciiTag(0x9003, dtOrig),
		tb.rationalTag(0x920A, 23, 1),
		tb.asciiTag(0x9291, subSec),
	}
	if lensStr != "" {
		exifTags = append(exifTags, tb.asciiTag(0xA434, lensStr))
	}
	exifOff := tb.writeIFD(exifTags, 0)

	ifd0Tags := []ifdTagSpec{
		tb.shortTag(0x0112, orient),
		tb.longTag(0x8769, exifOff),
	}
	if makeStr != "" {
		ifd0Tags = append([]ifdTagSpec{tb.asciiTag(0x010F, makeStr)}, ifd0Tags...)
	}
	if modelStr != "" {
		ifd0Tags = append([]ifdTagSpec{tb.asciiTag(0x0110, modelStr)}, ifd0Tags...)
	}
	ifd0Off := tb.writeIFD(ifd0Tags, ifd1Off)
	tb.setIFD0(ifd0Off)

	var jpg bytes.Buffer
	jpg.Write([]byte{0xFF, 0xD8})
	app1 := append([]byte("Exif\x00\x00"), tb.buf.Bytes()...)
	jpg.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&jpg, binary.BigEndian, uint16(len(app1)+2))
	jpg.Write(app1)
	jpg.Write([]byte{0xFF, 0xC0})
	_ = binary.Write(&jpg, binary.BigEndian, uint16(11))
	jpg.WriteByte(8)
	_ = binary.Write(&jpg, binary.BigEndian, uint16(height))
	_ = binary.Write(&jpg, binary.BigEndian, uint16(width))
	jpg.Write([]byte{1, 1, 0x11, 0})
	jpg.Write([]byte{0xFF, 0xDA, 0x00, 0x08, 0x01, 0x01, 0x00, 0x00, 0x3F, 0x00})
	pad := make([]byte, 200*1024)
	for i := range pad {
		pad[i] = 0x55
	}
	jpg.Write(pad)
	jpg.Write([]byte{0xFF, 0xD9})
	return jpg.Bytes()
}

func makeLosslessSOF3JPEG(width, height int, minSize int) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0xFF, 0xD8})
	// SOF3 (0xFF 0xC3) lossless JPEG
	buf.Write([]byte{0xFF, 0xC3})
	_ = binary.Write(&buf, binary.BigEndian, uint16(11))
	buf.WriteByte(14) // bit depth
	_ = binary.Write(&buf, binary.BigEndian, uint16(height))
	_ = binary.Write(&buf, binary.BigEndian, uint16(width))
	buf.Write([]byte{1, 1, 0x11, 0})
	buf.Write([]byte{0xFF, 0xDA, 0x00, 0x08, 0x01, 0x01, 0x00, 0x00, 0x3F, 0x00})
	if buf.Len()+2 < minSize {
		buf.Write(make([]byte, minSize-2-buf.Len()))
	}
	buf.Write([]byte{0xFF, 0xD9})
	return buf.Bytes()
}

func newCustomMagicTIFFBuilder(bo binary.ByteOrder, magic uint16) *tiffBuilder {
	b := &tiffBuilder{bo: bo}
	if bo == binary.LittleEndian {
		b.buf.WriteString("II")
	} else {
		b.buf.WriteString("MM")
	}
	_ = binary.Write(&b.buf, bo, magic)
	_ = binary.Write(&b.buf, bo, uint32(0))
	return b
}

func TestInspectRAF_Fujifilm(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "DSCF1001.RAF")

	thumbJPEG := makeMinimalJPEG(160, 120, 0, 12*1024)
	embeddedJPEG := makeJPEGWithExif(6240, 4160, "", "", "XF23mmF1.4 R LM WR", "2026:03:01 11:22:33", "45", 6, thumbJPEG)

	var hdr [0x94]byte
	copy(hdr[0:16], "FUJIFILMCCD-RAW ")
	copy(hdr[0x1C:0x3C], "X-T5\x00")
	binary.BigEndian.PutUint32(hdr[0x54:0x58], uint32(len(hdr)))
	binary.BigEndian.PutUint32(hdr[0x58:0x5C], uint32(len(embeddedJPEG)))

	var raw bytes.Buffer
	raw.Write(hdr[:])
	raw.Write(embeddedJPEG)
	// Trailing fake sensor bytes
	raw.Write(make([]byte, 32*1024))

	if err := os.WriteFile(path, raw.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	meta, err := Inspect(path)
	if err != nil {
		t.Fatalf("Inspect RAF failed: %v", err)
	}
	if meta.Format != FormatRAF {
		t.Errorf("Format = %s, want RAF", meta.Format)
	}
	if meta.Make != "FUJIFILM" || meta.Model != "X-T5" || meta.Lens != "XF23mmF1.4 R LM WR" {
		t.Errorf("RAF camera/lens mismatch: %+v", meta)
	}
	if meta.SubSecMs != 450 || meta.Orientation != 6 || meta.Width != 6240 || meta.Height != 4160 {
		t.Errorf("RAF metadata mismatch: %+v", meta)
	}
	gotPreview, err := ReadRange(path, meta.Preview.Offset, meta.Preview.Length)
	if err != nil || !bytes.Equal(gotPreview, embeddedJPEG) {
		t.Errorf("RAF preview ReadRange mismatch: err=%v len=%d want=%d", err, len(gotPreview), len(embeddedJPEG))
	}
	gotThumb, err := ReadRange(path, meta.Thumb.Offset, meta.Thumb.Length)
	if err != nil || !bytes.Equal(gotThumb, thumbJPEG) {
		t.Errorf("RAF shifted thumb ReadRange mismatch: err=%v len=%d want=%d", err, len(gotThumb), len(thumbJPEG))
	}
}

func TestInspectRW2_And_RWL_PanasonicLeica(t *testing.T) {
	cases := []struct {
		name      string
		ext       string
		wantFmt   Format
		makeStr   string
		modelStr  string
		lensStr   string
	}{
		{"panasonic", "P1000123.RW2", FormatRW2, "Panasonic", "DC-S5M2", "LUMIX S 24-105mm F4"},
		{"leica", "L1000456.RWL", FormatRWL, "LEICA", "D-LUX 8", "DC VARIO-SUMMILUX"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, tc.ext)

			thumbJPEG := makeMinimalJPEG(160, 120, 0, 11*1024)
			jpgFromRaw := makeJPEGWithExif(6000, 4000, tc.makeStr, tc.modelStr, tc.lensStr, "2026:04:12 09:15:30", "32", 8, thumbJPEG)

			tb := newCustomMagicTIFFBuilder(binary.LittleEndian, 0x0055)
			jpgOff := tb.appendBlob(jpgFromRaw)

			// Write IFD0 with only offset+length pointer in tag 0x002E (no ExifIFD — must merge from JpgFromRaw).
			ifd0Tags := []ifdTagSpec{
				tb.shortTag(0x0002, 6000),
				tb.shortTag(0x0003, 4000),
				tb.shortTag(0x0017, 1600),
				{tag: 0x002E, typ: 7, cnt: uint32(len(jpgFromRaw)), data: nil},
			}
			// Manually write IFD0 so 0x002E points directly to jpgOff without duplicating blob.
			ifd0Off := uint32(tb.buf.Len())
			ifdSize := 2 + len(ifd0Tags)*12 + 4
			rawIFD := make([]byte, ifdSize)
			binary.LittleEndian.PutUint16(rawIFD[0:2], uint16(len(ifd0Tags)))
			for i, tg := range ifd0Tags {
				pos := 2 + i*12
				binary.LittleEndian.PutUint16(rawIFD[pos:pos+2], tg.tag)
				binary.LittleEndian.PutUint16(rawIFD[pos+2:pos+4], tg.typ)
				binary.LittleEndian.PutUint32(rawIFD[pos+4:pos+8], tg.cnt)
				if tg.tag == 0x002E {
					binary.LittleEndian.PutUint32(rawIFD[pos+8:pos+12], jpgOff)
				} else {
					copy(rawIFD[pos+8:pos+12], tg.data)
				}
			}
			tb.buf.Write(rawIFD)
			tb.setIFD0(ifd0Off)

			if err := os.WriteFile(path, tb.buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}

			meta, err := Inspect(path)
			if err != nil {
				t.Fatalf("Inspect %s failed: %v", tc.ext, err)
			}
			if meta.Format != tc.wantFmt {
				t.Errorf("Format = %s, want %s", meta.Format, tc.wantFmt)
			}
			if meta.Make != tc.makeStr || meta.Model != tc.modelStr || meta.Lens != tc.lensStr {
				t.Errorf("camera/lens mismatch: %+v", meta)
			}
			if meta.SubSecMs != 320 || meta.Orientation != 8 || meta.ExposureTime != "1/1000s" {
				t.Errorf("merged EXIF mismatch: %+v", meta)
			}
			gotPreview, err := ReadRange(path, meta.Preview.Offset, meta.Preview.Length)
			if err != nil || !bytes.Equal(gotPreview, jpgFromRaw) {
				t.Errorf("RW2/RWL preview mismatch: err=%v len=%d want=%d", err, len(gotPreview), len(jpgFromRaw))
			}
			gotThumb, err := ReadRange(path, meta.Thumb.Offset, meta.Thumb.Length)
			if err != nil || !bytes.Equal(gotThumb, thumbJPEG) {
				t.Errorf("RW2/RWL shifted thumb mismatch: err=%v len=%d want=%d", err, len(gotThumb), len(thumbJPEG))
			}
		})
	}
}

func TestInspectORF_OlympusMakerNotePreview(t *testing.T) {
	for _, tc := range []struct {
		name  string
		magic uint16
	}{
		{"IIRO_12bit", 0x4F52},
		{"IIRS_16bit", 0x5352},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "PA010001.ORF")

			smallThumb := makeMinimalJPEG(160, 120, 0, 12*1024)
			largePreview := makeMinimalJPEG(3200, 2400, 0, 280*1024)

			tb := newCustomMagicTIFFBuilder(binary.LittleEndian, tc.magic)
			thumbOff := tb.appendBlob(smallThumb)
			previewOff := tb.appendBlob(largePreview)

			// Build modern "OLYMPUS\x00II\x03\x00" MakerNote with relative offsets from makerStart.
			var mn bytes.Buffer
			mn.WriteString("OLYMPUS\x00II")
			_ = binary.Write(&mn, binary.LittleEndian, uint16(3)) // IFD header end at offset 12
			// Root MakerNote IFD (2 entries: 0x2010 Equipment, 0x2020 CameraSettings)
			rootStart := 12
			equipOff := rootStart + 2 + 2*12 + 4
			lensBytes := append([]byte("M.ZUIKO DIGITAL ED 12-40mm F2.8 PRO"), 0)
			equipSize := 2 + 1*12 + 4
			lensDataOff := equipOff + equipSize
			camOff := lensDataOff + len(lensBytes)

			_ = binary.Write(&mn, binary.LittleEndian, uint16(2))
			// 0x2010 Equipment
			_ = binary.Write(&mn, binary.LittleEndian, uint16(0x2010))
			_ = binary.Write(&mn, binary.LittleEndian, uint16(13))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(1))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(equipOff))
			// 0x2020 CameraSettings
			_ = binary.Write(&mn, binary.LittleEndian, uint16(0x2020))
			_ = binary.Write(&mn, binary.LittleEndian, uint16(13))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(1))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(camOff))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(0)) // next IFD

			// Equipment sub-IFD (1 entry: 0x0203 LensModel)
			_ = binary.Write(&mn, binary.LittleEndian, uint16(1))
			_ = binary.Write(&mn, binary.LittleEndian, uint16(0x0203))
			_ = binary.Write(&mn, binary.LittleEndian, uint16(2))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(len(lensBytes)))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(lensDataOff))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(0))
			mn.Write(lensBytes)

			// CameraSettings sub-IFD (3 entries: 0x0100 valid=1, 0x0101 start=previewOff (TIFF-abs fallback), 0x0102 len)
			_ = binary.Write(&mn, binary.LittleEndian, uint16(3))
			// 0x0100 PreviewImageValid = 1
			_ = binary.Write(&mn, binary.LittleEndian, uint16(0x0100))
			_ = binary.Write(&mn, binary.LittleEndian, uint16(4))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(1))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(1))
			// 0x0101 PreviewImageStart
			_ = binary.Write(&mn, binary.LittleEndian, uint16(0x0101))
			_ = binary.Write(&mn, binary.LittleEndian, uint16(4))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(1))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(previewOff))
			// 0x0102 PreviewImageLength
			_ = binary.Write(&mn, binary.LittleEndian, uint16(0x0102))
			_ = binary.Write(&mn, binary.LittleEndian, uint16(4))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(1))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(len(largePreview)))
			_ = binary.Write(&mn, binary.LittleEndian, uint32(0))

			mnBytes := mn.Bytes()
			exifOff := tb.writeIFD([]ifdTagSpec{
				tb.rationalTag(0x829A, 1, 2000),
				tb.rationalTag(0x829D, 28, 10),
				tb.shortTag(0x8827, 65535),
				tb.longTag(0x8832, 25600), // RecommendedExposureIndex high-ISO fallback
				tb.asciiTag(0x9003, "2026:05:10 16:00:00"),
				tb.asciiTag(0x9291, "12"),
				{tag: 0x927C, typ: 7, cnt: uint32(len(mnBytes)), data: mnBytes},
			}, 0)
			ifd1Off := tb.writeIFD([]ifdTagSpec{
				tb.longTag(0x0201, thumbOff),
				tb.longTag(0x0202, uint32(len(smallThumb))),
			}, 0)
			ifd0Off := tb.writeIFD([]ifdTagSpec{
				tb.asciiTag(0x010F, "OM Digital Solutions"),
				tb.asciiTag(0x0110, "OM-1MarkII"),
				tb.shortTag(0x0112, 1),
				tb.longTag(0x8769, exifOff),
			}, ifd1Off)
			tb.setIFD0(ifd0Off)

			if err := os.WriteFile(path, tb.buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}

			meta, err := Inspect(path)
			if err != nil {
				t.Fatalf("Inspect ORF failed: %v", err)
			}
			if meta.Format != FormatORF || meta.Model != "OM-1MarkII" {
				t.Errorf("ORF format/model mismatch: %+v", meta)
			}
			if meta.ISO != 25600 {
				t.Errorf("ISO = %d, want 25600 from REI fallback", meta.ISO)
			}
			if meta.Lens != "M.ZUIKO DIGITAL ED 12-40mm F2.8 PRO" {
				t.Errorf("ORF lens = %q, want MakerNote Equipment lens", meta.Lens)
			}
			gotPreview, err := ReadRange(path, meta.Preview.Offset, meta.Preview.Length)
			if err != nil || !bytes.Equal(gotPreview, largePreview) {
				t.Errorf("ORF preview mismatch: err=%v len=%d want=%d", err, len(gotPreview), len(largePreview))
			}
			gotThumb, err := ReadRange(path, meta.Thumb.Offset, meta.Thumb.Length)
			if err != nil || !bytes.Equal(gotThumb, smallThumb) {
				t.Errorf("ORF thumb mismatch: err=%v len=%d want=%d", err, len(gotThumb), len(smallThumb))
			}
		})
	}
}

func TestInspectPEF_BigEndian(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "IMGP0001.PEF")

	previewJPEG := makeMinimalJPEG(6192, 4128, 0, 260*1024)
	tb := newTIFFBuilder(binary.BigEndian, false)
	previewOff := tb.appendBlob(previewJPEG)
	exifOff := tb.writeIFD([]ifdTagSpec{
		tb.rationalTag(0x829A, 1, 250),
		tb.rationalTag(0x829D, 40, 10),
		tb.shortTag(0x8827, 100),
		tb.asciiTag(0x9003, "2026:06:01 12:00:00"),
		tb.asciiTag(0x9291, "05"),
	}, 0)
	ifd0Off := tb.writeIFD([]ifdTagSpec{
		tb.asciiTag(0x010F, "RICOH IMAGING COMPANY, LTD."),
		tb.asciiTag(0x0110, "PENTAX K-3 Mark III"),
		tb.longTag(0x0201, previewOff),
		tb.longTag(0x0202, uint32(len(previewJPEG))),
		tb.longTag(0x8769, exifOff),
	}, 0)
	tb.setIFD0(ifd0Off)

	if err := os.WriteFile(path, tb.buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	meta, err := Inspect(path)
	if err != nil {
		t.Fatalf("Inspect PEF failed: %v", err)
	}
	if meta.Format != FormatPEF || meta.Model != "PENTAX K-3 Mark III" || meta.SubSecMs != 50 {
		t.Errorf("PEF metadata mismatch: %+v", meta)
	}
	got, err := ReadRange(path, meta.Preview.Offset, meta.Preview.Length)
	if err != nil || !bytes.Equal(got, previewJPEG) {
		t.Errorf("PEF preview mismatch: err=%v", err)
	}
}

func TestInspect3FR_SkipsLosslessSOF3AndCFARaw(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "B0000001.3FR")

	losslessSOF3 := makeLosslessSOF3JPEG(11656, 8742, 600*1024)
	cfaStripJPEG := makeMinimalJPEG(11656, 8742, 0, 500*1024)
	validPreview := makeMinimalJPEG(2000, 1500, 0, 150*1024)

	tb := newTIFFBuilder(binary.LittleEndian, false)
	sof3Off := tb.appendBlob(losslessSOF3)
	cfaOff := tb.appendBlob(cfaStripJPEG)
	prevOff := tb.appendBlob(validPreview)

	// SubIFD 0: CFA raw strip (PhotometricInterpretation=32803) — must be ignored
	subCFA := tb.writeIFD([]ifdTagSpec{
		tb.shortTag(0x0106, 32803),
		tb.longTag(0x0111, cfaOff),
		tb.longTag(0x0117, uint32(len(cfaStripJPEG))),
	}, 0)
	// SubIFD 1: SOF3 lossless JPEG — must be ignored even though it's the largest blob
	subSOF3 := tb.writeIFD([]ifdTagSpec{
		tb.longTag(0x0201, sof3Off),
		tb.longTag(0x0202, uint32(len(losslessSOF3))),
	}, 0)
	// SubIFD 2: Valid SOF0 preview JPEG — must be selected
	subPreview := tb.writeIFD([]ifdTagSpec{
		tb.longTag(0x0201, prevOff),
		tb.longTag(0x0202, uint32(len(validPreview))),
	}, 0)

	ifd0Off := tb.writeIFD([]ifdTagSpec{
		tb.asciiTag(0x010F, "Hasselblad"),
		tb.asciiTag(0x0110, "X2D 100C"),
		tb.longTag(0x014A, subCFA, subSOF3, subPreview),
	}, 0)
	tb.setIFD0(ifd0Off)

	if err := os.WriteFile(path, tb.buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	meta, err := Inspect(path)
	if err != nil {
		t.Fatalf("Inspect 3FR failed: %v", err)
	}
	if meta.Format != Format3FR || meta.Model != "X2D 100C" {
		t.Errorf("3FR meta mismatch: %+v", meta)
	}
	got, err := ReadRange(path, meta.Preview.Offset, meta.Preview.Length)
	if err != nil || !bytes.Equal(got, validPreview) {
		t.Errorf("3FR should choose SOF0 preview (%d bytes), got %d bytes (err=%v)", len(validPreview), len(got), err)
	}
}

func TestInspectIIQ_And_NRW(t *testing.T) {
	cases := []struct {
		file    string
		wantFmt Format
		makeStr string
		model   string
	}{
		{"CF000001.IIQ", FormatIIQ, "Phase One", "IQ4 150MP"},
		{"DSCN0001.NRW", FormatNRW, "NIKON", "COOLPIX P1100"},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, tc.file)
			previewJPEG := makeMinimalJPEG(2400, 1600, 0, 180*1024)
			tb := newTIFFBuilder(binary.LittleEndian, false)
			prevOff := tb.appendBlob(previewJPEG)
			ifd0Off := tb.writeIFD([]ifdTagSpec{
				tb.asciiTag(0x010F, tc.makeStr),
				tb.asciiTag(0x0110, tc.model),
				tb.longTag(0x0201, prevOff),
				tb.longTag(0x0202, uint32(len(previewJPEG))),
			}, 0)
			tb.setIFD0(ifd0Off)
			if err := os.WriteFile(path, tb.buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			meta, err := Inspect(path)
			if err != nil {
				t.Fatalf("Inspect %s failed: %v", tc.file, err)
			}
			if meta.Format != tc.wantFmt || meta.Model != tc.model {
				t.Errorf("%s meta mismatch: %+v", tc.file, meta)
			}
			got, err := ReadRange(path, meta.Preview.Offset, meta.Preview.Length)
			if err != nil || !bytes.Equal(got, previewJPEG) {
				t.Errorf("%s preview mismatch: err=%v", tc.file, err)
			}
		})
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
