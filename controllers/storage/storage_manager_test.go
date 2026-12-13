package storage

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// withTempStorageRoot points GetStorageRoot() at a temp directory for the test.
func withTempStorageRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	old := storageRootOverride
	storageRootOverride = root
	t.Cleanup(func() { storageRootOverride = old })
	return root
}

func TestCreateFileThenWriteFileCompletesUpload(t *testing.T) {
	withTempStorageRoot(t)
	m := newStorageManager()

	sessionID, err := m.CreateFile(1, "video.mp4", 10)
	if err != nil {
		t.Fatalf("CreateFile failed: %v", err)
	}
	if sessionID == "" {
		t.Fatal("expected a non-empty session id")
	}

	completed, err := m.WriteFile(1, "video.mp4", sessionID, 0, 5, bytes.NewReader([]byte("hello")))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if completed {
		t.Fatal("upload should not be complete yet")
	}

	completed, err = m.WriteFile(1, "video.mp4", sessionID, 5, 5, bytes.NewReader([]byte("world")))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !completed {
		t.Fatal("upload should be complete after all bytes are written")
	}

	dataPath, err := storageFilePath(1, "video.mp4", NormalFile)
	if err != nil {
		t.Fatalf("getFilePath failed: %v", err)
	}
	content, err := os.ReadFile(dataPath)
	if err != nil {
		t.Fatalf("failed to read written file: %v", err)
	}
	if string(content) != "helloworld" {
		t.Fatalf("expected %q, got %q", "helloworld", string(content))
	}

	metaPath, err := storageFilePath(1, "video.mp4", MetadataFile)
	if err != nil {
		t.Fatalf("getFilePath failed: %v", err)
	}
	if _, err := os.Stat(metaPath); !os.IsNotExist(err) {
		t.Fatalf("expected meta sentinel to be removed, stat err: %v", err)
	}
	if m.HasActiveSession(1, "video.mp4") {
		t.Fatal("expected no active session after upload completes")
	}
}

func TestWriteFileRejectsWrongOrMissingSession(t *testing.T) {
	withTempStorageRoot(t)
	m := newStorageManager()

	if _, err := m.WriteFile(1, "no-such-upload.txt", "whatever", 0, 1, bytes.NewReader([]byte("x"))); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound, got %v", err)
	}

	sessionID, err := m.CreateFile(1, "file.txt", 5)
	if err != nil {
		t.Fatalf("CreateFile failed: %v", err)
	}

	if _, err := m.WriteFile(1, "file.txt", "wrong-session-id", 0, 1, bytes.NewReader([]byte("x"))); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("expected ErrInvalidSession, got %v", err)
	}

	if _, err := m.WriteFile(1, "file.txt", sessionID, 0, 5, bytes.NewReader([]byte("hello"))); err != nil {
		t.Fatalf("expected the real session id to succeed, got %v", err)
	}
}

func TestCreateFileAgainInvalidatesOldSession(t *testing.T) {
	withTempStorageRoot(t)
	m := newStorageManager()

	oldSessionID, err := m.CreateFile(1, "file.txt", 5)
	if err != nil {
		t.Fatalf("CreateFile failed: %v", err)
	}

	newSessionID, err := m.CreateFile(1, "file.txt", 5)
	if err != nil {
		t.Fatalf("second CreateFile failed: %v", err)
	}
	if newSessionID == oldSessionID {
		t.Fatal("expected a fresh session id on the second CreateFile call")
	}

	if _, err := m.WriteFile(1, "file.txt", oldSessionID, 0, 5, bytes.NewReader([]byte("hello"))); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("expected the old session id to be rejected, got %v", err)
	}
	if _, err := m.WriteFile(1, "file.txt", newSessionID, 0, 5, bytes.NewReader([]byte("hello"))); err != nil {
		t.Fatalf("expected the new session id to work, got %v", err)
	}
}

func TestCancelUpload(t *testing.T) {
	withTempStorageRoot(t)
	m := newStorageManager()

	sessionID, err := m.CreateFile(1, "file.txt", 5)
	if err != nil {
		t.Fatalf("CreateFile failed: %v", err)
	}

	if err := m.CancelUpload(1, "file.txt", "wrong-id"); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("expected ErrInvalidSession, got %v", err)
	}

	if err := m.CancelUpload(1, "file.txt", sessionID); err != nil {
		t.Fatalf("CancelUpload failed: %v", err)
	}

	if m.HasActiveSession(1, "file.txt") {
		t.Fatal("expected session to be gone after cancel")
	}

	dataPath, err := storageFilePath(1, "file.txt", NormalFile)
	if err != nil {
		t.Fatalf("getFilePath failed: %v", err)
	}
	if _, err := os.Stat(dataPath); !os.IsNotExist(err) {
		t.Fatalf("expected pre-allocated data file to be removed, stat err: %v", err)
	}

	if err := m.CancelUpload(1, "file.txt", sessionID); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("expected ErrSessionNotFound for an already-cancelled session, got %v", err)
	}
}

func TestPurgeExpiredUploads(t *testing.T) {
	withTempStorageRoot(t)
	m := newStorageManager()

	freshID, err := m.CreateFile(1, "fresh.txt", 5)
	if err != nil {
		t.Fatalf("CreateFile failed: %v", err)
	}
	staleID, err := m.CreateFile(1, "stale.txt", 5)
	if err != nil {
		t.Fatalf("CreateFile failed: %v", err)
	}
	m.getMustExist(t, 1, "stale.txt").lastUpdateTime = time.Now().Add(-2 * time.Hour)

	purged := m.PurgeExpiredUploads(time.Hour)
	if len(purged) != 1 || purged[0].path != "stale.txt" {
		t.Fatalf("expected only stale.txt to be purged, got %v", purged)
	}

	if m.HasActiveSession(1, "stale.txt") {
		t.Fatal("expected stale session to be purged")
	}
	if !m.HasActiveSession(1, "fresh.txt") {
		t.Fatal("expected fresh session to survive")
	}
	if _, err := m.WriteFile(1, "fresh.txt", freshID, 0, 5, bytes.NewReader([]byte("hello"))); err != nil {
		t.Fatalf("expected fresh session to still accept writes, got %v", err)
	}
	_ = staleID
}

func (m *StorageManager) getMustExist(t *testing.T, userID uint, path string) *uploadMeta {
	t.Helper()
	meta, ok := m.getUploadMeta(userID, path)
	if !ok {
		t.Fatalf("expected an active session for userID %d path %s", userID, path)
	}
	return meta
}

func TestCleanupOrphanedUploads(t *testing.T) {
	root := t.TempDir()

	metaPath := filepath.Join(root, "meta", "1", "orphan.mp4")
	dataPath := filepath.Join(root, "data", "1", "orphan.mp4")
	if err := os.MkdirAll(filepath.Dir(metaPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dataPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(metaPath, nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataPath, make([]byte, 1024), 0644); err != nil {
		t.Fatal(err)
	}

	completedPath := filepath.Join(root, "data", "1", "done.txt")
	if err := os.WriteFile(completedPath, []byte("done"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := cleanupOrphanedUploads(root); err != nil {
		t.Fatalf("cleanupOrphanedUploads failed: %v", err)
	}

	if _, err := os.Stat(metaPath); !os.IsNotExist(err) {
		t.Fatalf("expected orphaned meta file to be removed, stat err: %v", err)
	}
	if _, err := os.Stat(dataPath); !os.IsNotExist(err) {
		t.Fatalf("expected orphaned data file to be removed, stat err: %v", err)
	}
	if _, err := os.Stat(completedPath); err != nil {
		t.Fatalf("expected unrelated completed file to survive, got err: %v", err)
	}
}

func TestCleanupOrphanedUploadsNoMetaDir(t *testing.T) {
	root := t.TempDir()
	if err := cleanupOrphanedUploads(root); err != nil {
		t.Fatalf("expected no error when meta/ doesn't exist yet, got: %v", err)
	}
}

func storageFilePath(userID uint, relPath string, fileType FileType) (string, error) {
	dir, err := spaceDir(userID, fileType)
	return filepath.Join(dir, relPath), err
}
