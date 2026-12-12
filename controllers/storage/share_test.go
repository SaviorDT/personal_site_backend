package storage

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"personal_site/database"
	"personal_site/models"
)

// setupShareTestServer wires up an in-memory DB, a temp storage root, and a
// gin engine carrying exactly the four share_* routes registered in
// routers/storage.go. Registering them here (rather than importing the
// routers package, which would create an import cycle back into this
// package) also doubles as a check that Gin's routing tree accepts these
// patterns without panicking (a `*wildcard` must be the last path segment).
func setupShareTestServer(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	withTempStorageRoot(t)

	t.Setenv("DATABASE_DSN", ":memory:")
	db, err := database.InitDB()
	require.NoError(t, err)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/share_code/*file_or_folder_path", func(c *gin.Context) {
		CreateShareCode(c, db)
	})
	r.GET("/share_file/:share_code", func(c *gin.Context) {
		GetSharedFile(c, db)
	})
	r.GET("/share_folder/:share_code/file/*file_path", func(c *gin.Context) {
		GetSharedFolderFile(c, db)
	})
	r.GET("/share_folder/:share_code/folder/*folder_path", func(c *gin.Context) {
		GetSharedFolderFolder(c, db)
	})

	return r, db
}

func writeStorageFile(t *testing.T, relPath, content string) {
	t.Helper()
	fullPath, err := storageFilePath(0, relPath, NormalFile)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(fullPath), os.ModePerm))
	require.NoError(t, os.WriteFile(fullPath, []byte(content), 0644))
}

func doGet(r *gin.Engine, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

type shareCodeResponse struct {
	Data models.ShareCode `json:"data"`
}

func TestCreateShareCodeAndFetchFile(t *testing.T) {
	r, _ := setupShareTestServer(t)
	writeStorageFile(t, "hello.txt", "hello world")

	w := doGet(r, "/share_code/hello.txt")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	var resp shareCodeResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, models.ShareTypeFile, resp.Data.Type)
	assert.Nil(t, resp.Data.OwnerID)
	assert.NotEmpty(t, resp.Data.Code)
	assert.Len(t, resp.Data.Code, shareCodeLength)
	assert.WithinDuration(t, time.Now().Add(defaultShareExpiresIn), resp.Data.ExpiresAt, 5*time.Second)

	w = doGet(r, "/share_file/"+resp.Data.Code)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "hello world", w.Body.String())
}

func TestCreateShareCodeMissingPath(t *testing.T) {
	r, _ := setupShareTestServer(t)

	w := doGet(r, "/share_code/does-not-exist.txt")
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestCreateShareCodeInvalidExpiresIn(t *testing.T) {
	r, _ := setupShareTestServer(t)
	writeStorageFile(t, "hello.txt", "hi")

	w := doGet(r, "/share_code/hello.txt?expires_in=0")
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = doGet(r, "/share_code/hello.txt?expires_in=not-a-number")
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = doGet(r, "/share_code/hello.txt?expires_in=999999999999")
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateShareCodeCustomExpiresIn(t *testing.T) {
	r, _ := setupShareTestServer(t)
	writeStorageFile(t, "hello.txt", "hi")

	w := doGet(r, "/share_code/hello.txt?expires_in=3600")
	require.Equal(t, http.StatusCreated, w.Code)

	var resp shareCodeResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.WithinDuration(t, time.Now().Add(time.Hour), resp.Data.ExpiresAt, 5*time.Second)
}

func TestShareFileNotFound(t *testing.T) {
	r, _ := setupShareTestServer(t)
	w := doGet(r, "/share_file/does-not-exist")
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestShareFileTypeMismatch(t *testing.T) {
	r, _ := setupShareTestServer(t)
	require.NoError(t, os.MkdirAll(mustFolderPath(t, "documents"), os.ModePerm))

	w := doGet(r, "/share_code/documents")
	require.Equal(t, http.StatusCreated, w.Code)
	var resp shareCodeResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, models.ShareTypeFolder, resp.Data.Type)

	// A folder's share code must be rejected by the single-file endpoint.
	w = doGet(r, "/share_file/"+resp.Data.Code)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestShareFileExpired(t *testing.T) {
	r, db := setupShareTestServer(t)
	writeStorageFile(t, "hello.txt", "hi")

	w := doGet(r, "/share_code/hello.txt?expires_in=1")
	require.Equal(t, http.StatusCreated, w.Code)
	var resp shareCodeResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))

	// Force it into the past instead of sleeping.
	require.NoError(t, db.Model(&models.ShareCode{}).Where("code = ?", resp.Data.Code).
		UpdateColumn("expires_at", time.Now().Add(-time.Second)).Error)

	w = doGet(r, "/share_file/"+resp.Data.Code)
	assert.Equal(t, http.StatusGone, w.Code)
}

func TestShareFileDisabled(t *testing.T) {
	r, db := setupShareTestServer(t)
	writeStorageFile(t, "hello.txt", "hi")

	w := doGet(r, "/share_code/hello.txt")
	require.Equal(t, http.StatusCreated, w.Code)
	var resp shareCodeResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))

	require.NoError(t, db.Model(&models.ShareCode{}).Where("code = ?", resp.Data.Code).
		UpdateColumn("disabled", true).Error)

	w = doGet(r, "/share_file/"+resp.Data.Code)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestShareFileUseCountIncrementsButNeverBlocks(t *testing.T) {
	r, db := setupShareTestServer(t)
	writeStorageFile(t, "hello.txt", "hi")

	w := doGet(r, "/share_code/hello.txt")
	require.Equal(t, http.StatusCreated, w.Code)
	var resp shareCodeResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))

	for i := 0; i < 5; i++ {
		w = doGet(r, "/share_file/"+resp.Data.Code)
		require.Equal(t, http.StatusOK, w.Code)
	}

	var share models.ShareCode
	require.NoError(t, db.Where("code = ?", resp.Data.Code).First(&share).Error)
	assert.Equal(t, uint(5), share.UseCount)
}

func TestSharedFolderFileAndListing(t *testing.T) {
	r, _ := setupShareTestServer(t)
	writeStorageFile(t, "documents/report.txt", "report contents")
	writeStorageFile(t, "documents/sub/note.txt", "note contents")

	w := doGet(r, "/share_code/documents")
	require.Equal(t, http.StatusCreated, w.Code)
	var resp shareCodeResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Equal(t, models.ShareTypeFolder, resp.Data.Type)
	code := resp.Data.Code

	// Nested file, one level deep.
	w = doGet(r, "/share_folder/"+code+"/file/report.txt")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "report contents", w.Body.String())

	// Nested file, two levels deep.
	w = doGet(r, "/share_folder/"+code+"/file/sub/note.txt")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "note contents", w.Body.String())

	// Listing the shared root.
	w = doGet(r, "/share_folder/"+code+"/folder/")
	require.Equal(t, http.StatusOK, w.Code)
	var entries []map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &entries))
	names := []string{}
	for _, e := range entries {
		names = append(names, e["name"].(string))
	}
	assert.ElementsMatch(t, []string{"report.txt", "sub"}, names)

	// Listing a nested subfolder.
	w = doGet(r, "/share_folder/"+code+"/folder/sub")
	require.Equal(t, http.StatusOK, w.Code)
	entries = nil
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &entries))
	require.Len(t, entries, 1)
	assert.Equal(t, "note.txt", entries[0]["name"])
}

func TestSharedFolderPathTraversalBlocked(t *testing.T) {
	r, _ := setupShareTestServer(t)
	writeStorageFile(t, "documents/report.txt", "report contents")
	writeStorageFile(t, "secret.txt", "top secret")

	w := doGet(r, "/share_code/documents")
	require.Equal(t, http.StatusCreated, w.Code)
	var resp shareCodeResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	code := resp.Data.Code

	w = doGet(r, "/share_folder/"+code+"/file/../secret.txt")
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = doGet(r, "/share_folder/"+code+"/folder/..")
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func mustFolderPath(t *testing.T, relPath string) string {
	t.Helper()
	fullPath, err := storageFilePath(0, relPath, NormalFile)
	require.NoError(t, err)
	return fullPath
}
