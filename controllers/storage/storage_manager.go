package storage

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
)

var (
	ErrOverlappingWrite = errors.New("write overlaps with already written data")
	ErrSessionNotFound  = errors.New("upload session not found")
	ErrInvalidSession   = errors.New("invalid or expired session id")
)

type fileChunk struct {
	leftBound uint64
	rightBound uint64
}

type uploadMeta struct {
	mu sync.Mutex
	sessionID string
	notWrittenRanges []fileChunk
	lastUpdateTime time.Time
}

type fileKey struct {
	userID uint
	path   string
}

// StorageManager manages chunked file uploads to the filesystem.
// All public methods are safe for concurrent use by multiple goroutines.
type StorageManager struct {
	fs fileSystem
	mu            sync.RWMutex
	uploadingFiles map[fileKey]*uploadMeta
}

var DefaultStorageManager = newStorageManager()

func newStorageManager() *StorageManager {
	return &StorageManager{
		fs: defaultFS{},
		uploadingFiles: make(map[fileKey]*uploadMeta),
	}
}

// CreateFile starts a new upload session, pre-allocating the file to size
// bytes. Calling it again for the same userID/path mints a new session ID
// and invalidates the old one.
func (m *StorageManager) CreateFile(userID uint, path string, size uint64) (string, error) {
	// Create the meta sentinel file first so that incomplete uploads can be
	// detected even if the process restarts before the data file is ready.
	metaPath, err := getFilePath(userID, path, MetadataFile)
	if err != nil {
		return "", fmt.Errorf("failed to get meta file path: %w", err)
	}
	if err := mkDirIfNotExists(filepath.Dir(metaPath)); err != nil {
		return "", fmt.Errorf("failed to create meta directory: %w", err)
	}
	metaFile, err := m.fs.Create(metaPath)
	if err != nil {
		return "", fmt.Errorf("failed to create meta file: %w", err)
	}
	metaFile.Close()

	// Pre-allocate the data file.
	dataPath, err := getFilePath(userID, path, NormalFile)
	if err != nil {
		return "", fmt.Errorf("failed to get data file path: %w", err)
	}
	if err := mkDirIfNotExists(filepath.Dir(dataPath)); err != nil {
		return "", fmt.Errorf("failed to create data directory: %w", err)
	}
	dataFile, err := m.fs.Create(dataPath)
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
		notWrittenRanges: []fileChunk{{leftBound: 0, rightBound: size}},
		lastUpdateTime: time.Now(),
	}
	m.mu.Unlock()

	return sessionID, nil
}

// WriteFile writes data from r into the file identified by userID and path at
// the given byte offset. sessionID must match the session's CreateFile call.
// Concurrent, non-overlapping writes are safe (pwrite semantics via WriteAt).
// Returns true if this call completed the upload.
func (m *StorageManager) WriteFile(userID uint, path string, sessionID string, offset uint64, r io.Reader) (bool, error) {
	meta, ok := m.getUploadMeta(userID, path)
	if !ok {
		return false, fmt.Errorf("%w: userID %d path %s", ErrSessionNotFound, userID, path)
	}
	if !meta.checkSession(sessionID) {
		return false, fmt.Errorf("%w: userID %d path %s", ErrInvalidSession, userID, path)
	}

	dataPath, err := getFilePath(userID, path, NormalFile)
	if err != nil {
		return false, fmt.Errorf("failed to get data file path: %w", err)
	}

	f, err := m.fs.OpenFile(dataPath, os.O_WRONLY, 0644)
	if err != nil {
		return false, fmt.Errorf("failed to open file for writing: %w", err)
	}
	defer f.Close()

	if _, err = f.Seek(int64(offset), io.SeekStart); err != nil {
		return false, fmt.Errorf("failed to seek to offset %d: %w", offset, err)
	}

	bytesWritten, err := io.Copy(f, r)
	if err != nil {
		return false, fmt.Errorf("failed to write data at offset %d: %w", offset, err)
	}

	completed, err := meta.markBytesWritten(offset, uint64(bytesWritten), func() error { return m.finishUpload(userID, path) })
	if err != nil {
		return false, fmt.Errorf("failed to update upload meta: %w", err)
	}

	return completed, nil
}

// HasActiveSession reports whether there is an in-progress upload for the
// given userID/path.
func (m *StorageManager) HasActiveSession(userID uint, path string) bool {
	_, ok := m.getUploadMeta(userID, path)
	return ok
}

// CancelUpload aborts an in-progress upload started with sessionID.
func (m *StorageManager) CancelUpload(userID uint, path string, sessionID string) error {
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

	metaPath, err := getFilePath(userID, path, MetadataFile)
	if err != nil {
		return fmt.Errorf("failed to get meta file path: %w", err)
	}
	if err := m.fs.Remove(metaPath); err != nil && !os.IsNotExist(err) {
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

	metaPath, err := getFilePath(userID, path, MetadataFile)
	if err != nil {
		return fmt.Errorf("failed to get meta file path: %w", err)
	}
	if err := m.fs.Remove(metaPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove meta file: %w", err)
	}

	dataPath, err := getFilePath(userID, path, NormalFile)
	if err != nil {
		return fmt.Errorf("failed to get data file path: %w", err)
	}
	if err := m.fs.Remove(dataPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove data file: %w", err)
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

func (meta *uploadMeta) markBytesWritten(offset uint64, bytesWritten uint64, finishCallback func() error) (bool, error) {
	meta.mu.Lock()
	meta.lastUpdateTime = time.Now()
	defer meta.mu.Unlock()

	isValid := false

	leftBound := offset
	rightBound := offset + bytesWritten

	for i := range meta.notWrittenRanges {
		chunk := &meta.notWrittenRanges[i]

		if leftBound == chunk.leftBound {
			if rightBound > chunk.rightBound {
				return false, ErrOverlappingWrite
			}
			chunk.leftBound = rightBound
			if chunk.leftBound == chunk.rightBound {
				// Unordered delete at index i.
				meta.notWrittenRanges[i] = meta.notWrittenRanges[len(meta.notWrittenRanges)-1]
				meta.notWrittenRanges = meta.notWrittenRanges[:len(meta.notWrittenRanges)-1]
			}
			isValid = true
			break
		}
		if rightBound == chunk.rightBound {
			if leftBound < chunk.leftBound {
				return false, ErrOverlappingWrite
			}
			chunk.rightBound = leftBound
			isValid = true
			break
		}
		if leftBound > chunk.leftBound && rightBound < chunk.rightBound {
			// This write fills a gap in the middle of an existing notWrittenRange, so we need to split it into two.
			newChunk := fileChunk{
				leftBound: rightBound,
				rightBound: chunk.rightBound,
			}
			chunk.rightBound = leftBound
			meta.notWrittenRanges = append(meta.notWrittenRanges, newChunk)
			isValid = true
			break
		}
	}

	if !isValid {
		return false, ErrOverlappingWrite
	}

	if len(meta.notWrittenRanges) == 0 {
		if err := finishCallback(); err != nil {
			return false, err
		}
		return true, nil
	}

	return false, nil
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
