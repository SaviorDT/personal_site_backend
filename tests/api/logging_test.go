package api

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"personal_site/logging"
	"personal_site/models"
)

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	logs := &bytes.Buffer{}
	logging.Setup(logs, logs, "", "debug")
	t.Cleanup(func() { logging.Setup(io.Discard, io.Discard, "", "") })
	return logs
}

func postJSON(path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, path, strings.NewReader(body))
	router.ServeHTTP(w, req)
	return w
}

func TestAccountLogsHoldNoPersonalData(t *testing.T) {
	setup(t)
	logs := captureLogs(t)
	const email = "alice@example.com"

	require.Equal(t, http.StatusOK, registerUser(t, email).Code)
	link := lastLink(t)
	require.Equal(t, http.StatusFound, get(t, link).Code)

	duplicate := registerUser(t, email)
	assert.Equal(t, http.StatusConflict, duplicate.Code)
	assert.JSONEq(t, `{"error":"Email already registered"}`, duplicate.Body.String())

	assert.Equal(t, http.StatusUnauthorized, postJSON("/auth/login", `{"email":"nobody@example.com","password":"password123"}`).Code)
	assert.Equal(t, http.StatusUnauthorized, postJSON("/auth/login", `{"email":"`+email+`","password":"wrong-password"}`).Code)
	login := postJSON("/auth/login", `{"email":"`+email+`","password":"password123"}`)
	require.Equal(t, http.StatusOK, login.Code)

	var user models.User
	require.NoError(t, db.First(&user).Error)
	output := logs.String()
	for _, want := range []string{"auth.registered", "auth.register_failed", "duplicate_email", "auth.email_verified",
		"mail.verification_sent", "unknown_email", "wrong_password", "auth.login_succeeded"} {
		assert.Contains(t, output, want)
	}
	_, token, _ := strings.Cut(link, "token=")
	require.NotEmpty(t, token)
	for _, secret := range []string{"@example.com", "password123", "wrong-password", user.Identifier, token,
		login.Result().Cookies()[0].Value, "tester"} {
		assert.NotContains(t, output, secret)
	}
}

func TestServerErrorIsLoggedButNotReturned(t *testing.T) {
	setup(t)
	logs := captureLogs(t)
	require.NoError(t, db.Migrator().DropTable(&models.Reurl{}))

	w := get(t, "/reurl", loginCookie(t, 5))

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.JSONEq(t, `{"error":"db error"}`, w.Body.String())
	assert.Contains(t, logs.String(), `"msg":"list reurls: query failed"`)
	assert.Contains(t, logs.String(), "no such table")
	assert.Contains(t, logs.String(), `"user_id":5`)
}

func TestInvalidTokenResponseHasNoDetails(t *testing.T) {
	setup(t)
	w := get(t, "/reurl", &http.Cookie{Name: "auth_token", Value: "garbage"})
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.JSONEq(t, `{"error":"Invalid or expired token"}`, w.Body.String())
}
