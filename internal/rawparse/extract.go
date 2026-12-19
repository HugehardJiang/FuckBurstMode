package rawparse

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// IsSupportedExt reports whether ext (e.g. ".arw", ".JPG") is a supported image or RAW extension.
func IsSupportedExt(ext string) bool {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".jpg", ".jpeg", ".arw", ".cr2", ".cr3", ".nef", ".dng":
		return true
	default:
		return false
	}
}

// IsRawFormat reports whether f is one of the supported camera RAW formats.
func IsRawFormat(f Format) bool {
	switch f {
	case FormatARW, FormatCR2, FormatCR3, FormatNEF, FormatDNG:
		return true
	default:
		return false
	}
}

// DetectFormat determines the image/RAW format from the file extension, falling back to magic bytes if needed.
func DetectFormat(path string) Format {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return FormatJPG
	case ".arw":
		return FormatARW
	case ".cr2":
		return FormatCR2
	case ".cr3":
		return FormatCR3
	case ".nef":
		return FormatNEF
	case ".dng":
		return FormatDNG
	}

	f, err := os.Open(path)
	if err != nil {
		return FormatUnknown
	}
	defer f.Close()

	var hdr [12]byte
	n, err := f.ReadAt(hdr[:], 0)
	if err != nil && err != io.EOF {
		return FormatUnknown
	}
	if n >= 2 && hdr[0] == 0xFF && hdr[1] == 0xD8 {
		return FormatJPG
	}
	if n >= 12 && bytes.Equal(hdr[4:12], []byte("ftypcrx ")) {
		return FormatCR3
	}
	if n >= 10 && hdr[0] == 'I' && hdr[1] == 'I' && hdr[2] == 0x2A && hdr[3] == 0x00 && hdr[8] == 'C' && hdr[9] == 'R' {
		return FormatCR2
	}
	return FormatUnknown
}

// Inspect parses EXIF metadata and embedded JPEG preview/thumbnail byte ranges without reading the full file.
func Inspect(path string) (PhotoMeta, error) {
	f, err := os.Open(path)
	if err != nil {
		return PhotoMeta{}, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return PhotoMeta{}, err
	}
	size := info.Size()

	// Buffer the first 128 KiB once via a pooled slice to slash Windows ReadAt syscalls from ~60 to 1-2 per photo.
	br := newHeadBufferedReaderAt(f, size)
	defer br.Release()

	format := detectFormatFromReader(path, br)
	switch format {
	case FormatJPG:
		return inspectJPEG(br, size)
	case FormatCR3:
		return inspectCR3(br, size)
	case FormatARW, FormatCR2, FormatNEF, FormatDNG:
		return inspectTIFF(br, size, format)
	default:
		return PhotoMeta{}, fmt.Errorf("unsupported format for %q", path)
	}
}

func detectFormatFromReader(path string, r io.ReaderAt) Format {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return FormatJPG
	case ".arw":
		return FormatARW
	case ".cr2":
		return FormatCR2
	case ".cr3":
		return FormatCR3
	case ".nef":
		return FormatNEF
	case ".dng":
		return FormatDNG
	}

	var hdr [12]byte
	n, err := r.ReadAt(hdr[:], 0)
	if err != nil && err != io.EOF {
		return FormatUnknown
	}
	if n >= 2 && hdr[0] == 0xFF && hdr[1] == 0xD8 {
		return FormatJPG
	}
	if n >= 12 && bytes.Equal(hdr[4:12], []byte("ftypcrx ")) {
		return FormatCR3
	}
	if n >= 10 && hdr[0] == 'I' && hdr[1] == 'I' && hdr[2] == 0x2A && hdr[3] == 0x00 && hdr[8] == 'C' && hdr[9] == 'R' {
		return FormatCR2
	}
	return FormatUnknown
}

// ReadRange reads exactly length bytes starting at offset from path.
func ReadRange(path string, offset, length int64) ([]byte, error) {
	if offset < 0 || length < 0 {
		return nil, errors.New("negative offset or length")
	}
	if length == 0 {
		return []byte{}, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if offset+length > info.Size() {
		return nil, io.ErrUnexpectedEOF
	}

	buf := make([]byte, length)
	sr := io.NewSectionReader(f, offset, length)
	if _, err := io.ReadFull(sr, buf); err != nil {
		return nil, err
	}
	return buf, nil
}
