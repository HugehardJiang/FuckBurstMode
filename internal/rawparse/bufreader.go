package rawparse

import (
	"io"
	"sync"
)

const headBufSize = 128 * 1024 // 128 KiB covers >99% of JPEG APP1, TIFF IFD, ExifIFD, and CR3 moov headers

var headBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, headBufSize)
		return &b
	},
}

// headBufferedReaderAt reads the first 128 KiB of a file in a single syscall and serves
// subsequent random-access ReadAt calls directly from memory, falling back to the underlying
// ReaderAt only when an offset lies past the cached prefix.
type headBufferedReaderAt struct {
	r    io.ReaderAt
	bufP *[]byte
	data []byte
}

func newHeadBufferedReaderAt(r io.ReaderAt, fileSize int64) *headBufferedReaderAt {
	bp := headBufPool.Get().(*[]byte)
	buf := *bp
	want := headBufSize
	if fileSize > 0 && fileSize < int64(want) {
		want = int(fileSize)
	}
	n, _ := r.ReadAt(buf[:want], 0)
	return &headBufferedReaderAt{
		r:    r,
		bufP: bp,
		data: buf[:n],
	}
}

func (b *headBufferedReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, io.ErrUnexpectedEOF
	}
	if off < int64(len(b.data)) {
		avail := int64(len(b.data)) - off
		if int64(len(p)) <= avail {
			return copy(p, b.data[off:off+int64(len(p))]), nil
		}
		// Partial overlap with buffered head: copy prefix then read remainder directly.
		n := copy(p, b.data[off:])
		n2, err := b.r.ReadAt(p[n:], off+int64(n))
		return n + n2, err
	}
	return b.r.ReadAt(p, off)
}

func (b *headBufferedReaderAt) Release() {
	if b.bufP != nil {
		headBufPool.Put(b.bufP)
		b.bufP = nil
		b.data = nil
	}
}
