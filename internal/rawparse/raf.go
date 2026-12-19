package rawparse

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
)

const (
	rafHeaderSize    = 0x60
	rafMagic         = "FUJIFILMCCD-RAW "
	rafModelOffset   = 0x1C
	rafModelLen      = 0x20
	rafJPEGOffField  = 0x54
	rafJPEGLenField  = 0x58
)

func inspectRAF(r io.ReaderAt, fileSize int64) (PhotoMeta, error) {
	if fileSize < rafHeaderSize {
		return PhotoMeta{}, errors.New("file too small for RAF")
	}

	var hdr [rafHeaderSize]byte
	if _, err := r.ReadAt(hdr[:], 0); err != nil {
		return PhotoMeta{}, err
	}
	if !bytes.Equal(hdr[0:len(rafMagic)], []byte(rafMagic)) {
		return PhotoMeta{}, errors.New("invalid RAF magic header")
	}

	jpegOffset := int64(binary.BigEndian.Uint32(hdr[rafJPEGOffField : rafJPEGOffField+4]))
	jpegLength := int64(binary.BigEndian.Uint32(hdr[rafJPEGLenField : rafJPEGLenField+4]))
	if jpegOffset < 0x5C || jpegLength <= 2 || (fileSize > 0 && jpegOffset+jpegLength > fileSize) {
		return PhotoMeta{}, errors.New("invalid RAF embedded JPEG bounds")
	}
	if !hasJPEGSOI(r, jpegOffset) {
		return PhotoMeta{}, errors.New("missing SOI marker in RAF embedded JPEG")
	}

	sr := io.NewSectionReader(r, jpegOffset, jpegLength)
	info, err := scanJPEGHeaders(sr, jpegLength, true)
	if err != nil {
		return PhotoMeta{}, err
	}

	meta := info.tiffMeta
	meta.Format = FormatRAF
	if meta.Make == "" {
		meta.Make = "FUJIFILM"
	}
	if meta.Model == "" {
		meta.Model = trimCString(hdr[rafModelOffset : rafModelOffset+rafModelLen])
	}
	if meta.Width == 0 || meta.Height == 0 {
		meta.Width = info.width
		meta.Height = info.height
	}

	candidates := make([]jpegCandidate, 0, 1+len(info.candidates))
	candidates = append(candidates, jpegCandidate{offset: jpegOffset, length: jpegLength})
	for _, c := range info.candidates {
		candidates = append(candidates, jpegCandidate{
			offset: jpegOffset + c.offset,
			length: c.length,
		})
	}

	selectPreviewAndThumb(r, candidates, &meta)
	return meta, nil
}

func trimCString(b []byte) string {
	if idx := bytes.IndexByte(b, 0); idx >= 0 {
		b = b[:idx]
	}
	return strings.TrimSpace(string(b))
}
