package rawparse

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	tiffMaxIFDs      = 128
	tiffMaxTagEntries = 4096
	tiffMaxReadBytes  = 1 << 20 // 1 MiB cap for any single EXIF tag payload
)

type ifdRole int

const (
	roleMain ifdRole = iota
	roleSub
	roleExif
	roleOther
)

type jpegCandidate struct {
	offset int64
	length int64
}

type tiffParser struct {
	r        io.ReaderAt
	base     int64
	fileSize int64
	bo       binary.ByteOrder
	magic    uint16
	format   Format
	visited  map[int64]bool
	ifdCount int

	meta       PhotoMeta
	candidates []jpegCandidate
	rw2Jpg     jpegCandidate

	dateTimeOriginal  string
	dateTimeDigitized string
	dateTimeFallback  string
	subSecOriginal    string
	subSecFallback    string
	hasOrientation    bool
	hasExifOrient     bool
}

func typeSize(typ uint16) int64 {
	switch typ {
	case 1, 2, 6, 7: // BYTE, ASCII, SBYTE, UNDEFINED
		return 1
	case 3, 8: // SHORT, SSHORT
		return 2
	case 4, 9, 11, 13: // LONG, SLONG, FLOAT, IFD
		return 4
	case 5, 10, 12: // RATIONAL, SRATIONAL, DOUBLE
		return 8
	default:
		return 0
	}
}

// parseTIFF parses a TIFF/EXIF structure starting at baseOffset inside r.
func parseTIFF(r io.ReaderAt, baseOffset, fileSize int64) (PhotoMeta, []jpegCandidate, error) {
	meta, candidates, _, err := parseTIFFWithFormat(r, baseOffset, fileSize, FormatUnknown)
	return meta, candidates, err
}

func parseTIFFWithFormat(r io.ReaderAt, baseOffset, fileSize int64, format Format) (PhotoMeta, []jpegCandidate, jpegCandidate, error) {
	var hdr [8]byte
	if _, err := r.ReadAt(hdr[:], baseOffset); err != nil {
		return PhotoMeta{}, nil, jpegCandidate{}, fmt.Errorf("read TIFF header: %w", err)
	}

	var bo binary.ByteOrder
	switch {
	case hdr[0] == 'I' && hdr[1] == 'I':
		bo = binary.LittleEndian
	case hdr[0] == 'M' && hdr[1] == 'M':
		bo = binary.BigEndian
	default:
		return PhotoMeta{}, nil, jpegCandidate{}, errors.New("invalid TIFF byte order")
	}

	magic := bo.Uint16(hdr[2:4])
	switch magic {
	case 42, 0x0055, 0x4F52, 0x5352: // Standard TIFF, Panasonic/Leica RW2/RWL, Olympus 12-bit/16-bit ORF
	default:
		return PhotoMeta{}, nil, jpegCandidate{}, errors.New("invalid TIFF magic number")
	}

	ifd0Offset := int64(bo.Uint32(hdr[4:8]))
	p := &tiffParser{
		r:        r,
		base:     baseOffset,
		fileSize: fileSize,
		bo:       bo,
		magic:    magic,
		format:   format,
		visited:  make(map[int64]bool),
	}

	p.walkIFDChain(ifd0Offset, roleMain)
	p.finalizeTimestamps()
	return p.meta, p.candidates, p.rw2Jpg, nil
}

func (p *tiffParser) walkIFDChain(startOffset int64, initialRole ifdRole) {
	offset := startOffset
	role := initialRole
	for offset > 0 {
		if p.ifdCount >= tiffMaxIFDs || p.visited[offset] {
			return
		}
		if p.fileSize > 0 && p.base+offset+2 > p.fileSize {
			return
		}
		p.visited[offset] = true
		p.ifdCount++

		nextOffset := p.parseIFD(offset, role)
		offset = nextOffset
		// Subsequent IFDs in the top-level chain (IFD1, IFD2, ...) are secondary.
		if role == roleMain {
			role = roleOther
		}
	}
}

func (p *tiffParser) parseIFD(offset int64, role ifdRole) int64 {
	var countBuf [2]byte
	if _, err := p.r.ReadAt(countBuf[:], p.base+offset); err != nil {
		return 0
	}
	numEntries := int(p.bo.Uint16(countBuf[:]))
	if numEntries <= 0 || numEntries > tiffMaxTagEntries {
		return 0
	}

	bufSize := numEntries*12 + 4
	if p.fileSize > 0 && p.base+offset+2+int64(bufSize) > p.fileSize {
		return 0
	}
	buf := make([]byte, bufSize)
	if _, err := p.r.ReadAt(buf, p.base+offset+2); err != nil {
		return 0
	}

	var (
		jpgOffset      int64 = -1
		jpgLength      int64
		stripOffsets   []uint64
		stripCounts    []uint64
		ifdWidth       int
		ifdHeight      int
		ifdPhotometric uint64
	)

	for i := 0; i < numEntries; i++ {
		entry := buf[i*12 : (i+1)*12]
		tag := p.bo.Uint16(entry[0:2])
		typ := p.bo.Uint16(entry[2:4])
		cnt := p.bo.Uint32(entry[4:8])
		valField := entry[8:12]

		switch tag {
		case 0x0100, 0xA002: // ImageWidth, PixelXDimension
			if v, ok := p.readFirstUint(typ, cnt, valField); ok && v > 0 {
				ifdWidth = int(v)
			}
		case 0x0101, 0xA003: // ImageLength, PixelYDimension
			if v, ok := p.readFirstUint(typ, cnt, valField); ok && v > 0 {
				ifdHeight = int(v)
			}
		case 0x0106: // PhotometricInterpretation
			if v, ok := p.readFirstUint(typ, cnt, valField); ok {
				ifdPhotometric = v
			}
		case 0x0002: // Panasonic RW2/RWL SensorWidth / Width
			if p.magic == 0x0055 && ifdWidth == 0 {
				if v, ok := p.readFirstUint(typ, cnt, valField); ok && v > 0 {
					ifdWidth = int(v)
				}
			}
		case 0x0003: // Panasonic RW2/RWL SensorHeight / Height
			if p.magic == 0x0055 && ifdHeight == 0 {
				if v, ok := p.readFirstUint(typ, cnt, valField); ok && v > 0 {
					ifdHeight = int(v)
				}
			}
		case 0x0017: // Panasonic RW2/RWL ISO
			if p.magic == 0x0055 && p.meta.ISO == 0 {
				if v, ok := p.readFirstUint(typ, cnt, valField); ok && v > 0 {
					p.meta.ISO = int(v)
				}
			}
		case 0x002E: // Panasonic RW2/RWL JpgFromRaw (read offset+length only, never load multi-MB payload)
			if p.magic == 0x0055 {
				ts := typeSize(typ)
				total := ts * int64(cnt)
				if total > 4 {
					off := p.base + int64(p.bo.Uint32(valField))
					if off >= p.base && (p.fileSize == 0 || off+total <= p.fileSize) && hasJPEGSOI(p.r, off) {
						cand := jpegCandidate{offset: off, length: total}
						p.candidates = append(p.candidates, cand)
						if cand.length > p.rw2Jpg.length {
							p.rw2Jpg = cand
						}
					}
				}
			}
		case 0x927C: // MakerNote (Olympus ORF preview JPEG & lens model)
			if p.magic == 0x4F52 || p.magic == 0x5352 || p.format == FormatORF {
				ts := typeSize(typ)
				total := ts * int64(cnt)
				if total > 12 {
					makerOff := p.base + int64(p.bo.Uint32(valField))
					p.parseOlympusMakerNote(makerOff, total)
				}
			}
		case 0x8832: // RecommendedExposureIndex (high-ISO fallback)
			if p.meta.ISO == 0 || p.meta.ISO == 65535 {
				if v, ok := p.readFirstUint(typ, cnt, valField); ok && v > 0 {
					p.meta.ISO = int(v)
				}
			}
		case 0x010F: // Make
			if s := p.readASCII(typ, cnt, valField); s != "" {
				if role == roleMain || p.meta.Make == "" {
					p.meta.Make = s
				}
			}
		case 0x0110: // Model
			if s := p.readASCII(typ, cnt, valField); s != "" {
				if role == roleMain || p.meta.Model == "" {
					p.meta.Model = s
				}
			}
		case 0x0112: // Orientation
			if v, ok := p.readFirstUint(typ, cnt, valField); ok && v > 0 {
				if role == roleMain || (!p.hasOrientation && role != roleOther) {
					p.meta.Orientation = int(v)
					p.hasOrientation = true
				}
				if role == roleMain || role == roleExif {
					p.hasExifOrient = true
				}
			}
		case 0x0132: // DateTime
			if s := p.readASCII(typ, cnt, valField); s != "" && p.dateTimeFallback == "" {
				p.dateTimeFallback = s
			}
		case 0x014A: // SubIFDs
			for _, subOff := range p.readUints(typ, cnt, valField) {
				if subOff > 0 {
					p.walkIFDChain(int64(subOff), roleSub)
				}
			}
		case 0x8769: // ExifIFD
			if v, ok := p.readFirstUint(typ, cnt, valField); ok && v > 0 {
				p.walkIFDChain(int64(v), roleExif)
			}
		case 0x9003: // DateTimeOriginal
			if s := p.readASCII(typ, cnt, valField); s != "" && p.dateTimeOriginal == "" {
				p.dateTimeOriginal = s
			}
		case 0x9004: // DateTimeDigitized
			if s := p.readASCII(typ, cnt, valField); s != "" && p.dateTimeDigitized == "" {
				p.dateTimeDigitized = s
			}
		case 0x9290: // SubSecTime
			if s := p.readASCII(typ, cnt, valField); s != "" && p.subSecFallback == "" {
				p.subSecFallback = s
			}
		case 0x9291: // SubSecTimeOriginal
			if s := p.readASCII(typ, cnt, valField); s != "" && p.subSecOriginal == "" {
				p.subSecOriginal = s
			}
		case 0x829A: // ExposureTime
			if num, den, ok := p.readRational(typ, cnt, valField); ok {
				if s := formatExposureTime(num, den); s != "" {
					p.meta.ExposureTime = s
				}
			}
		case 0x829D: // FNumber
			if num, den, ok := p.readRational(typ, cnt, valField); ok && den > 0 {
				p.meta.FNumber = float64(num) / float64(den)
			}
		case 0x8827: // ISOSpeedRatings
			for _, v := range p.readUints(typ, cnt, valField) {
				if v > 0 {
					p.meta.ISO = int(v)
					break
				}
			}
		case 0x920A: // FocalLength
			if num, den, ok := p.readRational(typ, cnt, valField); ok && den > 0 {
				p.meta.FocalLength = float64(num) / float64(den)
			}
		case 0xA434: // LensModel
			if s := p.readASCII(typ, cnt, valField); s != "" && p.meta.Lens == "" {
				p.meta.Lens = s
			}
		case 0x0201: // JPEGInterchangeFormat
			if v, ok := p.readFirstUint(typ, cnt, valField); ok {
				jpgOffset = p.base + int64(v)
			}
		case 0x0202: // JPEGInterchangeFormatLength
			if v, ok := p.readFirstUint(typ, cnt, valField); ok {
				jpgLength = int64(v)
			}
		case 0x0111: // StripOffsets
			stripOffsets = p.readUints(typ, cnt, valField)
		case 0x0117: // StripByteCounts
			stripCounts = p.readUints(typ, cnt, valField)
		}
	}

	if role != roleOther && ifdWidth > 0 && ifdHeight > 0 {
		if int64(ifdWidth)*int64(ifdHeight) > int64(p.meta.Width)*int64(p.meta.Height) {
			p.meta.Width = ifdWidth
			p.meta.Height = ifdHeight
		}
	}

	if jpgOffset >= p.base && jpgLength > 2 {
		p.addCandidateIfJPEG(jpgOffset, jpgLength)
	}

	if ifdPhotometric != 32803 && ifdPhotometric != 34892 && len(stripOffsets) > 0 && len(stripOffsets) == len(stripCounts) {
		startOff := p.base + int64(stripOffsets[0])
		totalLen := int64(stripCounts[0])
		for i := 1; i < len(stripOffsets); i++ {
			if stripOffsets[i] == stripOffsets[i-1]+stripCounts[i-1] {
				totalLen += int64(stripCounts[i])
			} else {
				break
			}
		}
		if totalLen > 2 {
			p.addCandidateIfJPEG(startOff, totalLen)
		}
	}

	nextOffset := int64(p.bo.Uint32(buf[numEntries*12 : numEntries*12+4]))
	return nextOffset
}

func (p *tiffParser) addCandidateIfJPEG(offset, length int64) {
	if offset < 0 || length <= 2 {
		return
	}
	if p.fileSize > 0 && offset+length > p.fileSize {
		return
	}
	if hasJPEGSOI(p.r, offset) {
		p.candidates = append(p.candidates, jpegCandidate{offset: offset, length: length})
	}
}

func hasJPEGSOI(r io.ReaderAt, offset int64) bool {
	var sig [2]byte
	if _, err := r.ReadAt(sig[:], offset); err != nil {
		return false
	}
	return sig[0] == 0xFF && sig[1] == 0xD8
}

func (p *tiffParser) readTagBytes(typ uint16, cnt uint32, valField []byte) []byte {
	ts := typeSize(typ)
	if ts == 0 || cnt == 0 {
		return nil
	}
	total := ts * int64(cnt)
	if total <= 0 || total > tiffMaxReadBytes {
		return nil
	}
	if total <= 4 {
		out := make([]byte, total)
		copy(out, valField[:total])
		return out
	}
	off := p.base + int64(p.bo.Uint32(valField))
	if off < p.base || (p.fileSize > 0 && off+total > p.fileSize) {
		return nil
	}
	out := make([]byte, total)
	if _, err := p.r.ReadAt(out, off); err != nil {
		return nil
	}
	return out
}

func (p *tiffParser) readASCII(typ uint16, cnt uint32, valField []byte) string {
	if typ != 2 && typ != 1 && typ != 7 {
		return ""
	}
	b := p.readTagBytes(typ, cnt, valField)
	if len(b) == 0 {
		return ""
	}
	if idx := strings.IndexByte(string(b), 0); idx >= 0 {
		b = b[:idx]
	}
	return strings.TrimSpace(string(b))
}

func (p *tiffParser) readUints(typ uint16, cnt uint32, valField []byte) []uint64 {
	b := p.readTagBytes(typ, cnt, valField)
	if len(b) == 0 {
		return nil
	}
	switch typ {
	case 1, 7: // BYTE, UNDEFINED
		res := make([]uint64, len(b))
		for i, v := range b {
			res[i] = uint64(v)
		}
		return res
	case 3: // SHORT
		n := len(b) / 2
		res := make([]uint64, n)
		for i := 0; i < n; i++ {
			res[i] = uint64(p.bo.Uint16(b[i*2 : i*2+2]))
		}
		return res
	case 4, 13: // LONG, IFD
		n := len(b) / 4
		res := make([]uint64, n)
		for i := 0; i < n; i++ {
			res[i] = uint64(p.bo.Uint32(b[i*4 : i*4+4]))
		}
		return res
	default:
		return nil
	}
}

func (p *tiffParser) readFirstUint(typ uint16, cnt uint32, valField []byte) (uint64, bool) {
	vals := p.readUints(typ, cnt, valField)
	if len(vals) == 0 {
		return 0, false
	}
	return vals[0], true
}

func (p *tiffParser) readRational(typ uint16, cnt uint32, valField []byte) (uint32, uint32, bool) {
	if (typ != 5 && typ != 10) || cnt == 0 {
		return 0, 0, false
	}
	b := p.readTagBytes(typ, 1, valField)
	if len(b) < 8 {
		return 0, 0, false
	}
	num := p.bo.Uint32(b[0:4])
	den := p.bo.Uint32(b[4:8])
	return num, den, true
}

func (p *tiffParser) finalizeTimestamps() {
	dtStr := p.dateTimeOriginal
	subStr := p.subSecOriginal
	if dtStr == "" {
		dtStr = p.dateTimeDigitized
	}
	if dtStr == "" {
		dtStr = p.dateTimeFallback
		if subStr == "" {
			subStr = p.subSecFallback
		}
	}
	if dtStr == "" {
		return
	}
	t, err := parseExifDateTime(dtStr)
	if err != nil {
		return
	}
	ms := parseSubSecMs(subStr)
	t = t.Add(time.Duration(ms) * time.Millisecond)
	p.meta.DateTime = t
	p.meta.SubSecMs = ms
	p.meta.TimestampMs = t.UnixMilli()
}

func parseExifDateTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if len(s) < 19 {
		return time.Time{}, errors.New("short datetime")
	}
	return time.Parse("2006:01:02 15:04:05", s[:19])
}

func parseSubSecMs(s string) int {
	s = strings.TrimSpace(s)
	var digits [3]byte
	n := 0
	for i := 0; i < len(s) && n < 3; i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			digits[n] = c
			n++
		} else if n > 0 {
			break
		}
	}
	if n == 0 {
		return 0
	}
	for n < 3 {
		digits[n] = '0'
		n++
	}
	v, _ := strconv.Atoi(string(digits[:]))
	return v
}

func formatExposureTime(num, den uint32) string {
	if num == 0 || den == 0 {
		return ""
	}
	val := float64(num) / float64(den)
	if val >= 0.4 {
		s := strconv.FormatFloat(math.Round(val*100)/100, 'f', -1, 64)
		return s + "s"
	}
	if den%num == 0 {
		return fmt.Sprintf("1/%ds", den/num)
	}
	recip := math.Round(float64(den) / float64(num))
	if recip < 1 {
		recip = 1
	}
	return fmt.Sprintf("1/%.0fs", recip)
}

func selectPreviewAndThumb(r io.ReaderAt, candidates []jpegCandidate, meta *PhotoMeta) {
	if len(candidates) == 0 {
		meta.NeedsCSSRotation = meta.Orientation > 1 && !meta.Preview.HasOwnOrientation
		return
	}

	// Deduplicate by (offset, length) and probe embedded JPEGs once, filtering out lossless SOF3 RAW streams.
	type probedCandidate struct {
		cand jpegCandidate
		loc  PreviewLoc
	}
	probed := make([]probedCandidate, 0, len(candidates))
	seen := make(map[jpegCandidate]bool, len(candidates))
	for _, c := range candidates {
		if c.length <= 2 || seen[c] {
			continue
		}
		seen[c] = true
		loc, isLossless := probeEmbeddedJPEG(r, c.offset, c.length)
		if isLossless {
			continue
		}
		probed = append(probed, probedCandidate{cand: c, loc: loc})
	}
	if len(probed) == 0 {
		meta.NeedsCSSRotation = meta.Orientation > 1 && !meta.Preview.HasOwnOrientation
		return
	}

	largest := probed[0]
	for _, c := range probed[1:] {
		if c.cand.length > largest.cand.length {
			largest = c
		}
	}

	const (
		minThumbBytes = 8 * 1024
		maxThumbBytes = 450 * 1024
	)

	var thumb probedCandidate
	foundInRange := false
	for _, c := range probed {
		if len(probed) > 1 && c.cand == largest.cand {
			continue
		}
		if c.cand.length >= minThumbBytes && c.cand.length <= maxThumbBytes {
			if !foundInRange || c.cand.length < thumb.cand.length {
				thumb = c
				foundInRange = true
			}
		}
	}
	if !foundInRange {
		thumb = probed[0]
		for _, c := range probed[1:] {
			if c.cand.length < thumb.cand.length {
				thumb = c
			}
		}
	}

	meta.Preview = largest.loc
	if meta.Width == 0 || meta.Height == 0 {
		meta.Width = meta.Preview.Width
		meta.Height = meta.Preview.Height
	}

	if thumb.cand == largest.cand {
		meta.Thumb = meta.Preview
	} else {
		meta.Thumb = thumb.loc
	}

	meta.NeedsCSSRotation = meta.Orientation > 1 && !meta.Preview.HasOwnOrientation
}

func inspectTIFF(r io.ReaderAt, fileSize int64, format Format) (PhotoMeta, error) {
	meta, candidates, rw2Jpg, err := parseTIFFWithFormat(r, 0, fileSize, format)
	if err != nil {
		return PhotoMeta{}, err
	}
	if rw2Jpg.length > 2 &&
		(meta.TimestampMs == 0 || meta.ExposureTime == "" || meta.Lens == "" ||
			meta.ISO == 0 || meta.FNumber == 0 || meta.FocalLength == 0 ||
			meta.Orientation == 0 || len(candidates) <= 1) {
		sr := io.NewSectionReader(r, rw2Jpg.offset, rw2Jpg.length)
		if info, err := scanJPEGHeaders(sr, rw2Jpg.length, true); err == nil {
			mergePhotoMeta(&meta, info.tiffMeta, meta.TimestampMs == 0)
			for _, c := range info.candidates {
				candidates = append(candidates, jpegCandidate{
					offset: rw2Jpg.offset + c.offset,
					length: c.length,
				})
			}
		}
	}
	meta.Format = format
	selectPreviewAndThumb(r, candidates, &meta)
	return meta, nil
}
