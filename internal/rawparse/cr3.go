package rawparse

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
)

var (
	canonMetaUUID = [16]byte{
		0x85, 0xc0, 0xb6, 0x87, 0x82, 0x0f, 0x11, 0xe0,
		0x81, 0x11, 0xf4, 0xce, 0x46, 0x2b, 0x6a, 0x48,
	}
	canonPreviewUUID = [16]byte{
		0xea, 0xf4, 0x2b, 0x5e, 0x1c, 0x98, 0x4b, 0x88,
		0xb9, 0xfb, 0xb7, 0xdc, 0x40, 0x6e, 0x4d, 0x16,
	}
)

const (
	maxISOBMFFBoxes   = 2048
	maxSampleTableLen = 1 << 22 // 4 MiB cap for stsz/stco/co64/stsc payloads
)

type isobmffBox struct {
	typ         string
	uuid        [16]byte
	start       int64
	payloadOff  int64
	payloadSize int64
	end         int64
}

func iterISOBMFFBoxes(r io.ReaderAt, start, end int64, fn func(box isobmffBox) error) error {
	offset := start
	for i := 0; i < maxISOBMFFBoxes && offset+8 <= end; i++ {
		var hdr [8]byte
		if _, err := r.ReadAt(hdr[:], offset); err != nil {
			return err
		}
		size32 := binary.BigEndian.Uint32(hdr[0:4])
		typ := string(hdr[4:8])

		headerSize := int64(8)
		var boxSize int64

		switch size32 {
		case 1:
			if offset+16 > end {
				return nil
			}
			var ext [8]byte
			if _, err := r.ReadAt(ext[:], offset+8); err != nil {
				return err
			}
			size64 := binary.BigEndian.Uint64(ext[:])
			if size64 < 16 || size64 > math.MaxInt64 {
				return nil
			}
			boxSize = int64(size64)
			headerSize = 16
		case 0:
			boxSize = end - offset
		default:
			boxSize = int64(size32)
		}

		if boxSize < headerSize {
			return nil
		}
		boxEnd := offset + boxSize
		if boxEnd > end {
			boxEnd = end
		}

		payloadOff := offset + headerSize
		var uuid [16]byte
		if typ == "uuid" {
			if payloadOff+16 > boxEnd {
				return nil
			}
			if _, err := r.ReadAt(uuid[:], payloadOff); err != nil {
				return err
			}
			payloadOff += 16
		}

		box := isobmffBox{
			typ:         typ,
			uuid:        uuid,
			start:       offset,
			payloadOff:  payloadOff,
			payloadSize: boxEnd - payloadOff,
			end:         boxEnd,
		}
		if err := fn(box); err != nil {
			return err
		}
		if boxEnd <= offset {
			break
		}
		offset = boxEnd
	}
	return nil
}

func inspectCR3(r io.ReaderAt, fileSize int64) (PhotoMeta, error) {
	if fileSize < 12 {
		return PhotoMeta{}, errors.New("file too small for CR3")
	}

	var meta PhotoMeta
	meta.Format = FormatCR3
	var candidates []jpegCandidate
	foundMoov := false

	err := iterISOBMFFBoxes(r, 0, fileSize, func(box isobmffBox) error {
		switch box.typ {
		case "moov":
			foundMoov = true
			return parseCR3Moov(r, box, fileSize, &meta, &candidates)
		case "uuid":
			if box.uuid == canonPreviewUUID {
				parseCR3PreviewUUID(r, box, fileSize, &candidates)
			}
		}
		return nil
	})
	if err != nil && !foundMoov {
		return PhotoMeta{}, err
	}
	if !foundMoov && len(candidates) == 0 {
		return PhotoMeta{}, errors.New("missing moov box in CR3")
	}

	selectPreviewAndThumb(r, candidates, &meta)
	return meta, nil
}

func parseCR3Moov(r io.ReaderAt, moov isobmffBox, fileSize int64, meta *PhotoMeta, candidates *[]jpegCandidate) error {
	return iterISOBMFFBoxes(r, moov.payloadOff, moov.end, func(box isobmffBox) error {
		switch box.typ {
		case "uuid":
			switch box.uuid {
			case canonMetaUUID:
				parseCR3MetaUUID(r, box, fileSize, meta, candidates)
			case canonPreviewUUID:
				parseCR3PreviewUUID(r, box, fileSize, candidates)
			}
		case "trak":
			parseCR3Trak(r, box, fileSize, candidates)
		}
		return nil
	})
}

func parseCR3MetaUUID(r io.ReaderAt, box isobmffBox, fileSize int64, meta *PhotoMeta, candidates *[]jpegCandidate) {
	_ = iterISOBMFFBoxes(r, box.payloadOff, box.end, func(child isobmffBox) error {
		switch child.typ {
		case "CMT1":
			if m, cands, err := parseTIFF(r, child.payloadOff, child.end); err == nil {
				mergePhotoMeta(meta, m, false)
				*candidates = append(*candidates, cands...)
			}
		case "CMT2":
			if m, cands, err := parseTIFF(r, child.payloadOff, child.end); err == nil {
				mergePhotoMeta(meta, m, true)
				*candidates = append(*candidates, cands...)
			}
		case "THMB":
			if cand, ok := extractCanonBoxJPEG(r, child, fileSize, true); ok {
				*candidates = append(*candidates, cand)
			}
		}
		return nil
	})
}

func parseCR3PreviewUUID(r io.ReaderAt, box isobmffBox, fileSize int64, candidates *[]jpegCandidate) {
	found := false
	_ = iterISOBMFFBoxes(r, box.payloadOff, box.end, func(child isobmffBox) error {
		if child.typ == "PRVW" {
			found = true
			if cand, ok := extractCanonBoxJPEG(r, child, fileSize, false); ok {
				*candidates = append(*candidates, cand)
			}
		}
		return nil
	})
	if !found && box.payloadSize > 12 {
		// Real Canon CR3 places a 4-byte header before the PRVW box inside this UUID.
		_ = iterISOBMFFBoxes(r, box.payloadOff+4, box.end, func(child isobmffBox) error {
			if child.typ == "PRVW" {
				if cand, ok := extractCanonBoxJPEG(r, child, fileSize, false); ok {
					*candidates = append(*candidates, cand)
				}
			}
			return nil
		})
	}
}

func extractCanonBoxJPEG(r io.ReaderAt, box isobmffBox, fileSize int64, isTHMB bool) (jpegCandidate, bool) {
	if box.payloadSize <= 2 {
		return jpegCandidate{}, false
	}
	probeLen := int64(64)
	if box.payloadSize < probeLen {
		probeLen = box.payloadSize
	}
	buf := make([]byte, probeLen)
	if _, err := r.ReadAt(buf, box.payloadOff); err != nil {
		return jpegCandidate{}, false
	}

	// Direct JPEG without Canon wrapper header.
	if buf[0] == 0xFF && buf[1] == 0xD8 {
		off := box.payloadOff
		length := box.payloadSize
		if fileSize == 0 || off+length <= fileSize {
			return jpegCandidate{offset: off, length: length}, true
		}
		return jpegCandidate{}, false
	}

	// Standard Canon THMB / PRVW header: 16 bytes before JPEG SOI, jpegSize at [8:12] (THMB) or [12:16] (PRVW).
	if len(buf) >= 18 && buf[16] == 0xFF && buf[17] == 0xD8 {
		var jpegSize int64
		if isTHMB {
			jpegSize = int64(binary.BigEndian.Uint32(buf[8:12]))
		} else {
			jpegSize = int64(binary.BigEndian.Uint32(buf[12:16]))
		}
		off := box.payloadOff + 16
		if jpegSize <= 2 || 16+jpegSize > box.payloadSize {
			jpegSize = box.payloadSize - 16
		}
		if fileSize == 0 || off+jpegSize <= fileSize {
			return jpegCandidate{offset: off, length: jpegSize}, true
		}
	}

	// Fallback: scan probe header for SOI + JPEG marker (0xFF 0xD8 0xFF).
	for i := 0; i+2 < len(buf); i++ {
		if buf[i] == 0xFF && buf[i+1] == 0xD8 && buf[i+2] == 0xFF {
			off := box.payloadOff + int64(i)
			length := box.payloadSize - int64(i)
			if length > 2 && (fileSize == 0 || off+length <= fileSize) {
				return jpegCandidate{offset: off, length: length}, true
			}
		}
	}

	return jpegCandidate{}, false
}

func parseCR3Trak(r io.ReaderAt, trak isobmffBox, fileSize int64, candidates *[]jpegCandidate) {
	_ = iterISOBMFFBoxes(r, trak.payloadOff, trak.end, func(box isobmffBox) error {
		if box.typ == "mdia" {
			return iterISOBMFFBoxes(r, box.payloadOff, box.end, func(mBox isobmffBox) error {
				if mBox.typ == "minf" {
					return iterISOBMFFBoxes(r, mBox.payloadOff, mBox.end, func(minfBox isobmffBox) error {
						if minfBox.typ == "stbl" {
							parseCR3Stbl(r, minfBox, fileSize, candidates)
						}
						return nil
					})
				}
				return nil
			})
		}
		return nil
	})
}

type stscEntry struct {
	firstChunk      uint32
	samplesPerChunk uint32
}

func parseCR3Stbl(r io.ReaderAt, stbl isobmffBox, fileSize int64, candidates *[]jpegCandidate) {
	var (
		sampleSizes  []int64
		chunkOffsets []int64
		stscEntries  []stscEntry
	)

	_ = iterISOBMFFBoxes(r, stbl.payloadOff, stbl.end, func(box isobmffBox) error {
		if box.payloadSize <= 0 || box.payloadSize > maxSampleTableLen {
			return nil
		}
		switch box.typ {
		case "stsz":
			buf := make([]byte, box.payloadSize)
			if _, err := r.ReadAt(buf, box.payloadOff); err == nil && len(buf) >= 12 {
				uniformSize := binary.BigEndian.Uint32(buf[4:8])
				count := int(binary.BigEndian.Uint32(buf[8:12]))
				if count <= 0 || count > 100000 {
					return nil
				}
				if uniformSize != 0 {
					sampleSizes = make([]int64, count)
					for i := 0; i < count; i++ {
						sampleSizes[i] = int64(uniformSize)
					}
				} else if len(buf) >= 12+count*4 {
					sampleSizes = make([]int64, count)
					for i := 0; i < count; i++ {
						sampleSizes[i] = int64(binary.BigEndian.Uint32(buf[12+i*4 : 16+i*4]))
					}
				}
			}
		case "stco":
			buf := make([]byte, box.payloadSize)
			if _, err := r.ReadAt(buf, box.payloadOff); err == nil && len(buf) >= 8 {
				count := int(binary.BigEndian.Uint32(buf[4:8]))
				if count > 0 && len(buf) >= 8+count*4 {
					chunkOffsets = make([]int64, count)
					for i := 0; i < count; i++ {
						chunkOffsets[i] = int64(binary.BigEndian.Uint32(buf[8+i*4 : 12+i*4]))
					}
				}
			}
		case "co64":
			buf := make([]byte, box.payloadSize)
			if _, err := r.ReadAt(buf, box.payloadOff); err == nil && len(buf) >= 8 {
				count := int(binary.BigEndian.Uint32(buf[4:8]))
				if count > 0 && len(buf) >= 8+count*8 {
					chunkOffsets = make([]int64, count)
					for i := 0; i < count; i++ {
						off64 := binary.BigEndian.Uint64(buf[8+i*8 : 16+i*8])
						if off64 <= math.MaxInt64 {
							chunkOffsets[i] = int64(off64)
						}
					}
				}
			}
		case "stsc":
			buf := make([]byte, box.payloadSize)
			if _, err := r.ReadAt(buf, box.payloadOff); err == nil && len(buf) >= 8 {
				count := int(binary.BigEndian.Uint32(buf[4:8]))
				if count > 0 && len(buf) >= 8+count*12 {
					stscEntries = make([]stscEntry, count)
					for i := 0; i < count; i++ {
						base := 8 + i*12
						stscEntries[i] = stscEntry{
							firstChunk:      binary.BigEndian.Uint32(buf[base : base+4]),
							samplesPerChunk: binary.BigEndian.Uint32(buf[base+4 : base+8]),
						}
					}
				}
			}
		}
		return nil
	})

	if len(sampleSizes) == 0 || len(chunkOffsets) == 0 {
		return
	}

	addIfJPEG := func(off, sz int64) {
		if sz <= 2 || off < 0 || (fileSize > 0 && off+sz > fileSize) {
			return
		}
		if hasJPEGSOI(r, off) {
			*candidates = append(*candidates, jpegCandidate{offset: off, length: sz})
		}
	}

	if len(stscEntries) > 0 {
		sampleIdx := 0
		entryIdx := 0
		for chunkIdx, chunkOff := range chunkOffsets {
			chunkNum := uint32(chunkIdx + 1)
			for entryIdx+1 < len(stscEntries) && stscEntries[entryIdx+1].firstChunk <= chunkNum {
				entryIdx++
			}
			spc := int(stscEntries[entryIdx].samplesPerChunk)
			off := chunkOff
			for s := 0; s < spc && sampleIdx < len(sampleSizes); s++ {
				sz := sampleSizes[sampleIdx]
				addIfJPEG(off, sz)
				off += sz
				sampleIdx++
			}
		}
		return
	}

	if len(chunkOffsets) == 1 && len(sampleSizes) > 1 {
		off := chunkOffsets[0]
		for _, sz := range sampleSizes {
			addIfJPEG(off, sz)
			off += sz
		}
		return
	}

	n := len(sampleSizes)
	if len(chunkOffsets) < n {
		n = len(chunkOffsets)
	}
	for i := 0; i < n; i++ {
		addIfJPEG(chunkOffsets[i], sampleSizes[i])
	}
}

func mergePhotoMeta(dst *PhotoMeta, src PhotoMeta, preferTimestamps bool) {
	if dst.Make == "" {
		dst.Make = src.Make
	}
	if dst.Model == "" {
		dst.Model = src.Model
	}
	if dst.Lens == "" {
		dst.Lens = src.Lens
	}
	if dst.ExposureTime == "" {
		dst.ExposureTime = src.ExposureTime
	}
	if dst.FNumber == 0 {
		dst.FNumber = src.FNumber
	}
	if dst.ISO == 0 {
		dst.ISO = src.ISO
	}
	if dst.FocalLength == 0 {
		dst.FocalLength = src.FocalLength
	}
	if dst.Orientation == 0 && src.Orientation > 0 {
		dst.Orientation = src.Orientation
	}
	if int64(src.Width)*int64(src.Height) > int64(dst.Width)*int64(dst.Height) {
		dst.Width = src.Width
		dst.Height = src.Height
	}
	if src.TimestampMs > 0 && (dst.TimestampMs == 0 || preferTimestamps) {
		dst.DateTime = src.DateTime
		dst.TimestampMs = src.TimestampMs
		dst.SubSecMs = src.SubSecMs
	}
}
