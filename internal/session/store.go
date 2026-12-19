package session

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// Mark represents the triage status of a photo.
type Mark string

const (
	MarkUnmarked Mark = ""
	MarkPick     Mark = "pick"
	MarkReject   Mark = "reject"
)

const (
	appConfigDirName = "FuckBurstMode"
	sessionsDirName  = "sessions"
	recentFileName   = "recent.json"
	maxRecentFolders = 10
)

// PhotoState holds the user triage mark and star rating for a single LogicalPhoto.
type PhotoState struct {
	Mark   Mark `json:"mark"`
	Rating int  `json:"rating"`
}

// SessionData persists per-folder triage state and view settings.
type SessionData struct {
	FolderPath       string                `json:"folderPath"`
	BurstThresholdMs int64                 `json:"burstThresholdMs"`
	States           map[string]PhotoState `json:"states"`
	LastPhotoID      string                `json:"lastPhotoId"`
	UpdatedAt        int64                 `json:"updatedAt"`
}

// RecentFolder records metadata for a recently opened photo directory.
type RecentFolder struct {
	Path       string `json:"path"`
	Name       string `json:"name"`
	LastOpened int64  `json:"lastOpened"`
	PhotoCount int    `json:"photoCount"`
}

// Store manages atomic persistence of per-folder sessions and recent folders
// inside the user's config directory without touching photo source directories.
type Store struct {
	mu      sync.Mutex
	baseDir string
}

// NewStore creates a Store rooted at os.UserConfigDir()/FuckBurstMode.
func NewStore() (*Store, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return NewStoreWithDir(filepath.Join(cfgDir, appConfigDirName)), nil
}

// NewStoreWithDir creates a Store rooted at dir (useful for tests).
func NewStoreWithDir(dir string) *Store {
	return &Store{
		baseDir: filepath.Clean(dir),
	}
}

// BaseDir returns the configuration root directory used by this Store.
func (s *Store) BaseDir() string {
	return s.baseDir
}

// DeleteSession removes any persisted session file for folder (e.g. resetting tutorial sandbox).
func (s *Store) DeleteSession(folder string) error {
	clean, err := normalizeFolderPath(folder)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err = os.Remove(s.sessionFilePath(clean))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// LoadSession loads the saved session for folder, or returns an initialized empty
// SessionData if no session exists yet.
func (s *Store) LoadSession(folder string) (SessionData, error) {
	clean, err := normalizeFolderPath(folder)
	if err != nil {
		return SessionData{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	path := s.sessionFilePath(clean)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return SessionData{
				FolderPath: clean,
				States:     make(map[string]PhotoState),
			}, nil
		}
		return SessionData{}, err
	}

	var data SessionData
	if err := json.Unmarshal(raw, &data); err != nil {
		return SessionData{}, err
	}
	if data.FolderPath == "" {
		data.FolderPath = clean
	}
	if data.States == nil {
		data.States = make(map[string]PhotoState)
	}
	return data, nil
}

// SaveSession atomically persists data to the session JSON file.
func (s *Store) SaveSession(data SessionData) error {
	clean, err := normalizeFolderPath(data.FolderPath)
	if err != nil {
		return err
	}
	data.FolderPath = clean
	data.UpdatedAt = time.Now().UnixMilli()

	// Clone states so serialization never races with external map mutations.
	statesCopy := make(map[string]PhotoState, len(data.States))
	for id, st := range data.States {
		statesCopy[id] = st
	}
	data.States = statesCopy

	payload, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return atomicWriteFile(s.sessionFilePath(clean), payload)
}

// ListRecent returns up to 10 recently opened folders, sorted most-recent first.
func (s *Store) ListRecent() ([]RecentFolder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.readRecentLocked()
}

// TouchRecent records or updates folder in the recent folders list (max 10 entries).
func (s *Store) TouchRecent(folder string, count int) error {
	clean, err := normalizeFolderPath(folder)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := s.readRecentLocked()
	if err != nil {
		return err
	}

	filtered := make([]RecentFolder, 0, len(entries)+1)
	name := filepath.Base(clean)
	if name == "" || name == string(filepath.Separator) || name == "." {
		name = clean
	}

	filtered = append(filtered, RecentFolder{
		Path:       clean,
		Name:       name,
		LastOpened: time.Now().UnixMilli(),
		PhotoCount: count,
	})

	for _, entry := range entries {
		if sameFolderPath(entry.Path, clean) {
			continue
		}
		filtered = append(filtered, entry)
		if len(filtered) >= maxRecentFolders {
			break
		}
	}

	payload, err := json.MarshalIndent(filtered, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(s.recentFilePath(), payload)
}

func (s *Store) readRecentLocked() ([]RecentFolder, error) {
	raw, err := os.ReadFile(s.recentFilePath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []RecentFolder{}, nil
		}
		return nil, err
	}

	var entries []RecentFolder
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, err
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].LastOpened > entries[j].LastOpened
	})
	if len(entries) > maxRecentFolders {
		entries = entries[:maxRecentFolders]
	}
	return entries, nil
}

func (s *Store) sessionFilePath(cleanAbsPath string) string {
	key := cleanAbsPath
	if runtime.GOOS == "windows" {
		key = strings.ToLower(cleanAbsPath)
	}
	sum := sha256.Sum256([]byte(key))
	name := hex.EncodeToString(sum[:]) + ".json"
	return filepath.Join(s.baseDir, sessionsDirName, name)
}

func (s *Store) recentFilePath() string {
	return filepath.Join(s.baseDir, recentFileName)
}

func normalizeFolderPath(folder string) (string, error) {
	if strings.TrimSpace(folder) == "" {
		return "", errors.New("session: folder path is empty")
	}
	abs, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func sameFolderPath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// atomicWriteFile writes data to a temporary file in target's directory and renames it into place.
func atomicWriteFile(target string, data []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".tmp-*.json")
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
