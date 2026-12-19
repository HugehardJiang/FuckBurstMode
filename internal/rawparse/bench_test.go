package rawparse

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkInspectARW(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "DSC0001.ARW")
	// Minimal LE TIFF with ExifIFD + SubSecTimeOriginal + embedded JPEG preview
	tb := newTIFFBuilder(binary.LittleEndian, false)
	preview := makeMinimalJPEG(1600, 1066, 0, 200*1024)
	pOff := tb.appendBlob(preview)
	dtOff := tb.appendBlob([]byte("2026:12:19 12:00:00\x00"))
	subOff := tb.appendBlob([]byte("420\x00"))
	exifOff := tb.writeIFD([]ifdTagSpec{
		{tag: 0x9003, typ: 2, cnt: 20, data: uint32Bytes(binary.LittleEndian, dtOff)},
		{tag: 0x9291, typ: 2, cnt: 4, data: uint32Bytes(binary.LittleEndian, subOff)},
	}, 0)
	ifd0Off := tb.writeIFD([]ifdTagSpec{
		tb.asciiTag(0x010F, "SONY"),
		tb.asciiTag(0x0110, "ILCE-9M3"),
		tb.shortTag(0x0112, 1),
		tb.longTag(0x0201, pOff),
		tb.longTag(0x0202, uint32(len(preview))),
		tb.longTag(0x8769, exifOff),
	}, 0)
	tb.setIFD0(ifd0Off)
	if err := os.WriteFile(path, tb.buf.Bytes(), 0o644); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := Inspect(path); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkInspectJPG(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "IMG_0001.JPG")
	raw := makeMinimalJPEG(4000, 2667, 6, 300*1024)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := Inspect(path); err != nil {
			b.Fatal(err)
		}
	}
}

func uint32Bytes(bo binary.ByteOrder, v uint32) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, bo, v)
	return buf.Bytes()
}
