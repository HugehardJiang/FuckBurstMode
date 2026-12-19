package rawparse

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
)

type jpegHeaderInfo struct {
	width             int
	height            int
	hasTIFF           bool
	tiffMeta          PhotoMeta
	candidates        []jpegCandidate
	hasOwnOrientation bool
	isLossless        bool
}

func scanJPEGHeaders(r io.ReaderAt, size int64, parseFullTIFF bool) (jpegHeaderInfo, error) {
	if size < 2 {
		return jpegHeaderInfo{}, errors.New("file too small for JPEG")
	}
	var soi [2]byte
	if _, err := r.ReadAt(soi[:], 0); err != nil {
		return jpegHeaderInfo{}, err
	}
	if soi[0] != 0xFF || soi[1] != 0xD8 {
		return jpegHeaderInfo{}, errors.New("missing JPEG SOI marker")
	}

	var info jpegHeaderInfo
	offset := int64(2)
	const maxSegments = 512

	for seg := 0; seg < maxSegments && offset < size; seg++ {
		// Read marker prefix 0xFF and marker code.
		var b [1]byte
		for offset < size {
			if _, err := r.ReadAt(b[:], offset); err != nil {
				return info, nil
			}
			offset++
			if b[0] == 0xFF {
				break
			}
		}
		if b[0] != 0xFF {
			break
		}

		// Skip fill 0xFF bytes.
		var marker byte
		for offset < size {
			if _, err := r.ReadAt(b[:], offset); err != nil {
				return info, nil
			}
			offset++
			if b[0] != 0xFF {
				marker = b[0]
				break
			}
		}
		if marker == 0x00 || marker == 0xFF {
			break
		}
		// Stop at SOS (Start of Scan) or EOI.
		if marker == 0xDA || marker == 0xD9 {
			break
		}
		// Standalone markers without length.
		if marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}

		if offset+2 > size {
			break
		}
		var lenBuf [2]byte
		if _, err := r.ReadAt(lenBuf[:], offset); err != nil {
			break
		}
		segLen := int64(binary.BigEndian.Uint16(lenBuf[:]))
		if segLen < 2 {
			break
		}
		payloadOff := offset + 2
		payloadLen := segLen - 2
		if payloadOff+payloadLen > size {
			break
		}

		switch marker {
		case 0xE1: // APP1
			if payloadLen > 6 {
				var sig [6]byte
				if _, err := r.ReadAt(sig[:], payloadOff); err == nil && bytes.Equal(sig[:], []byte("Exif\x00\x00")) {
					tiffBase := payloadOff + 6
					tiffEnd := payloadOff + payloadLen
					if parseFullTIFF {
						if !info.hasTIFF {
							if meta, cands, err := parseTIFF(r, tiffBase, tiffEnd); err == nil {
								info.hasTIFF = true
								info.tiffMeta = meta
								info.candidates = cands
								if meta.Orientation > 0 {
									info.hasOwnOrientation = true
								}
							}
						}
					} else {
						if tiffHasOrientation(r, tiffBase, tiffEnd) {
							info.hasOwnOrientation = true
						}
					}
				}
			}
		case 0xC0, 0xC1, 0xC2: // SOF0..SOF2 (baseline, extended, progressive)
			if payloadLen >= 5 && info.width == 0 {
				var sof [5]byte
				if _, err := r.ReadAt(sof[:], payloadOff); err == nil {
					info.height = int(binary.BigEndian.Uint16(sof[1:3]))
					info.width = int(binary.BigEndian.Uint16(sof[3:5]))
				}
			}
		case 0xC3, 0xC7, 0xCB, 0xCF: // Lossless JPEG (RAW CFA sensor stream, not browser-renderable)
			info.isLossless = true
		}

		offset = payloadOff + payloadLen
	}

	return info, nil
}

func tiffHasOrientation(r io.ReaderAt, baseOffset, endOffset int64) bool {
	var hdr [8]byte
	if _, err := r.ReadAt(hdr[:], baseOffset); err != nil {
		return false
	}
	var bo binary.ByteOrder
	switch {
	case hdr[0] == 'I' && hdr[1] == 'I':
		bo = binary.LittleEndian
	case hdr[0] == 'M' && hdr[1] == 'M':
		bo = binary.BigEndian
	default:
		return false
	}
	if bo.Uint16(hdr[2:4]) != 42 {
		return false
	}
	ifd0Off := int64(bo.Uint32(hdr[4:8]))
	if ifd0Off <= 0 || baseOffset+ifd0Off+2 > endOffset {
		return false
	}
	var cntBuf [2]byte
	if _, err := r.ReadAt(cntBuf[:], baseOffset+ifd0Off); err != nil {
		return false
	}
	cnt := int(bo.Uint16(cntBuf[:]))
	if cnt <= 0 || cnt > tiffMaxTagEntries {
		return false
	}
	if baseOffset+ifd0Off+2+int64(cnt)*12 > endOffset {
		return false
	}
	buf := make([]byte, cnt*12)
	if _, err := r.ReadAt(buf, baseOffset+ifd0Off+2); err != nil {
		return false
	}
	for i := 0; i < cnt; i++ {
		tag := bo.Uint16(buf[i*12 : i*12+2])
		if tag == 0x0112 {
			return true
		}
	}
	return false
}

func probeEmbeddedJPEG(r io.ReaderAt, offset, length int64) (PreviewLoc, bool) {
	loc := PreviewLoc{Offset: offset, Length: length}
	if length <= 2 {
		return loc, false
	}
	sr := io.NewSectionReader(r, offset, length)
	info, err := scanJPEGHeaders(sr, length, false)
	if err != nil {
		return loc, false
	}
	if info.width > 0 && info.height > 0 {
		loc.Width = info.width
		loc.Height = info.height
	}
	loc.HasOwnOrientation = info.hasOwnOrientation
	return loc, info.isLossless
}

func inspectEmbeddedJPEG(r io.ReaderAt, loc *PreviewLoc) {
	probed, _ := probeEmbeddedJPEG(r, loc.Offset, loc.Length)
	*loc = probed
}

func inspectJPEG(r io.ReaderAt, fileSize int64) (PhotoMeta, error) {
	info, err := scanJPEGHeaders(r, fileSize, true)
	if err != nil {
		return PhotoMeta{}, err
	}
	meta := info.tiffMeta
	meta.Format = FormatJPG
	if info.width > 0 && info.height > 0 {
		meta.Width = info.width
		meta.Height = info.height
	}
	meta.Preview = PreviewLoc{
		Offset:            0,
		Length:            fileSize,
		Width:             meta.Width,
		Height:            meta.Height,
		HasOwnOrientation: true,
	}
	if len(info.candidates) > 0 {
		best := info.candidates[0]
		for _, c := range info.candidates[1:] {
			if c.length > best.length {
				best = c
			}
		}
		meta.Thumb = PreviewLoc{
			Offset: best.offset,
			Length: best.length,
		}
		inspectEmbeddedJPEG(r, &meta.Thumb)
	} else {
		meta.Thumb = meta.Preview
	}
	meta.NeedsCSSRotation = false
	return meta, nil
}
