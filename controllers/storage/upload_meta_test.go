package storage

import (
	"testing"
	"time"
)

func TestSequentialUpload(t *testing.T) {
	meta := &uploadMeta{
		notWrittenRanges: []fileChunk{{leftBound: 0, rightBound: 100}},
		lastUpdateTime: time.Now(),
	}
	
	meta.markBytesWritten(0, 30, func() error { t.Fatal("Should not marked as complete"); return nil })
	meta.markBytesWritten(30, 21, func() error { t.Fatal("Should not marked as complete"); return nil })

	fail := true
	meta.markBytesWritten(51, 49, func() error { fail = false; return nil })
	if fail {
		t.Fatal("Should be marked as complete")
	}
}

func TestRandomOrderUpload(t *testing.T) {
	meta := &uploadMeta{
		notWrittenRanges: []fileChunk{{leftBound: 0, rightBound: 100}},
		lastUpdateTime: time.Now(),
	}

	meta.markBytesWritten(30, 21, func() error { t.Fatal("Should not marked as complete"); return nil })
	meta.markBytesWritten(70, 10, func() error { t.Fatal("Should not marked as complete"); return nil })
	meta.markBytesWritten(80, 20, func() error { t.Fatal("Should not marked as complete"); return nil })
	meta.markBytesWritten(51, 19, func() error { t.Fatal("Should not marked as complete"); return nil })
	
	fail := true
	meta.markBytesWritten(0, 30, func() error { fail = false; return nil })
	if fail {
		t.Fatal("Should be marked as complete")
	}
}

func TestOverlappingUpload(t *testing.T) {
	meta := &uploadMeta{
		notWrittenRanges: []fileChunk{{leftBound: 0, rightBound: 100}},
		lastUpdateTime: time.Now(),
	}

	// init
	_, err := meta.markBytesWritten(30, 20, func() error { t.Fatal("Should not marked as complete"); return nil })
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	_, err = meta.markBytesWritten(70, 20, func() error { t.Fatal("Should not marked as complete"); return nil })
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	// overlapping writes
	_, err = meta.markBytesWritten(50, 30, func() error { t.Fatal("Should not marked as complete"); return nil })
	if err != ErrOverlappingWrite {
		t.Fatalf("Expected ErrOverlappingWrite, but got: %v", err)
	}

	_, err = meta.markBytesWritten(40, 30, func() error { t.Fatal("Should not marked as complete"); return nil })
	if err != ErrOverlappingWrite {
		t.Fatalf("Expected ErrOverlappingWrite, but got: %v", err)
	}

	_, err = meta.markBytesWritten(60, 20, func() error { t.Fatal("Should not marked as complete"); return nil })
	if err != ErrOverlappingWrite {
		t.Fatalf("Expected ErrOverlappingWrite, but got: %v", err)
	}

	_, err = meta.markBytesWritten(40, 40, func() error { t.Fatal("Should not marked as complete"); return nil })
	if err != ErrOverlappingWrite {
		t.Fatalf("Expected ErrOverlappingWrite, but got: %v", err)
	}

	_, err = meta.markBytesWritten(30, 60, func() error { t.Fatal("Should not marked as complete"); return nil })
	if err != ErrOverlappingWrite {
		t.Fatalf("Expected ErrOverlappingWrite, but got: %v", err)
	}

	_, err = meta.markBytesWritten(0, 100, func() error { t.Fatal("Should not marked as complete"); return nil })
	if err != ErrOverlappingWrite {
		t.Fatalf("Expected ErrOverlappingWrite, but got: %v", err)
	}


	// It should still allow valid writes
	_, err = meta.markBytesWritten(0, 30, func() error { t.Fatal("Should not marked as complete"); return nil })
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	_, err = meta.markBytesWritten(50, 20, func() error { t.Fatal("Should not marked as complete"); return nil })
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	finished := false
	_, err = meta.markBytesWritten(90, 10, func() error { finished = true; return nil })
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if !finished {
		t.Fatal("Expected upload to be finished")
	}
}

func TestLastUpdateTime(t *testing.T) {
	meta := &uploadMeta{
		notWrittenRanges: []fileChunk{{leftBound: 0, rightBound: 100}},
		lastUpdateTime: time.Now().Add(-time.Hour).Add(-time.Minute),
	}

	if !meta.isExpired(time.Hour) {
		t.Fatal("Expected meta to be expired")
	}
	if meta.isExpired(time.Hour + 2 * time.Minute) {
		t.Fatal("Expected meta to not be expired")
	}

	meta.markBytesWritten(0, 10, func() error { return nil })

	if !meta.isExpired(0) {
		t.Fatal("Expected meta to be expired after write")
	}
	if meta.isExpired(time.Minute) {
		t.Fatal("Expected meta to not be expired immediately after write")
	}
}