package rawparse

import "time"

// Format identifies the image or RAW container type.
type Format string

const (
	FormatUnknown Format = "UNKNOWN"
	FormatJPG     Format = "JPG"
	FormatARW     Format = "ARW"
	FormatCR2     Format = "CR2"
	FormatCR3     Format = "CR3"
	FormatNEF     Format = "NEF"
	FormatNRW     Format = "NRW"
	FormatDNG     Format = "DNG"
	FormatRAF     Format = "RAF"
	FormatRW2     Format = "RW2"
	FormatRWL     Format = "RWL"
	FormatORF     Format = "ORF"
	FormatPEF     Format = "PEF"
	Format3FR     Format = "3FR"
	FormatIIQ     Format = "IIQ"
)

// PreviewLoc locates an embedded JPEG byte slice inside a RAW or JPEG file.
type PreviewLoc struct {
	Offset            int64 `json:"offset"`
	Length            int64 `json:"length"`
	Width             int   `json:"width"`
	Height            int   `json:"height"`
	HasOwnOrientation bool  `json:"hasOwnOrientation"`
}

// PhotoMeta holds EXIF metadata and embedded JPEG preview offsets.
type PhotoMeta struct {
	Format            Format     `json:"format"`
	DateTime          time.Time  `json:"dateTime"`
	TimestampMs       int64      `json:"timestampMs"`
	SubSecMs          int        `json:"subSecMs"`
	Make              string     `json:"make"`
	Model             string     `json:"model"`
	Lens              string     `json:"lens"`
	FocalLength       float64    `json:"focalLength"`
	FNumber           float64    `json:"fNumber"`
	ExposureTime      string     `json:"exposureTime"`
	ISO               int        `json:"iso"`
	Orientation       int        `json:"orientation"`
	Width             int        `json:"width"`
	Height            int        `json:"height"`
	Preview           PreviewLoc `json:"preview"`
	Thumb             PreviewLoc `json:"thumb"`
	NeedsCSSRotation  bool       `json:"needsCssRotation"`
}
