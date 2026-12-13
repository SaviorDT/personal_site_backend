package storage

import (
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func newUpload(t *testing.T, size uint64) (*StorageManager, string) {
	t.Helper()
	withTempStorageRoot(t)
	m := newStorageManager()
	id, err := m.CreateFile(1, "a", size)
	if err != nil {
		t.Fatalf("CreateFile: %v", err)
	}
	return m, id
}

func write(m *StorageManager, id string, offset uint64, body string) (bool, error) {
	return m.WriteFile(1, "a", id, offset, uint64(len(body)), strings.NewReader(body))
}

func assertContent(t *testing.T, want string) {
	t.Helper()
	p, err := storageFilePath(1, "a", NormalFile)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("content = %q, want %q", got, want)
	}
}

func TestRejectedWriteLeavesFileUntouched(t *testing.T) {
	m, id := newUpload(t, 10)
	if _, err := write(m, id, 0, "AAAAA"); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		offset uint64
		body   string
		want   error
	}{
		{0, "BBBBB", ErrOverlappingWrite},
		{4, "BB", ErrOverlappingWrite},
		{5, "CCCCCC", ErrOutOfRange},
		{1 << 20, "D", ErrOutOfRange},
		{math.MaxUint64, "D", ErrOutOfRange},
	}
	for _, c := range cases {
		if _, err := write(m, id, c.offset, c.body); !errors.Is(err, c.want) {
			t.Errorf("offset %d: err = %v, want %v", c.offset, err, c.want)
		}
	}
	assertContent(t, "AAAAA\x00\x00\x00\x00\x00")
}

func TestOversizedDeclarationKeepsExistingFile(t *testing.T) {
	m, id := newUpload(t, 2)
	if _, err := write(m, id, 0, "hi"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateFile(1, "a", math.MaxInt64+1); !errors.Is(err, ErrInvalidSize) {
		t.Fatalf("err = %v, want ErrInvalidSize", err)
	}
	assertContent(t, "hi")
}

func TestInFlightRangeCannotBeWrittenTwice(t *testing.T) {
	m, id := newUpload(t, 4)
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		_, err := m.WriteFile(1, "a", id, 0, 4, pr)
		done <- err
	}()
	// A pipe write returns once read, so the first writer holds its reservation.
	pw.Write([]byte("AA"))

	if _, err := write(m, id, 1, "BB"); !errors.Is(err, ErrOverlappingWrite) {
		t.Errorf("err = %v, want ErrOverlappingWrite", err)
	}
	pw.Write([]byte("AA"))
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	assertContent(t, "AAAA")
}

func TestCompletionWaitsForInFlightWrites(t *testing.T) {
	m, id := newUpload(t, 4)
	pr, pw := io.Pipe()
	done := make(chan bool, 1)
	go func() {
		completed, _ := m.WriteFile(1, "a", id, 0, 2, pr)
		done <- completed
	}()
	pw.Write([]byte("A"))

	if completed, err := write(m, id, 2, "BB"); err != nil || completed {
		t.Errorf("completed = %v, err = %v; want false, nil", completed, err)
	}
	pw.Write([]byte("A"))
	if !<-done {
		t.Fatal("last writer should complete the upload")
	}
}

func TestInterruptedWriteCanBeRetried(t *testing.T) {
	m, id := newUpload(t, 6)
	for _, off := range []uint64{0, 4} {
		if _, err := write(m, id, off, "AA"); err != nil {
			t.Fatal(err)
		}
	}
	// Body ends before the declared length.
	if _, err := m.WriteFile(1, "a", id, 2, 2, strings.NewReader("B")); err == nil {
		t.Fatal("expected a short body to fail")
	}
	completed, err := write(m, id, 2, "CC")
	if err != nil || !completed {
		t.Fatalf("retry: completed = %v, err = %v", completed, err)
	}
	assertContent(t, "AACCAA")
}

func TestReleaseMergesAdjacentRanges(t *testing.T) {
	m, id := newUpload(t, 6)
	// Fails in the middle, splitting then restoring the range.
	if _, err := m.WriteFile(1, "a", id, 2, 2, strings.NewReader("")); err == nil {
		t.Fatal("expected a short body to fail")
	}
	if completed, err := write(m, id, 0, "abcdef"); err != nil || !completed {
		t.Fatalf("completed = %v, err = %v", completed, err)
	}
}

func TestEmptyFileUploadCompletes(t *testing.T) {
	m, id := newUpload(t, 0)
	if completed, err := write(m, id, 0, ""); err != nil || !completed {
		t.Fatalf("completed = %v, err = %v", completed, err)
	}
}

func TestWriteChunkRequiresContentLength(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPut, "/file/a?session_id=x&offset=0", strings.NewReader("x"))
	c.Request.ContentLength = -1

	WriteChunk(c)

	if w.Code != http.StatusLengthRequired {
		t.Fatalf("status = %d, want 411", w.Code)
	}
}
