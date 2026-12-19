package rawparse

import (
	"bytes"
	"encoding/binary"
	"io"
	"strings"
)

const olympusMaxEntries = 256

func (p *tiffParser) parseOlympusMakerNote(makerOff, makerLen int64) {
	if makerOff < p.base || makerLen < 12 {
		return
	}
	if p.fileSize > 0 && makerOff+16 > p.fileSize {
		return
	}

	var hdr [16]byte
	if _, err := p.r.ReadAt(hdr[:], makerOff); err != nil {
		return
	}

	var (
		mbo      binary.ByteOrder
		ifdStart int64
		offBase  int64
	)
	switch {
	case bytes.Equal(hdr[0:8], []byte("OLYMPUS\x00")):
		switch string(hdr[8:10]) {
		case "II":
			mbo = binary.LittleEndian
		case "MM":
			mbo = binary.BigEndian
		default:
			mbo = p.bo
		}
		ifdStart = makerOff + 12
		offBase = makerOff
	case bytes.Equal(hdr[0:6], []byte("OLYMP\x00")):
		mbo = p.bo
		ifdStart = makerOff + 8
		offBase = p.base
	default:
		return
	}

	entries, ok := p.readOlympusIFD(mbo, ifdStart)
	if !ok {
		return
	}

	for _, e := range entries {
		switch e.tag {
		case 0x0100: // ThumbnailImage
			if e.typ != 7 && e.typ != 1 {
				continue
			}
			total := typeSize(e.typ) * int64(e.cnt)
			if total <= 4 {
				continue
			}
			rel := int64(mbo.Uint32(e.val[:]))
			if !p.tryAddOlympusJPEG(offBase+rel, total) && offBase != p.base {
				p.tryAddOlympusJPEG(p.base+rel, total)
			}

		case 0x2020: // CameraSettings sub-IFD (contains full-size PreviewImageStart/Length)
			if (e.typ != 13 && e.typ != 4) || e.cnt != 1 {
				continue
			}
			subOff := offBase + int64(mbo.Uint32(e.val[:]))
			p.parseOlympusCameraSettings(mbo, subOff, offBase)

		case 0x2010: // Equipment sub-IFD (LensModel fallback)
			if p.meta.Lens != "" || (e.typ != 13 && e.typ != 4) || e.cnt != 1 {
				continue
			}
			subOff := offBase + int64(mbo.Uint32(e.val[:]))
			p.parseOlympusEquipment(mbo, subOff, offBase)
		}
	}
}

type olympusEntry struct {
	tag uint16
	typ uint16
	cnt uint32
	val [4]byte
}

func (p *tiffParser) readOlympusIFD(mbo binary.ByteOrder, ifdOffset int64) ([]olympusEntry, bool) {
	if ifdOffset < p.base || (p.fileSize > 0 && ifdOffset+2 > p.fileSize) {
		return nil, false
	}
	var cntBuf [2]byte
	if _, err := p.r.ReadAt(cntBuf[:], ifdOffset); err != nil {
		return nil, false
	}
	num := int(mbo.Uint16(cntBuf[:]))
	if num <= 0 || num > olympusMaxEntries {
		return nil, false
	}
	tableBytes := int64(num) * 12
	if p.fileSize > 0 && ifdOffset+2+tableBytes > p.fileSize {
		return nil, false
	}
	buf := make([]byte, tableBytes)
	if _, err := p.r.ReadAt(buf, ifdOffset+2); err != nil {
		return nil, false
	}
	entries := make([]olympusEntry, num)
	for i := 0; i < num; i++ {
		raw := buf[i*12 : (i+1)*12]
		entries[i].tag = mbo.Uint16(raw[0:2])
		entries[i].typ = mbo.Uint16(raw[2:4])
		entries[i].cnt = mbo.Uint32(raw[4:8])
		copy(entries[i].val[:], raw[8:12])
	}
	return entries, true
}

func (p *tiffParser) parseOlympusCameraSettings(mbo binary.ByteOrder, subOff, offBase int64) {
	entries, ok := p.readOlympusIFD(mbo, subOff)
	if !ok {
		return
	}
	var (
		hasValid     bool
		previewValid uint64 = 1
		previewStart int64
		previewLen   int64
	)
	for _, e := range entries {
		switch e.tag {
		case 0x0100: // PreviewImageValid
			if v, ok := readInlineOrUint(p.r, mbo, offBase, p.fileSize, e); ok {
				hasValid = true
				previewValid = v
			}
		case 0x0101: // PreviewImageStart
			if v, ok := readInlineOrUint(p.r, mbo, offBase, p.fileSize, e); ok {
				previewStart = int64(v)
			}
		case 0x0102: // PreviewImageLength
			if v, ok := readInlineOrUint(p.r, mbo, offBase, p.fileSize, e); ok {
				previewLen = int64(v)
			}
		}
	}
	if (hasValid && previewValid == 0) || previewStart <= 0 || previewLen <= 2 {
		return
	}
	if !p.tryAddOlympusJPEG(offBase+previewStart, previewLen) && offBase != p.base {
		p.tryAddOlympusJPEG(p.base+previewStart, previewLen)
	}
}

func (p *tiffParser) parseOlympusEquipment(mbo binary.ByteOrder, subOff, offBase int64) {
	entries, ok := p.readOlympusIFD(mbo, subOff)
	if !ok {
		return
	}
	for _, e := range entries {
		if e.tag != 0x0203 || (e.typ != 2 && e.typ != 1 && e.typ != 7) {
			continue
		}
		total := typeSize(e.typ) * int64(e.cnt)
		if total <= 0 || total > tiffMaxReadBytes {
			continue
		}
		var b []byte
		if total <= 4 {
			b = e.val[:total]
		} else {
			off := offBase + int64(mbo.Uint32(e.val[:]))
			if off < p.base || (p.fileSize > 0 && off+total > p.fileSize) {
				continue
			}
			b = make([]byte, total)
			if _, err := p.r.ReadAt(b, off); err != nil {
				continue
			}
		}
		if idx := bytes.IndexByte(b, 0); idx >= 0 {
			b = b[:idx]
		}
		if s := strings.TrimSpace(string(b)); s != "" {
			p.meta.Lens = s
			return
		}
	}
}

func (p *tiffParser) tryAddOlympusJPEG(offset, length int64) bool {
	if offset < 0 || length <= 2 {
		return false
	}
	if p.fileSize > 0 && offset+length > p.fileSize {
		return false
	}
	if !hasJPEGSOI(p.r, offset) {
		return false
	}
	p.candidates = append(p.candidates, jpegCandidate{offset: offset, length: length})
	return true
}

func readInlineOrUint(r io.ReaderAt, bo binary.ByteOrder, offBase, fileSize int64, e olympusEntry) (uint64, bool) {
	ts := typeSize(e.typ)
	if ts == 0 || e.cnt == 0 {
		return 0, false
	}
	total := ts * int64(e.cnt)
	var b []byte
	if total <= 4 {
		b = e.val[:total]
	} else {
		off := offBase + int64(bo.Uint32(e.val[:]))
		if off < 0 || (fileSize > 0 && off+ts > fileSize) {
			return 0, false
		}
		b = make([]byte, ts)
		if _, err := r.ReadAt(b, off); err != nil {
			return 0, false
		}
	}
	switch e.typ {
	case 1, 7:
		return uint64(b[0]), true
	case 3:
		if len(b) >= 2 {
			return uint64(bo.Uint16(b[0:2])), true
		}
	case 4, 13:
		if len(b) >= 4 {
			return uint64(bo.Uint32(b[0:4])), true
		}
	}
	return 0, false
}
