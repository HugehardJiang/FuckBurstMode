package scanner

import "fuckburstmode/internal/rawparse"

// LogicalPhoto represents a single shutter release, bundling RAW + JPG when both exist.
type LogicalPhoto struct {
	ID         string             `json:"id"`
	BaseName   string             `json:"baseName"`
	Dir        string             `json:"dir"`
	RawPath    string             `json:"rawPath,omitempty"`
	RawFormat  rawparse.Format    `json:"rawFormat,omitempty"`
	RawSize    int64              `json:"rawSize,omitempty"`
	JpgPath    string             `json:"jpgPath,omitempty"`
	JpgSize    int64              `json:"jpgSize,omitempty"`
	HasRaw     bool               `json:"hasRaw"`
	HasJpg     bool               `json:"hasJpg"`
	Meta       rawparse.PhotoMeta `json:"meta"`
	ModTimeMs  int64              `json:"modTimeMs"`
	MetaLoaded bool               `json:"metaLoaded"`
}

// EffectiveTimestampMs returns EXIF millisecond timestamp if available, else file mod time.
func (p LogicalPhoto) EffectiveTimestampMs() int64 {
	if p.Meta.TimestampMs > 0 {
		return p.Meta.TimestampMs
	}
	return p.ModTimeMs
}

// PreviewSourcePath returns the path from which preview bytes should be served.
func (p LogicalPhoto) PreviewSourcePath() string {
	if p.HasJpg && p.JpgPath != "" {
		return p.JpgPath
	}
	return p.RawPath
}
