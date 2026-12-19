package burst

import (
	"fmt"
	"sort"
	"strings"

	"fuckburstmode/internal/rawparse"
	"fuckburstmode/internal/scanner"
)

const DefaultThresholdMs int64 = 650

// BurstGroup represents a sequence of photos belonging to a single burst or standalone shot.
type BurstGroup struct {
	ID           string   `json:"id"`
	Index        int      `json:"index"`
	PhotoIDs     []string `json:"photoIds"`
	CoverPhotoID string   `json:"coverPhotoId"`
	StartTimeMs  int64    `json:"startTimeMs"`
	EndTimeMs    int64    `json:"endTimeMs"`
	DurationMs   int64    `json:"durationMs"`
	CameraKey    string   `json:"cameraKey"`
}

// Cluster groups photos into burst sequences based on timestamp deltas (<= thresholdMs)
// and compatible camera models. If thresholdMs <= 0, DefaultThresholdMs (650ms) is used.
func Cluster(photos []scanner.LogicalPhoto, thresholdMs int64) []BurstGroup {
	if len(photos) == 0 {
		return []BurstGroup{}
	}
	if thresholdMs <= 0 {
		thresholdMs = DefaultThresholdMs
	}

	sorted := make([]scanner.LogicalPhoto, len(photos))
	copy(sorted, photos)
	sort.SliceStable(sorted, func(i, j int) bool {
		ti := sorted[i].EffectiveTimestampMs()
		tj := sorted[j].EffectiveTimestampMs()
		if ti != tj {
			return ti < tj
		}
		li := strings.ToLower(sorted[i].BaseName)
		lj := strings.ToLower(sorted[j].BaseName)
		if li != lj {
			return li < lj
		}
		return sorted[i].BaseName < sorted[j].BaseName
	})

	groups := make([]BurstGroup, 0, len(sorted))
	lastByCam := make(map[string]int)
	lastIdx := -1

	for _, p := range sorted {
		ts := p.EffectiveTimestampMs()
		cam := buildCameraKey(p.Meta)
		camNorm := strings.ToLower(cam)

		targetIdx := -1
		if camNorm != "" {
			if idx, ok := lastByCam[camNorm]; ok && ts-groups[idx].EndTimeMs <= thresholdMs {
				targetIdx = idx
			} else if lastIdx >= 0 && groups[lastIdx].CameraKey == "" && ts-groups[lastIdx].EndTimeMs <= thresholdMs {
				targetIdx = lastIdx
				groups[lastIdx].CameraKey = cam
				lastByCam[camNorm] = lastIdx
			}
		} else if lastIdx >= 0 && ts-groups[lastIdx].EndTimeMs <= thresholdMs {
			targetIdx = lastIdx
		}

		if targetIdx >= 0 {
			g := &groups[targetIdx]
			g.PhotoIDs = append(g.PhotoIDs, p.ID)
			g.EndTimeMs = ts
			g.DurationMs = g.EndTimeMs - g.StartTimeMs
			lastIdx = targetIdx
		} else {
			groups = append(groups, BurstGroup{
				PhotoIDs:     []string{p.ID},
				CoverPhotoID: p.ID,
				StartTimeMs:  ts,
				EndTimeMs:    ts,
				DurationMs:   0,
				CameraKey:    cam,
			})
			targetIdx = len(groups) - 1
			lastIdx = targetIdx
			if camNorm != "" {
				lastByCam[camNorm] = targetIdx
			}
		}
	}

	for i := range groups {
		groups[i].Index = i
		if groups[i].CoverPhotoID != "" {
			groups[i].ID = "burst-" + groups[i].CoverPhotoID
		} else {
			groups[i].ID = fmt.Sprintf("burst-%d", i)
		}
	}

	return groups
}

func buildCameraKey(meta rawparse.PhotoMeta) string {
	makeStr := strings.TrimSpace(meta.Make)
	modelStr := strings.TrimSpace(meta.Model)
	switch {
	case makeStr != "" && modelStr != "":
		if strings.HasPrefix(strings.ToLower(modelStr), strings.ToLower(makeStr)) {
			return modelStr
		}
		return makeStr + " " + modelStr
	case modelStr != "":
		return modelStr
	default:
		return makeStr
	}
}
