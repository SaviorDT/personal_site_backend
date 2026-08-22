package storage

import (
	"fmt"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

var ErrOverlappingWrite = errors.New("write overlaps with already written data")

type fileChunk struct {
	leftBound uint64
	rightBound uint64
}

type uploadMeta struct {
	mu sync.Mutex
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

// CreateFile initialises a new upload session for the given userID and path.
// It creates an empty sentinel file under storage/meta/{userID}/{path},
// pre-allocates a file of the requested size under storage/data/{userID}/{path},
// and registers the upload in the internal uploadingFiles map.
func (m *StorageManager) CreateFile(userID uint, path string, size uint64) error {
	// Create the meta sentinel file first so that incomplete uploads can be
	// detected even if the process restarts before the data file is ready.
	metaPath, err := getFilePath(userID, path, MetadataFile)
	if err != nil {
		return fmt.Errorf("failed to get meta file path: %w", err)
	}
	if err := mkDirIfNotExists(filepath.Dir(metaPath)); err != nil {
		return fmt.Errorf("failed to create meta directory: %w", err)
	}
	metaFile, err := m.fs.Create(metaPath)
	if err != nil {
		return fmt.Errorf("failed to create meta file: %w", err)
	}
	metaFile.Close()

	// Pre-allocate the data file.
	dataPath, err := getFilePath(userID, path, NormalFile)
	if err != nil {
		return fmt.Errorf("failed to get data file path: %w", err)
	}
	if err := mkDirIfNotExists(filepath.Dir(dataPath)); err != nil {
		return fmt.Errorf("failed to create data directory: %w", err)
	}
	dataFile, err := m.fs.Create(dataPath)
	if err != nil {
		return fmt.Errorf("failed to create data file: %w", err)
	}
	if err := dataFile.Truncate(int64(size)); err != nil {
		dataFile.Close()
		return fmt.Errorf("failed to pre-allocate file space: %w", err)
	}
	dataFile.Close()

	// Register the upload session.
	key := fileKey{userID: userID, path: path}
	m.mu.Lock()
	m.uploadingFiles[key] = &uploadMeta{
		notWrittenRanges: []fileChunk{{leftBound: 0, rightBound: size}},
		lastUpdateTime: time.Now(),
	}
	m.mu.Unlock()

	return nil
}

// WriteFile writes data from r into the file identified by userID and path at
// the given byte offset. Multiple goroutines may call WriteFile concurrently
// for the same file as long as their offset ranges do not overlap,
// because the underlying write uses pwrite(2) semantics (WriteAt).
func (m *StorageManager) WriteFile(userID uint, path string, offset uint64, r io.Reader) error {
	meta, ok := m.getUploadMeta(userID, path)
	if !ok {
		return fmt.Errorf("upload session not found for userID %d and path %s", userID, path)
	}

	dataPath, err := getFilePath(userID, path, NormalFile)
	if err != nil {
		return fmt.Errorf("failed to get data file path: %w", err)
	}

	f, err := m.fs.OpenFile(dataPath, os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("failed to open file for writing: %w", err)
	}
	defer f.Close()

	if _, err = f.Seek(int64(offset), io.SeekStart); err != nil {
		return fmt.Errorf("failed to seek to offset %d: %w", offset, err)
	}

	bytesWritten, err := io.Copy(f, r)
	if err != nil {
		return fmt.Errorf("failed to write data at offset %d: %w", offset, err)
	}

	err = meta.markBytesWritten(offset, uint64(bytesWritten), func() error {return m.finishUpload(userID, path)})
	if err != nil {
		return fmt.Errorf("failed to update upload meta: %w", err)
	}

	return nil
}

// finishUpload is called internally when all chunks of a file have been
// received. It removes the upload session from uploadingFiles and deletes
// the meta sentinel file.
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

func (m *StorageManager) getUploadMeta(userID uint, path string) (*uploadMeta, bool) {
	key := fileKey{userID: userID, path: path}
	m.mu.RLock()
	defer m.mu.RUnlock()
	meta, ok := m.uploadingFiles[key]
	return meta, ok
}

func (m *StorageManager) GetExpiredUploads(expireThreshold time.Duration) []fileKey {

	m.mu.RLock()
	defer m.mu.RUnlock()

	var expired []fileKey
	for key, meta := range m.uploadingFiles {
		if meta.isExpired(expireThreshold) {
			expired = append(expired, key)
		}
	}
	return expired
}

func (meta *uploadMeta) markBytesWritten(offset uint64, bytesWritten uint64, finishCallback func() error) error {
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
				return ErrOverlappingWrite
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
				return ErrOverlappingWrite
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
		return ErrOverlappingWrite
	}

	if len(meta.notWrittenRanges) == 0 {
		return finishCallback()
	}

	return nil
}

func (meta *uploadMeta) isExpired(expireThreshold time.Duration) bool {
	meta.mu.Lock()
	defer meta.mu.Unlock()

	return time.Since(meta.lastUpdateTime) > expireThreshold
}