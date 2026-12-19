package settle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"fuckburstmode/internal/scanner"
	"fuckburstmode/internal/session"
)

// SettleMode selects how triage decisions are materialized on disk.
type SettleMode string

const (
	ModeCopyPicks SettleMode = "copy_picks"
	ModeMoveSplit SettleMode = "move_split"
	ModeWriteXMP  SettleMode = "write_xmp"
)

// BundleMode controls which files from a RAW+JPG bundle are acted upon.
type BundleMode string

const (
	BundleBoth         BundleMode = "both"
	BundleRawOnly      BundleMode = "raw_only"
	BundleJpgOnly      BundleMode = "jpg_only"
	BundleSplitSubdirs BundleMode = "split_subdirs"
)

// MoveScope controls which triaged groups move_split relocates.
type MoveScope string

const (
	MoveScopePicksAndRejects MoveScope = "picks_and_rejects"
	MoveScopeRejectsOnly     MoveScope = "rejects_only"
)

const copyBufferSize = 1024 * 1024 // 1MB streaming buffer

// SettleRequest configures a dry-run or execution of folder settlement.
type SettleRequest struct {
	Mode            SettleMode `json:"mode"`
	TargetDir       string     `json:"targetDir"`
	BundleMode      BundleMode `json:"bundleMode"`
	MoveScope       MoveScope  `json:"moveScope"`
	IncludeUnmarked bool       `json:"includeUnmarked"`
}

// SettlePreview summarizes expected file counts, byte totals, and warnings before execution.
type SettlePreview struct {
	PickedPhotos     int      `json:"pickedPhotos"`
	RejectedPhotos   int      `json:"rejectedPhotos"`
	TotalFiles       int      `json:"totalFiles"`
	RawFiles         int      `json:"rawFiles"`
	JpgFiles         int      `json:"jpgFiles"`
	TotalBytes       int64    `json:"totalBytes"`
	SourceTotalBytes int64    `json:"sourceTotalBytes"`
	SavedBytes       int64    `json:"savedBytes"`
	SavedPercent     float64  `json:"savedPercent"`
	Warnings         []string `json:"warnings"`
}

// SettleResult reports the outcome of executing a SettleRequest.
type SettleResult struct {
	Mode            SettleMode `json:"mode"`
	ProcessedPhotos int        `json:"processedPhotos"`
	FilesWritten    int        `json:"filesWritten"`
	BytesCopied     int64      `json:"bytesCopied"`
	OutputDir       string     `json:"outputDir"`
	Errors          []string   `json:"errors"`
}

func normalizeRequest(req SettleRequest) SettleRequest {
	if req.Mode == "" {
		req.Mode = ModeCopyPicks
	}
	if req.BundleMode == "" {
		req.BundleMode = BundleBoth
	}
	if req.MoveScope == "" {
		req.MoveScope = MoveScopePicksAndRejects
	}
	return req
}

// DryRun computes file counts, byte projections, and warnings without modifying disk.
func DryRun(photos []scanner.LogicalPhoto, states map[string]session.PhotoState, req SettleRequest) SettlePreview {
	req = normalizeRequest(req)
	preview := SettlePreview{
		Warnings: []string{},
	}

	var rejectedBytes int64
	var missingBundleCount int

	for _, p := range photos {
		st := states[p.ID]
		rawSize := photoRawSize(p)
		jpgSize := photoJpgSize(p)
		preview.SourceTotalBytes += rawSize + jpgSize

		switch st.Mark {
		case session.MarkPick:
			preview.PickedPhotos++
		case session.MarkReject:
			preview.RejectedPhotos++
			rejectedBytes += rawSize + jpgSize
		}

		switch req.Mode {
		case ModeCopyPicks:
			if !isCopySelected(st, req.IncludeUnmarked) {
				continue
			}
			incRaw, incJpg := bundleSelection(p, req.BundleMode)
			if !incRaw && !incJpg {
				missingBundleCount++
				continue
			}
			if incRaw {
				preview.RawFiles++
				preview.TotalFiles++
				preview.TotalBytes += rawSize
			}
			if incJpg {
				preview.JpgFiles++
				preview.TotalFiles++
				preview.TotalBytes += jpgSize
			}

		case ModeMoveSplit:
			if !isMoveSelected(st, req.MoveScope) {
				continue
			}
			incRaw, incJpg := bundleSelection(p, req.BundleMode)
			if !incRaw && !incJpg {
				missingBundleCount++
				continue
			}
			if incRaw {
				preview.RawFiles++
				preview.TotalFiles++
				preview.TotalBytes += rawSize
			}
			if incJpg {
				preview.JpgFiles++
				preview.TotalFiles++
				preview.TotalBytes += jpgSize
			}

		case ModeWriteXMP:
			if !isXMPSelected(st, req.IncludeUnmarked) {
				continue
			}
			if xmpPathForPhoto(p) != "" {
				preview.TotalFiles++
				preview.TotalBytes += int64(len(renderXMP(st)))
			}
		}
	}

	switch req.Mode {
	case ModeCopyPicks:
		if preview.SourceTotalBytes >= preview.TotalBytes {
			preview.SavedBytes = preview.SourceTotalBytes - preview.TotalBytes
		}
		if preview.SourceTotalBytes > 0 {
			preview.SavedPercent = float64(preview.SavedBytes) / float64(preview.SourceTotalBytes) * 100
		}
		if strings.TrimSpace(req.TargetDir) == "" {
			preview.Warnings = append(preview.Warnings, "Target directory is not specified.")
		}
		if preview.PickedPhotos == 0 && !req.IncludeUnmarked {
			preview.Warnings = append(preview.Warnings, "No photos are marked as picked.")
		}
		if targetOverlapsSource(req.TargetDir, photos) {
			preview.Warnings = append(preview.Warnings, "Target directory matches source directory; colliding filenames will be suffixed.")
		}
	case ModeMoveSplit:
		preview.SavedBytes = rejectedBytes
		if preview.SourceTotalBytes > 0 {
			preview.SavedPercent = float64(preview.SavedBytes) / float64(preview.SourceTotalBytes) * 100
		}
		if preview.TotalFiles == 0 {
			preview.Warnings = append(preview.Warnings, "No matching photos to move under current scope.")
		}
	case ModeWriteXMP:
		if preview.TotalFiles == 0 {
			preview.Warnings = append(preview.Warnings, "No marked or rated photos to write XMP sidecars for.")
		}
	}

	if missingBundleCount > 0 {
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("%d selected photo(s) lack files matching bundle mode %q.", missingBundleCount, req.BundleMode))
	}

	return preview
}

// Execute performs the requested settlement operation, reporting per-photo progress.
func Execute(ctx context.Context, photos []scanner.LogicalPhoto, states map[string]session.PhotoState, req SettleRequest, onProgress func(done, total int)) (SettleResult, error) {
	req = normalizeRequest(req)
	result := SettleResult{
		Mode:   req.Mode,
		Errors: []string{},
	}

	if ctx == nil {
		ctx = context.Background()
	}

	switch req.Mode {
	case ModeCopyPicks:
		return executeCopyPicks(ctx, photos, states, req, onProgress, result)
	case ModeMoveSplit:
		return executeMoveSplit(ctx, photos, states, req, onProgress, result)
	case ModeWriteXMP:
		return executeWriteXMP(ctx, photos, states, req, onProgress, result)
	default:
		return result, fmt.Errorf("settle: unsupported mode %q", req.Mode)
	}
}

func executeCopyPicks(ctx context.Context, photos []scanner.LogicalPhoto, states map[string]session.PhotoState, req SettleRequest, onProgress func(done, total int), result SettleResult) (SettleResult, error) {
	targetDir := strings.TrimSpace(req.TargetDir)
	if targetDir == "" {
		return result, errors.New("settle: target directory is required for copy_picks")
	}
	targetDir = filepath.Clean(targetDir)
	result.OutputDir = targetDir

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return result, err
	}
	if req.BundleMode == BundleSplitSubdirs {
		if err := os.MkdirAll(filepath.Join(targetDir, "RAW"), 0o755); err != nil {
			return result, err
		}
		if err := os.MkdirAll(filepath.Join(targetDir, "JPG"), 0o755); err != nil {
			return result, err
		}
	}

	var selected []scanner.LogicalPhoto
	for _, p := range photos {
		if isCopySelected(states[p.ID], req.IncludeUnmarked) {
			selected = append(selected, p)
		}
	}

	total := len(selected)
	if onProgress != nil && total > 0 {
		onProgress(0, total)
	}

	buf := make([]byte, copyBufferSize)
	for i, p := range selected {
		if err := ctx.Err(); err != nil {
			return result, err
		}

		incRaw, incJpg := bundleSelection(p, req.BundleMode)
		photoCopied := false

		if incRaw {
			destDir := targetDir
			if req.BundleMode == BundleSplitSubdirs {
				destDir = filepath.Join(targetDir, "RAW")
			}
			n, err := copyIntoDir(ctx, p.RawPath, destDir, buf)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return result, err
				}
				result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", p.RawPath, err))
			} else {
				result.FilesWritten++
				result.BytesCopied += n
				photoCopied = true
			}
		}

		if incJpg {
			destDir := targetDir
			if req.BundleMode == BundleSplitSubdirs {
				destDir = filepath.Join(targetDir, "JPG")
			}
			n, err := copyIntoDir(ctx, p.JpgPath, destDir, buf)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return result, err
				}
				result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", p.JpgPath, err))
			} else {
				result.FilesWritten++
				result.BytesCopied += n
				photoCopied = true
			}
		}

		if photoCopied {
			result.ProcessedPhotos++
		}
		if onProgress != nil {
			onProgress(i+1, total)
		}
	}

	return result, nil
}

func executeMoveSplit(ctx context.Context, photos []scanner.LogicalPhoto, states map[string]session.PhotoState, req SettleRequest, onProgress func(done, total int), result SettleResult) (SettleResult, error) {
	type moveItem struct {
		photo  scanner.LogicalPhoto
		subDir string
	}
	var items []moveItem
	for _, p := range photos {
		st := states[p.ID]
		if !isMoveSelected(st, req.MoveScope) {
			continue
		}
		sub := "_Rejected"
		if st.Mark == session.MarkPick {
			sub = "_Selected"
		}
		items = append(items, moveItem{photo: p, subDir: sub})
	}

	total := len(items)
	if onProgress != nil && total > 0 {
		onProgress(0, total)
	}

	buf := make([]byte, copyBufferSize)
	for i, item := range items {
		if err := ctx.Err(); err != nil {
			return result, err
		}

		p := item.photo
		baseDir := p.Dir
		if baseDir == "" {
			baseDir = filepath.Dir(p.PreviewSourcePath())
		}
		if result.OutputDir == "" && baseDir != "" {
			result.OutputDir = baseDir
		}

		incRaw, incJpg := bundleSelection(p, req.BundleMode)
		photoMoved := false

		if incRaw {
			destDir := filepath.Join(baseDir, item.subDir)
			if req.BundleMode == BundleSplitSubdirs {
				destDir = filepath.Join(destDir, "RAW")
			}
			n, err := moveIntoDir(ctx, p.RawPath, destDir, buf)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return result, err
				}
				result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", p.RawPath, err))
			} else {
				result.FilesWritten++
				result.BytesCopied += n
				photoMoved = true
			}
		}

		if incJpg {
			destDir := filepath.Join(baseDir, item.subDir)
			if req.BundleMode == BundleSplitSubdirs {
				destDir = filepath.Join(destDir, "JPG")
			}
			n, err := moveIntoDir(ctx, p.JpgPath, destDir, buf)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return result, err
				}
				result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", p.JpgPath, err))
			} else {
				result.FilesWritten++
				result.BytesCopied += n
				photoMoved = true
			}
		}

		if photoMoved {
			result.ProcessedPhotos++
		}
		if onProgress != nil {
			onProgress(i+1, total)
		}
	}

	return result, nil
}

func executeWriteXMP(ctx context.Context, photos []scanner.LogicalPhoto, states map[string]session.PhotoState, req SettleRequest, onProgress func(done, total int), result SettleResult) (SettleResult, error) {
	type xmpItem struct {
		photo scanner.LogicalPhoto
		state session.PhotoState
		path  string
	}
	var items []xmpItem
	for _, p := range photos {
		st := states[p.ID]
		if !isXMPSelected(st, req.IncludeUnmarked) {
			continue
		}
		outPath := xmpPathForPhoto(p)
		if outPath == "" {
			continue
		}
		if result.OutputDir == "" {
			result.OutputDir = filepath.Dir(outPath)
		}
		items = append(items, xmpItem{photo: p, state: st, path: outPath})
	}

	total := len(items)
	if onProgress != nil && total > 0 {
		onProgress(0, total)
	}

	for i, item := range items {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		content := renderXMP(item.state)
		if err := atomicWriteBytes(item.path, content); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", item.path, err))
		} else {
			result.ProcessedPhotos++
			result.FilesWritten++
			result.BytesCopied += int64(len(content))
		}
		if onProgress != nil {
			onProgress(i+1, total)
		}
	}

	return result, nil
}

func isCopySelected(st session.PhotoState, includeUnmarked bool) bool {
	return st.Mark == session.MarkPick || (includeUnmarked && st.Mark == session.MarkUnmarked)
}

func isMoveSelected(st session.PhotoState, scope MoveScope) bool {
	if st.Mark == session.MarkReject {
		return true
	}
	return scope == MoveScopePicksAndRejects && st.Mark == session.MarkPick
}

func isXMPSelected(st session.PhotoState, includeUnmarked bool) bool {
	return st.Mark == session.MarkPick || st.Mark == session.MarkReject || st.Rating > 0 || includeUnmarked
}

func bundleSelection(p scanner.LogicalPhoto, mode BundleMode) (raw bool, jpg bool) {
	hasRaw := p.HasRaw && p.RawPath != ""
	hasJpg := p.HasJpg && p.JpgPath != ""
	switch mode {
	case BundleRawOnly:
		return hasRaw, false
	case BundleJpgOnly:
		return false, hasJpg
	case BundleBoth, BundleSplitSubdirs:
		return hasRaw, hasJpg
	default:
		return hasRaw, hasJpg
	}
}

func photoRawSize(p scanner.LogicalPhoto) int64 {
	if !p.HasRaw || p.RawPath == "" {
		return 0
	}
	if p.RawSize > 0 {
		return p.RawSize
	}
	if info, err := os.Stat(p.RawPath); err == nil {
		return info.Size()
	}
	return 0
}

func photoJpgSize(p scanner.LogicalPhoto) int64 {
	if !p.HasJpg || p.JpgPath == "" {
		return 0
	}
	if p.JpgSize > 0 {
		return p.JpgSize
	}
	if info, err := os.Stat(p.JpgPath); err == nil {
		return info.Size()
	}
	return 0
}

func targetOverlapsSource(targetDir string, photos []scanner.LogicalPhoto) bool {
	if strings.TrimSpace(targetDir) == "" {
		return false
	}
	cleanTarget := filepath.Clean(targetDir)
	for _, p := range photos {
		if p.Dir != "" && strings.EqualFold(filepath.Clean(p.Dir), cleanTarget) {
			return true
		}
	}
	return false
}

func xmpPathForPhoto(p scanner.LogicalPhoto) string {
	src := p.RawPath
	if !p.HasRaw || src == "" {
		src = p.JpgPath
	}
	if src == "" {
		return ""
	}
	ext := filepath.Ext(src)
	return strings.TrimSuffix(src, ext) + ".xmp"
}

func renderXMP(st session.PhotoState) []byte {
	rating := st.Rating
	if rating < 0 {
		rating = 0
	} else if rating > 5 {
		rating = 5
	}

	pickVal := 0
	labelAttr := ""
	switch st.Mark {
	case session.MarkPick:
		pickVal = 1
		labelAttr = "\n      xmp:Label=\"Green\""
	case session.MarkReject:
		pickVal = -1
		labelAttr = "\n      xmp:Label=\"Red\""
	}

	xml := fmt.Sprintf(`<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/" x:xmptk="FuckBurstMode">
  <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
    <rdf:Description rdf:about=""
      xmlns:xmp="http://ns.adobe.com/xap/1.0/"
      xmlns:xmpDM="http://ns.adobe.com/xmp/1.0/DynamicMedia/"
      xmp:Rating="%d"
      xmpDM:pick="%d"%s />
  </rdf:RDF>
</x:xmpmeta>
<?xpacket end="w"?>
`, rating, pickVal, labelAttr)
	return []byte(xml)
}

func uniqueDestPath(destDir, filename string) string {
	candidate := filepath.Join(destDir, filename)
	if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate
	}
	ext := filepath.Ext(filename)
	stem := strings.TrimSuffix(filename, ext)
	for i := 1; ; i++ {
		candidate = filepath.Join(destDir, fmt.Sprintf("%s_%d%s", stem, i, ext))
		if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
}

func copyIntoDir(ctx context.Context, srcPath, destDir string, buf []byte) (int64, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return 0, err
	}
	destPath := uniqueDestPath(destDir, filepath.Base(srcPath))
	return copyFileBuffered(ctx, srcPath, destPath, buf)
}

func moveIntoDir(ctx context.Context, srcPath, destDir string, buf []byte) (int64, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return 0, err
	}
	info, err := os.Stat(srcPath)
	if err != nil {
		return 0, err
	}
	destPath := uniqueDestPath(destDir, filepath.Base(srcPath))

	if err := os.Rename(srcPath, destPath); err == nil {
		return info.Size(), nil
	}
	return moveCrossDeviceFallback(ctx, srcPath, destPath, info.Size(), buf)
}

// moveCrossDeviceFallback copies srcPath to destPath, verifies size, and removes srcPath only after verification.
func moveCrossDeviceFallback(ctx context.Context, srcPath, destPath string, expectedSize int64, buf []byte) (int64, error) {
	written, err := copyFileBuffered(ctx, srcPath, destPath, buf)
	if err != nil {
		return 0, err
	}
	destInfo, err := os.Stat(destPath)
	if err != nil {
		_ = os.Remove(destPath)
		return 0, err
	}
	if destInfo.Size() != expectedSize || written != expectedSize {
		_ = os.Remove(destPath)
		return 0, fmt.Errorf("settle: cross-device copy size mismatch (got %d, want %d)", destInfo.Size(), expectedSize)
	}
	if err := os.Remove(srcPath); err != nil {
		return 0, err
	}
	return written, nil
}

func copyFileBuffered(ctx context.Context, srcPath, destPath string, buf []byte) (int64, error) {
	src, err := os.Open(srcPath)
	if err != nil {
		return 0, err
	}
	defer src.Close()

	srcInfo, err := src.Stat()
	if err != nil {
		return 0, err
	}

	destDir := filepath.Dir(destPath)
	tmp, err := os.CreateTemp(destDir, ".fbm-copy-*.tmp")
	if err != nil {
		return 0, err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	written, err := io.CopyBuffer(tmp, &ctxReader{ctx: ctx, r: src}, buf)
	if err != nil {
		_ = tmp.Close()
		return 0, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return 0, err
	}
	if err := tmp.Close(); err != nil {
		return 0, err
	}

	modTime := srcInfo.ModTime()
	if err := os.Chtimes(tmpPath, modTime, modTime); err != nil {
		return 0, err
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return 0, err
	}
	cleanup = false
	return written, nil
}

func atomicWriteBytes(target string, data []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".fbm-xmp-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
