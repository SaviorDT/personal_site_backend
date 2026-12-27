package middlewares

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"personal_site/logging"
)

func serve(t *testing.T, level, method, target string, setHeaders func(http.Header)) (*httptest.ResponseRecorder, []map[string]any, string) {
	t.Helper()
	var logs bytes.Buffer
	logging.Setup(&logs, &logs, "", level)
	t.Cleanup(func() { logging.Setup(io.Discard, io.Discard, "", "") })

	engine := gin.New()
	engine.Use(RequestLogger(), Recovery())
	engine.GET("/share/:code", func(c *gin.Context) { c.Status(http.StatusOK) })
	engine.PUT("/chunk", func(c *gin.Context) { logging.MarkRoutine(c.Request.Context()) })
	engine.GET("/panic", func(*gin.Context) { panic("boom for alice@example.com") })

	req := httptest.NewRequest(method, target, nil)
	if setHeaders != nil {
		setHeaders(req.Header)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	raw := logs.String()
	var entries []map[string]any
	for line := range strings.Lines(raw) {
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry), line)
		if !strings.HasPrefix(entry["msg"].(string), "gin") {
			entries = append(entries, entry)
		}
	}
	return w, entries, raw
}

func TestRequestLogger(t *testing.T) {
	t.Run("logs the route, not the credentials in the URL", func(t *testing.T) {
		w, entries, raw := serve(t, "", http.MethodGet, "/share/SecretCode?token=SecretToken", func(h http.Header) {
			h.Set(RequestIDHeader, "forged")
		})

		require.Len(t, entries, 1)
		assert.Equal(t, "/share/:code", entries[0]["route"])
		assert.EqualValues(t, http.StatusOK, entries[0]["status"])
		assert.NotContains(t, raw, "Secret")
		assert.NotContains(t, raw, "forged")
		assert.Equal(t, entries[0]["request_id"], w.Header().Get(RequestIDHeader))
	})

	t.Run("unknown paths are not logged", func(t *testing.T) {
		_, entries, _ := serve(t, "", http.MethodGet, "/nowhere", nil)
		require.Len(t, entries, 1)
		assert.Equal(t, "unmatched", entries[0]["route"])
	})

	t.Run("routine requests are debug", func(t *testing.T) {
		_, entries, _ := serve(t, "", http.MethodPut, "/chunk", nil)
		assert.Empty(t, entries)
		_, entries, _ = serve(t, "debug", http.MethodPut, "/chunk", nil)
		assert.Len(t, entries, 1)
	})
}

func TestRecovery(t *testing.T) {
	w, entries, raw := serve(t, "", http.MethodGet, "/panic", func(h http.Header) {
		h.Set("Cookie", "auth_token=SecretCookie")
	})

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	require.Len(t, entries, 2)
	assert.Equal(t, "ERROR", entries[0]["level"])
	assert.Equal(t, "boom for [email]", entries[0]["error"])
	assert.Contains(t, entries[0]["stack"], "request_log_test.go")
	assert.EqualValues(t, http.StatusInternalServerError, entries[1]["status"])
	assert.NotContains(t, raw, "SecretCookie")
}
