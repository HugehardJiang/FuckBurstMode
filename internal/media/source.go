package media

import (
	"fuckburstmode/internal/rawparse"
	"fuckburstmode/internal/scanner"
)

// PhotoSource provides zero-copy read access to the single-source-of-truth photo index
// owned by App, eliminating 3x duplication across App, Handler, and Prefetcher at million-photo scale.
type PhotoSource interface {
	GetPhotoByID(id string) (scanner.LogicalPhoto, bool)
	GetPhotoByIndex(idx int) (scanner.LogicalPhoto, bool)
	PhotoCount() int
	UpdatePhotoMeta(id string, meta rawparse.PhotoMeta)
}
