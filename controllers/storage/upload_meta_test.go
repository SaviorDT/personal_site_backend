package storage

import (
	"testing"
	"time"
)

// mark is one successful write.
func mark(meta *uploadMeta, offset, length uint64) (bool, error) {
	if err := meta.reserve(offset, length); err != nil {
		return false, err
	}
	return meta.commit(), nil
}

func mustNotComplete(t *testing.T, meta *uploadMeta, offset, length uint64) (bool, error) {
	t.Helper()
	done, err := mark(meta, offset, length)
	if done {
		t.Fatal("upload should not be complete")
	}
	return done, err
}

func TestSequentialUpload(t *testing.T) {
	meta := &uploadMeta{
		size:             100,
		notWrittenRanges: initialRanges(100),
		lastUpdateTime: time.Now(),
	}
	
	mustNotComplete(t, meta, 0, 30)
	mustNotComplete(t, meta, 30, 21)

	if done, _ := mark(meta, 51, 49); !done {
		t.Fatal("Should be marked as complete")
	}
}

func TestRandomOrderUpload(t *testing.T) {
	meta := &uploadMeta{
		size:             100,
		notWrittenRanges: initialRanges(100),
		lastUpdateTime: time.Now(),
	}

	mustNotComplete(t, meta, 30, 21)
	mustNotComplete(t, meta, 70, 10)
	mustNotComplete(t, meta, 80, 20)
	mustNotComplete(t, meta, 51, 19)
	
	if done, _ := mark(meta, 0, 30); !done {
		t.Fatal("Should be marked as complete")
	}
}

func TestOverlappingUpload(t *testing.T) {
	meta := &uploadMeta{
		size:             100,
		notWrittenRanges: initialRanges(100),
		lastUpdateTime: time.Now(),
	}

	// init
	_, err := mustNotComplete(t, meta, 30, 20)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	_, err = mustNotComplete(t, meta, 70, 20)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	// overlapping writes
	_, err = mustNotComplete(t, meta, 50, 30)
	if err != ErrOverlappingWrite {
		t.Fatalf("Expected ErrOverlappingWrite, but got: %v", err)
	}

	_, err = mustNotComplete(t, meta, 40, 30)
	if err != ErrOverlappingWrite {
		t.Fatalf("Expected ErrOverlappingWrite, but got: %v", err)
	}

	_, err = mustNotComplete(t, meta, 60, 20)
	if err != ErrOverlappingWrite {
		t.Fatalf("Expected ErrOverlappingWrite, but got: %v", err)
	}

	_, err = mustNotComplete(t, meta, 40, 40)
	if err != ErrOverlappingWrite {
		t.Fatalf("Expected ErrOverlappingWrite, but got: %v", err)
	}

	_, err = mustNotComplete(t, meta, 30, 60)
	if err != ErrOverlappingWrite {
		t.Fatalf("Expected ErrOverlappingWrite, but got: %v", err)
	}

	_, err = mustNotComplete(t, meta, 0, 100)
	if err != ErrOverlappingWrite {
		t.Fatalf("Expected ErrOverlappingWrite, but got: %v", err)
	}


	// It should still allow valid writes
	_, err = mustNotComplete(t, meta, 0, 30)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	_, err = mustNotComplete(t, meta, 50, 20)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	finished, err := mark(meta, 90, 10)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if !finished {
		t.Fatal("Expected upload to be finished")
	}
}

func TestLastUpdateTime(t *testing.T) {
	meta := &uploadMeta{
		size:             100,
		notWrittenRanges: initialRanges(100),
		lastUpdateTime: time.Now().Add(-time.Hour).Add(-time.Minute),
	}

	if !meta.isExpired(time.Hour) {
		t.Fatal("Expected meta to be expired")
	}
	if meta.isExpired(time.Hour + 2 * time.Minute) {
		t.Fatal("Expected meta to not be expired")
	}

	mark(meta, 0, 10)

	if !meta.isExpired(0) {
		t.Fatal("Expected meta to be expired after write")
	}
	if meta.isExpired(time.Minute) {
		t.Fatal("Expected meta to not be expired immediately after write")
	}
}