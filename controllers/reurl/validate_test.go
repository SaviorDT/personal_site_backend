package reurl

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"personal_site/models"
	"personal_site/schemas"
)

func TestValidKey(t *testing.T) {
	for _, key := range []string{"a", "A-1_b", "é", "短網址", "ไม้", strings.Repeat("中", maxKeyRunes)} {
		assert.True(t, validKey(key), key)
	}
	for _, key := range []string{"", "a/b", "..", "a b", "a\n", "a?b", "a#b", "😀", "́", strings.Repeat("a", maxKeyRunes+1)} {
		assert.False(t, validKey(key), "%q", key)
	}
}

func TestValidTargetURL(t *testing.T) {
	for _, u := range []string{"http://example.com", "HTTPS://example.com/a?b=c#d", "https://例子.台灣/路徑"} {
		assert.True(t, validTargetURL(u), u)
	}
	for _, u := range []string{
		"", "example.com", "/path", "../x", "//example.com", "https:example.com", "https://:80",
		"javascript:alert(1)", "data:text/html,x", "mailto:a@example.com", "https://a.com/\r\nX: y",
		"https://example.com/" + strings.Repeat("a", maxTargetURLBytes),
	} {
		assert.False(t, validTargetURL(u), "%q", u)
	}
}

func TestGenerateKeySkipsNonBase62Keys(t *testing.T) {
	setupTestDB(t)
	require.NoError(t, testDB.Create(&models.Reurl{Key: "é", TargetURL: "http://example.com", OwnerID: 1}).Error)

	key, err := generateKey(testDB)
	assert.NoError(t, err)
	assert.Equal(t, "0", key)
}

func TestHandlersRejectInvalidInput(t *testing.T) {
	setupTestDB(t)
	link := models.Reurl{Key: "old.key", TargetURL: "https://example.com", OwnerID: 1}
	require.NoError(t, testDB.Create(&link).Error)
	require.NoError(t, testDB.Create(&models.Reurl{Key: "bad", TargetURL: "javascript:alert(1)", OwnerID: 1}).Error)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("user", schemas.TokenUser{ID: 1}) })
	r.POST("/reurl", func(c *gin.Context) { CreateReurl(c, testDB) })
	r.PATCH("/reurl/:id", func(c *gin.Context) { PatchReurl(c, testDB) })
	r.GET("/redirect/:key", func(c *gin.Context) { Redirect(c, testDB) })
	do := func(method, path, body string) int {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Code
	}

	assert.Equal(t, http.StatusBadRequest, do("POST", "/reurl", `{"target_url":"javascript:alert(1)"}`))
	assert.Equal(t, http.StatusBadRequest, do("POST", "/reurl", `{"target_url":"https://example.com","key":"a/b"}`))
	assert.Equal(t, http.StatusBadRequest, do("PATCH", "/reurl/1", `{"target_url":""}`))
	assert.Equal(t, http.StatusBadRequest, do("PATCH", "/reurl/1", `{"key":""}`))
	// A legacy key stays usable when resent unchanged.
	assert.Equal(t, http.StatusOK, do("PATCH", "/reurl/1", `{"key":"old.key"}`))
	assert.Equal(t, http.StatusFound, do("GET", "/redirect/old.key", ""))
	assert.Equal(t, http.StatusNotFound, do("GET", "/redirect/bad", ""))
}
