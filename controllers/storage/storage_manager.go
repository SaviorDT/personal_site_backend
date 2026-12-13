package storage

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
)

var (
	ErrOverlappingWrite = errors.New("write overlaps with already written data")
	ErrSessionNotFound  = errors.New("upload session not found")
	ErrInvalidSession   = errors.New("invalid or expired session id")
	ErrOutOfRange       = errors.New("write exceeds the declared file size")
	ErrInvalidSize      = errors.New("invalid file size")
)

type fileChunk struct {
	leftBound uint64
	rightBound uint64
}

type uploadMeta struct {
	mu sync.Mutex
	sessionID string
	size      uint64
	// Ranges neither written nor reserved; sorted, never adjacent.
	notWrittenRanges []fileChunk
	inFlight         int
	lastUpdateTime time.Time
}

type fileKey struct {
	userID uint
	path   string
}

// StorageManager manages chunked file uploads to the filesystem.
// All public methods are safe for concurrent use by multiple goroutines.
type StorageManager struct {
	mu            sync.RWMutex
	uploadingFiles map[fileKey]*uploadMeta
}

var DefaultStorageManager = newStorageManager()

func newStorageManager() *StorageManager {
	return &StorageManager{
		uploadingFiles: make(map[fileKey]*uploadMeta),
	}
}

// CreateFile starts a new upload session, pre-allocating the file to size
// bytes. Calling it again for the same userID/path mints a new session ID
// and invalidates the old one.
func (m *StorageManager) CreateFile(userID uint, path string, size uint64) (string, error) {
	path, err := normalizeEntryPath(path)
	if err != nil {
		return "", err
	}

	// Reject before any existing file is truncated.
	if size > math.MaxInt64 {
		return "", ErrInvalidSize
	}

	// Create the meta sentinel file first so that incomplete uploads can be
	// detected even if the process restarts before the data file is ready.
	metaFile, err := createInSpace(userID, path, MetadataFile)
	if err != nil {
		return "", fmt.Errorf("failed to create meta file: %w", err)
	}
	metaFile.Close()

	// Pre-allocate the data file.
	dataFile, err := createInSpace(userID, path, NormalFile)
	if err != nil {
		return "", fmt.Errorf("failed to create data file: %w", err)
	}
	if err := dataFile.Truncate(int64(size)); err != nil {
		dataFile.Close()
		return "", fmt.Errorf("failed to pre-allocate file space: %w", err)
	}
	dataFile.Close()

	sessionID := uuid.NewString()
	key := fileKey{userID: userID, path: path}
	m.mu.Lock()
	m.uploadingFiles[key] = &uploadMeta{
		sessionID: sessionID,
		size:             size,
		notWrittenRanges: initialRanges(size),
		lastUpdateTime:   time.Now(),
	}
	m.mu.Unlock()

	return sessionID, nil
}

// WriteFile writes exactly length bytes from r at offset. The range is reserved
// first, so a rejected request never touches the file.
// Returns true if this call completed the upload.
func (m *StorageManager) WriteFile(userID uint, path string, sessionID string, offset, length uint64, r io.Reader) (bool, error) {
	path, err := normalizeEntryPath(path)
	if err != nil {
		return false, err
	}

	meta, ok := m.getUploadMeta(userID, path)
	if !ok {
		return false, fmt.Errorf("%w: userID %d path %s", ErrSessionNotFound, userID, path)
	}
	if !meta.checkSession(sessionID) {
		return false, fmt.Errorf("%w: userID %d path %s", ErrInvalidSession, userID, path)
	}

	if err := meta.reserve(offset, length); err != nil {
		return false, err
	}
	written := false
	defer func() {
		if !written {
			meta.release(offset, length)
		}
	}()

	space, err := openSpace(userID, NormalFile)
	if err != nil {
		return false, fmt.Errorf("failed to open storage space: %w", err)
	}
	defer space.Close()

	f, err := space.OpenFile(path, os.O_WRONLY, 0644)
	if err != nil {
		return false, fmt.Errorf("failed to open file for writing: %w", err)
	}
	defer f.Close()

	if _, err = f.Seek(int64(offset), io.SeekStart); err != nil {
		return false, fmt.Errorf("failed to seek to offset %d: %w", offset, err)
	}

	if _, err := io.CopyN(f, r, int64(length)); err != nil {
		return false, fmt.Errorf("failed to write data at offset %d: %w", offset, err)
	}
	written = true

	if !meta.commit() {
		return false, nil
	}
	// Called without meta.mu: PurgeExpiredUploads locks m.mu before meta.mu.
	if err := m.finishUpload(userID, path); err != nil {
		return false, err
	}
	return true, nil
}

// HasActiveSession reports whether there is an in-progress upload for the
// given userID/path.
func (m *StorageManager) HasActiveSession(userID uint, path string) bool {
	path, err := normalizePath(path)
	if err != nil {
		return false
	}
	_, ok := m.getUploadMeta(userID, path)
	return ok
}

// CancelUpload aborts an in-progress upload started with sessionID.
func (m *StorageManager) CancelUpload(userID uint, path string, sessionID string) error {
	path, err := normalizeEntryPath(path)
	if err != nil {
		return err
	}

	meta, ok := m.getUploadMeta(userID, path)
	if !ok {
		return fmt.Errorf("%w: userID %d path %s", ErrSessionNotFound, userID, path)
	}
	if !meta.checkSession(sessionID) {
		return fmt.Errorf("%w: userID %d path %s", ErrInvalidSession, userID, path)
	}

	return m.purgeSession(userID, path)
}

// PurgeExpiredUploads removes every session with no write in over
// expireThreshold, and returns the keys it purged.
func (m *StorageManager) PurgeExpiredUploads(expireThreshold time.Duration) []fileKey {
	m.mu.RLock()
	var expired []fileKey
	for key, meta := range m.uploadingFiles {
		if meta.isExpired(expireThreshold) {
			expired = append(expired, key)
		}
	}
	m.mu.RUnlock()

	var purged []fileKey
	for _, key := range expired {
		if err := m.purgeSession(key.userID, key.path); err != nil {
			log.Println("[StorageManager] failed to purge expired upload for userID", key.userID, "path", key.path, "error:", err)
			continue
		}
		purged = append(purged, key)
	}
	return purged
}

// finishUpload is called internally when all chunks of a file have been
// received. It removes the upload session from uploadingFiles and deletes
// the meta sentinel file, leaving the finished data file in place.
func (m *StorageManager) finishUpload(userID uint, path string) error {
	key := fileKey{userID: userID, path: path}

	m.mu.Lock()
	delete(m.uploadingFiles, key)
	m.mu.Unlock()

	if err := removeFromSpace(userID, path, MetadataFile); err != nil {
		return fmt.Errorf("failed to remove meta file: %w", err)
	}

	return nil
}

// purgeSession discards an incomplete upload: unlike finishUpload, it also
// removes the (never-finished) data file.
func (m *StorageManager) purgeSession(userID uint, path string) error {
	key := fileKey{userID: userID, path: path}

	m.mu.Lock()
	delete(m.uploadingFiles, key)
	m.mu.Unlock()

	if err := removeFromSpace(userID, path, MetadataFile); err != nil {
		return fmt.Errorf("failed to remove meta file: %w", err)
	}
	if err := removeFromSpace(userID, path, NormalFile); err != nil {
		return fmt.Errorf("failed to remove data file: %w", err)
	}

	return nil
}

func createInSpace(userID uint, filePath string, fileType FileType) (*os.File, error) {
	space, err := openSpace(userID, fileType)
	if err != nil {
		return nil, err
	}
	defer space.Close()

	if err := mkDirIfNotExists(space, path.Dir(filePath)); err != nil {
		return nil, err
	}
	return space.Create(filePath)
}

func removeFromSpace(userID uint, filePath string, fileType FileType) error {
	space, err := openSpace(userID, fileType)
	if err != nil {
		return err
	}
	defer space.Close()

	if err := space.Remove(filePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (m *StorageManager) getUploadMeta(userID uint, path string) (*uploadMeta, bool) {
	key := fileKey{userID: userID, path: path}
	m.mu.RLock()
	defer m.mu.RUnlock()
	meta, ok := m.uploadingFiles[key]
	return meta, ok
}

func (meta *uploadMeta) checkSession(sessionID string) bool {
	meta.mu.Lock()
	defer meta.mu.Unlock()
	return sessionID != "" && meta.sessionID == sessionID
}

func initialRanges(size uint64) []fileChunk {
	if size == 0 {
		return nil
	}
	return []fileChunk{{leftBound: 0, rightBound: size}}
}

// reserve claims [offset, offset+length) for one writer.
func (meta *uploadMeta) reserve(offset, length uint64) error {
	meta.mu.Lock()
	defer meta.mu.Unlock()

	// Written this way so offset+length cannot overflow.
	if offset > meta.size || length > meta.size-offset {
		return ErrOutOfRange
	}
	if length > 0 {
		end := offset + length
		i := slices.IndexFunc(meta.notWrittenRanges, func(c fileChunk) bool {
			return c.leftBound <= offset && end <= c.rightBound
		})
		if i < 0 {
			return ErrOverlappingWrite
		}
		c := meta.notWrittenRanges[i]
		var rest []fileChunk
		if c.leftBound < offset {
			rest = append(rest, fileChunk{leftBound: c.leftBound, rightBound: offset})
		}
		if end < c.rightBound {
			rest = append(rest, fileChunk{leftBound: end, rightBound: c.rightBound})
		}
		meta.notWrittenRanges = slices.Replace(meta.notWrittenRanges, i, i+1, rest...)
	}
	meta.inFlight++
	meta.lastUpdateTime = time.Now()
	return nil
}

// release returns a failed write's range so the client can retry it.
func (meta *uploadMeta) release(offset, length uint64) {
	meta.mu.Lock()
	defer meta.mu.Unlock()

	meta.inFlight--
	if length == 0 {
		return
	}
	ranges := append(meta.notWrittenRanges, fileChunk{leftBound: offset, rightBound: offset + length})
	slices.SortFunc(ranges, func(a, b fileChunk) int { return cmp.Compare(a.leftBound, b.leftBound) })
	// Merge neighbours, or a retry spanning two of them would be rejected.
	merged := ranges[:1]
	for _, c := range ranges[1:] {
		if last := &merged[len(merged)-1]; c.leftBound == last.rightBound {
			last.rightBound = c.rightBound
		} else {
			merged = append(merged, c)
		}
	}
	meta.notWrittenRanges = merged
}

// commit marks a reserved write done and reports whether the upload is complete.
func (meta *uploadMeta) commit() bool {
	meta.mu.Lock()
	defer meta.mu.Unlock()

	meta.inFlight--
	meta.lastUpdateTime = time.Now()
	return meta.inFlight == 0 && len(meta.notWrittenRanges) == 0
}

func (meta *uploadMeta) isExpired(expireThreshold time.Duration) bool {
	meta.mu.Lock()
	defer meta.mu.Unlock()

	return time.Since(meta.lastUpdateTime) > expireThreshold
}

// CleanupOrphanedUploads deletes upload state left over from before this
// process started (crash/restart). Must run once at startup, before the
// server accepts requests — any meta sentinel found at that point can only
// be an orphan, since uploadingFiles always starts empty.
func CleanupOrphanedUploads() error {
	storageRoot, err := GetStorageRoot()
	if err != nil {
		return err
	}
	return cleanupOrphanedUploads(storageRoot)
}

func cleanupOrphanedUploads(storageRoot string) error {
	metaRoot := filepath.Join(storageRoot, "meta")
	dataRoot := filepath.Join(storageRoot, "data")

	err := filepath.WalkDir(metaRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}

		rel, err := filepath.Rel(metaRoot, path)
		if err != nil {
			return err
		}
		dataPath := filepath.Join(dataRoot, rel)

		if err := os.Remove(dataPath); err != nil && !os.IsNotExist(err) {
			log.Println("[CleanupOrphanedUploads] failed to remove orphaned data file:", dataPath, err)
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			log.Println("[CleanupOrphanedUploads] failed to remove orphaned meta file:", path, err)
		}
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
