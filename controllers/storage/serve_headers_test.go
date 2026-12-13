package storage

import (
	"mime"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"personal_site/models"
)

const htmlPayload = "<html><script>alert(1)</script></html>"

func TestUnlistedTypesAreDownloaded(t *testing.T) {
	env := setupConfinement(t)
	for _, name := range []string{"a.html", "A.HTML", "a.svg", "a.xml", "noext", "a.png.html", "中文 檔案.html"} {
		env.write(t, "storage/data/1/"+name, htmlPayload)
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/", nil)
		req.URL.Path = "/file/" + name
		env.r.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code, name)
		assert.Equal(t, "application/octet-stream", w.Header().Get("Content-Type"), name)
		assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"), name)
		assert.Equal(t, "sandbox", w.Header().Get("Content-Security-Policy"), name)

		disposition, params, err := mime.ParseMediaType(w.Header().Get("Content-Disposition"))
		require.NoError(t, err, name)
		assert.Equal(t, "attachment", disposition, name)
		assert.Equal(t, name, params["filename"])
	}
}

func TestListedTypesAreInline(t *testing.T) {
	env := setupConfinement(t)
	cases := []struct{ name, contentType, csp string }{
		{"a.png", "image/png", "sandbox"},
		{"a.JPG", "image/jpeg", "sandbox"},
		{"a.mp4", "video/mp4", "sandbox"},
		{"a.md", "text/plain; charset=utf-8", "sandbox"},
		{"a.pdf", "application/pdf", ""},
	}
	for _, tc := range cases {
		// HTML content must not override the extension.
		env.write(t, "storage/data/1/"+tc.name, htmlPayload)
		w := env.do("GET", "/file/"+tc.name, "")

		require.Equal(t, http.StatusOK, w.Code, tc.name)
		assert.Equal(t, tc.contentType, w.Header().Get("Content-Type"), tc.name)
		assert.Equal(t, tc.csp, w.Header().Get("Content-Security-Policy"), tc.name)
		assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"), tc.name)
		assert.Empty(t, w.Header().Get("Content-Disposition"), tc.name)
	}
}

func TestShareDownloadsAreProtected(t *testing.T) {
	env := setupConfinement(t)
	env.write(t, "storage/data/1/docs/page.html", htmlPayload)
	file := env.share(t, "docs/page.html", models.ShareTypeFile)
	folder := env.share(t, "docs", models.ShareTypeFolder)

	for _, target := range []string{"/share_file/" + file, "/share_folder/" + folder + "/file/page.html"} {
		w := env.do("GET", target, "")
		require.Equal(t, http.StatusOK, w.Code, target)
		assert.Equal(t, "application/octet-stream", w.Header().Get("Content-Type"), target)
		assert.Equal(t, "sandbox", w.Header().Get("Content-Security-Policy"), target)
		assert.Contains(t, w.Header().Get("Content-Disposition"), "attachment", target)
	}
}

func TestRangeRequestKeepsHeaders(t *testing.T) {
	env := setupConfinement(t)
	env.write(t, "storage/data/1/a.mp4", "0123456789")

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/file/a.mp4", nil)
	req.Header.Set("Range", "bytes=2-4")
	env.r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusPartialContent, w.Code)
	assert.Equal(t, "234", w.Body.String())
	assert.Equal(t, "video/mp4", w.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
}
