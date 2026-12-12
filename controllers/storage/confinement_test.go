package storage

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"personal_site/database"
	"personal_site/models"
	"personal_site/schemas"
)

const testUserID uint = 1

type confinementEnv struct {
	r       *gin.Engine
	db      *gorm.DB
	root    string
	outside string
}

func setupConfinement(t *testing.T) confinementEnv {
	t.Helper()
	outside := t.TempDir()
	root := filepath.Join(outside, "storage")
	old := storageRootOverride
	storageRootOverride = root
	t.Cleanup(func() { storageRootOverride = old })

	t.Setenv("DATABASE_DSN", ":memory:")
	db, err := database.InitDB()
	require.NoError(t, err)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("user", schemas.TokenUser{ID: testUserID}) })
	r.POST("/folder/*folder_path", CreateFolder)
	r.GET("/folder/*folder_path", ListFolder)
	r.PATCH("/folder/*folder_path", UpdateFolder)
	r.DELETE("/folder/*folder_path", DeleteFolder)
	r.GET("/file/*file_path", GetFile)
	r.POST("/file/*file_path", UploadFile)
	r.PUT("/file/*file_path", WriteChunk)
	r.PATCH("/file/*file_path", UpdateFile)
	r.DELETE("/file/*file_path", DeleteFile)
	r.GET("/share_code/*file_or_folder_path", func(c *gin.Context) { CreateShareCode(c, db) })
	r.GET("/share_file/:share_code", func(c *gin.Context) { GetSharedFile(c, db) })
	r.GET("/share_folder/:share_code/file/*file_path", func(c *gin.Context) { GetSharedFolderFile(c, db) })
	r.GET("/share_folder/:share_code/folder/*folder_path", func(c *gin.Context) { GetSharedFolderFolder(c, db) })

	env := confinementEnv{r: r, db: db, root: root, outside: outside}
	env.write(t, "secret.env", "outside secret")
	env.write(t, "storage/data/2/private.txt", "other user's file")
	env.write(t, "storage/data/1/docs/report.txt", "my report")
	return env
}

func (e confinementEnv) write(t *testing.T, rel, content string) {
	t.Helper()
	full := filepath.Join(e.outside, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
}

func (e confinementEnv) do(method, target, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	e.r.ServeHTTP(w, httptest.NewRequest(method, target, strings.NewReader(body)))
	return w
}

func (e confinementEnv) share(t *testing.T, path string, shareType models.ShareType) string {
	t.Helper()
	code := "code-" + string(shareType) + "-" + strings.ReplaceAll(path, "/", "_")
	owner := testUserID
	require.NoError(t, e.db.Create(&models.ShareCode{
		Code: code, OwnerID: &owner, Path: path, Type: shareType, ExpiresAt: time.Now().Add(time.Hour),
	}).Error)
	return code
}

func (e confinementEnv) assertOutsideUntouched(t *testing.T) {
	t.Helper()
	for rel, want := range map[string]string{
		"secret.env":                 "outside secret",
		"storage/data/2/private.txt": "other user's file",
	} {
		got, err := os.ReadFile(filepath.Join(e.outside, rel))
		require.NoError(t, err, rel)
		assert.Equal(t, want, string(got), rel)
	}
}

func TestEscapingPathsAreRejected(t *testing.T) {
	cases := []struct{ name, method, target, body string }{
		{"list outside storage", "GET", "/folder/../../..", ""},
		{"list other space", "GET", "/folder/../2", ""},
		{"create folder", "POST", "/folder/../../../planted", ""},
		{"rename folder source", "PATCH", "/folder/../2", `{"path":"stolen"}`},
		{"rename folder destination", "PATCH", "/folder/docs", `{"path":"../../../moved"}`},
		{"delete folder", "DELETE", "/folder/../2", ""},
		{"get file", "GET", "/file/../2/private.txt", ""},
		{"upload", "POST", "/file/../../../secret.env", `{"size":1}`},
		{"write chunk", "PUT", "/file/../2/private.txt?session_id=x&offset=0", "evil"},
		{"cancel upload", "DELETE", "/file/../2/private.txt?session_id=x", ""},
		{"move file source", "PATCH", "/file/../../../secret.env", `{"path":"stolen"}`},
		{"move file destination", "PATCH", "/file/docs/report.txt", `{"path":"../../../moved"}`},
		{"move via absolute-looking body", "PATCH", "/file/docs/report.txt", `{"path":"/../2/planted"}`},
		{"delete file", "DELETE", "/file/../2/private.txt", ""},
		{"share outside", "GET", "/share_code/../../../secret.env", ""},
		{"share other space", "GET", "/share_code/../2/private.txt", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := setupConfinement(t)
			w := env.do(tc.method, tc.target, tc.body)
			assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			assert.NotContains(t, w.Body.String(), env.outside)
			env.assertOutsideUntouched(t)
			for _, planted := range []string{"planted", "moved", "storage/data/2/planted"} {
				assert.NoFileExists(t, filepath.Join(env.outside, planted))
				assert.NoDirExists(t, filepath.Join(env.outside, planted))
			}
		})
	}
}

func TestStoredMaliciousShareReadsNothing(t *testing.T) {
	env := setupConfinement(t)
	code := env.share(t, "../../../secret.env", models.ShareTypeFile)

	w := env.do("GET", "/share_file/"+code, "")
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.NotContains(t, w.Body.String(), "outside secret")

	folder := env.share(t, "../2", models.ShareTypeFolder)
	w = env.do("GET", "/share_folder/"+folder+"/file/private.txt", "")
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.NotContains(t, w.Body.String(), "other user's file")
}

func TestSymlinkCannotLeaveStorageSpace(t *testing.T) {
	env := setupConfinement(t)
	require.NoError(t, os.Symlink(env.outside, filepath.Join(env.root, "data", "1", "out")))

	for _, target := range []string{"/file/out/secret.env", "/folder/out", "/share_code/out/secret.env"} {
		w := env.do("GET", target, "")
		assert.NotContains(t, w.Body.String(), "secret", target)
		assert.NotEqual(t, http.StatusCreated, w.Code, target)
	}
	env.do("DELETE", "/file/out/secret.env", "")
	env.assertOutsideUntouched(t)
}

func TestFolderShareCannotReachOutsideTheSharedFolder(t *testing.T) {
	env := setupConfinement(t)
	env.write(t, "storage/data/1/unshared.txt", "not shared")
	require.NoError(t, os.Symlink("../unshared.txt", filepath.Join(env.root, "data", "1", "docs", "link")))
	code := env.share(t, "docs", models.ShareTypeFolder)

	for _, sub := range []string{"file/../unshared.txt", "file/link", "folder/.."} {
		w := env.do("GET", "/share_folder/"+code+"/"+sub, "")
		assert.NotContains(t, w.Body.String(), "not shared", sub)
		assert.NotContains(t, w.Body.String(), "unshared.txt", sub)
	}
}

func TestPathsThatStayInsideStillWork(t *testing.T) {
	env := setupConfinement(t)

	for _, target := range []string{"/file/docs/report.txt", "/file/docs/../docs/report.txt", "/file/nope/../docs/report.txt"} {
		w := env.do("GET", target, "")
		assert.Equal(t, http.StatusOK, w.Code, target)
		assert.Equal(t, "my report", w.Body.String(), target)
	}

	assert.Equal(t, http.StatusNotFound, env.do("GET", "/file/docs", "").Code, "a folder is not a file")
	assert.Equal(t, http.StatusNotFound, env.do("GET", "/file/missing", "").Code)
}

func TestAliasedPathsShareTheUploadLock(t *testing.T) {
	env := setupConfinement(t)

	w := env.do("POST", "/file/big.bin", `{"size":10}`)
	require.Equal(t, http.StatusCreated, w.Code)
	var session struct {
		ID string `json:"session_id"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &session))

	for _, alias := range []string{"/file/docs/../big.bin", "/file//big.bin", "/file/./big.bin"} {
		assert.Equal(t, http.StatusLocked, env.do("GET", alias, "").Code, alias)
		assert.Equal(t, http.StatusLocked, env.do("DELETE", alias, "").Code, alias)
	}

	w = env.do("PUT", "/file/docs/../big.bin?offset=0&session_id="+session.ID, "0123456789")
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, http.StatusOK, env.do("GET", "/file/big.bin", "").Code)
}

func TestShareOfAFileBeingUploadedIsLocked(t *testing.T) {
	env := setupConfinement(t)
	require.Equal(t, http.StatusCreated, env.do("POST", "/file/big.bin", `{"size":10}`).Code)
	code := env.share(t, "big.bin", models.ShareTypeFile)

	assert.Equal(t, http.StatusLocked, env.do("GET", "/share_file/"+code, "").Code)
}

func TestStorageSpaceRootCannotBeDeletedOrRenamed(t *testing.T) {
	cases := []struct{ name, method, target, body string }{
		{"delete folder", "DELETE", "/folder/", ""},
		{"delete folder alias", "DELETE", "/folder/docs/..", ""},
		{"delete file", "DELETE", "/file/", ""},
		{"rename folder", "PATCH", "/folder/", `{"path":"renamed"}`},
		{"rename onto root", "PATCH", "/folder/docs", `{"path":"."}`},
		{"move file", "PATCH", "/file/docs/..", `{"path":"renamed"}`},
		{"upload onto root", "POST", "/file/", `{"size":1}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := setupConfinement(t)
			w := env.do(tc.method, tc.target, tc.body)
			assert.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			assert.FileExists(t, filepath.Join(env.root, "data", "1", "docs", "report.txt"))
		})
	}
}
