package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	authController "personal_site/controllers/auth"
	"personal_site/models"
	"personal_site/schemas"
)

var linkPattern = regexp.MustCompile(`https://backend\.example/auth/verify\?token=[A-Za-z0-9_.\-]+`)

func registerUser(t *testing.T, email string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(
		`{"email":"`+email+`","password":"password123","nickname":"tester"}`))
	router.ServeHTTP(w, req)
	return w
}

func get(t *testing.T, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	router.ServeHTTP(w, req)
	return w
}

// lastLink returns the Verification Link path+query of the last sent email.
func lastLink(t *testing.T) string {
	t.Helper()
	require.NotEmpty(t, mailFake.sent, "an email should have been sent")
	link := linkPattern.FindString(mailFake.sent[len(mailFake.sent)-1].Text)
	require.NotEmpty(t, link, "email should contain a Verification Link")
	u, err := url.Parse(link)
	require.NoError(t, err)
	return u.RequestURI()
}

func loginCookie(t *testing.T, id uint) *http.Cookie {
	t.Helper()
	tok, err := authController.GenerateToken(schemas.TokenPayload{UserID: id, Role: "user", Nickname: "tester"}, id)
	require.NoError(t, err)
	return &http.Cookie{Name: "auth_token", Value: tok}
}

func redirectQuery(t *testing.T, w *httptest.ResponseRecorder) url.Values {
	t.Helper()
	require.Equal(t, http.StatusFound, w.Code)
	loc, err := url.Parse(w.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "https://frontend.example/verified", loc.Scheme+"://"+loc.Host+loc.Path)
	return loc.Query()
}

func userByEmail(t *testing.T, email string) models.User {
	t.Helper()
	var u models.User
	require.NoError(t, db.First(&u, "email = ?", email).Error)
	return u
}

func TestRegisterSendsVerificationEmail(t *testing.T) {
	t.Run("sends one email to the new user and starts unverified", func(t *testing.T) {
		setup(t)
		w := registerUser(t, "new@example.com")

		assert.Equal(t, 200, w.Code)
		assert.Contains(t, w.Body.String(), `"verification_email_sent":true`)
		assert.False(t, userByEmail(t, "new@example.com").Verified)

		require.Len(t, mailFake.sent, 1)
		assert.Equal(t, testVerifyFrom, mailFake.sent[0].From)
		assert.Equal(t, []string{"new@example.com"}, mailFake.sent[0].To)
		assert.Contains(t, mailFake.keys[0], "verify-1-")
		lastLink(t)
	})

	t.Run("registration still succeeds when the mail fails", func(t *testing.T) {
		setup(t)
		mailFake.sendErr = errors.New("resend down")
		w := registerUser(t, "new@example.com")

		assert.Equal(t, 200, w.Code)
		assert.Contains(t, w.Body.String(), `"verification_email_sent":false`)
		assert.NotZero(t, userByEmail(t, "new@example.com").ID)
	})
}

func TestVerifyLink(t *testing.T) {
	t.Run("marks the user verified and redirects to the frontend", func(t *testing.T) {
		setup(t)
		registerUser(t, "v@example.com")

		w := get(t, lastLink(t)) // no cookie: the link alone is enough
		q := redirectQuery(t, w)

		assert.Equal(t, "success", q.Get("verified"))
		assert.Empty(t, q.Get("reason"))
		assert.True(t, userByEmail(t, "v@example.com").Verified)
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	})

	t.Run("opening the link twice is still a success", func(t *testing.T) {
		setup(t)
		registerUser(t, "v@example.com")
		link := lastLink(t)

		get(t, link)
		q := redirectQuery(t, get(t, link))

		assert.Equal(t, "success", q.Get("verified"))
	})

	t.Run("a user that was deleted is not_found", func(t *testing.T) {
		setup(t)
		registerUser(t, "v@example.com")
		link := lastLink(t)
		require.NoError(t, db.Delete(&models.User{}, 1).Error)

		q := redirectQuery(t, get(t, link))

		assert.Equal(t, "failed", q.Get("verified"))
		assert.Equal(t, "not_found", q.Get("reason"))
	})

	t.Run("missing, garbage and login tokens are invalid", func(t *testing.T) {
		setup(t)
		registerUser(t, "v@example.com")

		for name, path := range map[string]string{
			"missing":    "/auth/verify",
			"garbage":    "/auth/verify?token=abc.def.ghi",
			"login":      "/auth/verify?token=" + loginCookie(t, 1).Value,
			"oversized":  "/auth/verify?token=" + strings.Repeat("a", 5000),
			"empty":      "/auth/verify?token=",
			"alg none":   "/auth/verify?token=eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0.eyJzdWIiOiIxIiwicHVycG9zZSI6InZlcmlmeV9lbWFpbCJ9.",
			"wrong sign": "/auth/verify?token=" + forgedToken(t),
		} {
			q := redirectQuery(t, get(t, path))
			assert.Equal(t, "failed", q.Get("verified"), name)
			assert.Equal(t, "invalid", q.Get("reason"), name)
		}
		assert.False(t, userByEmail(t, "v@example.com").Verified)
	})

	t.Run("a verification token cannot be used as a login", func(t *testing.T) {
		setup(t)
		registerUser(t, "v@example.com")
		token := url.QueryEscape(strings.TrimPrefix(lastLink(t), "/auth/verify?token="))

		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodPost, "/auth/change-password",
			strings.NewReader(`{"old_password":"password123","new_password":"newpassword123"}`))
		req.AddCookie(&http.Cookie{Name: "auth_token", Value: token})
		router.ServeHTTP(w, req)

		assert.Equal(t, 401, w.Code)
	})
}

func TestVerifyRequest(t *testing.T) {
	t.Run("requires login", func(t *testing.T) {
		setup(t)
		assert.Equal(t, 401, get(t, "/auth/verify-request").Code)
		assert.Empty(t, mailFake.sent)
	})

	t.Run("sends a working link to the logged-in user", func(t *testing.T) {
		setup(t)
		registerUser(t, "v@example.com")
		mailFake.sent, mailFake.keys = nil, nil

		w := get(t, "/auth/verify-request", loginCookie(t, 1))

		assert.Equal(t, 200, w.Code)
		require.Len(t, mailFake.sent, 1)
		assert.Equal(t, []string{"v@example.com"}, mailFake.sent[0].To)
		assert.Equal(t, "success", redirectQuery(t, get(t, lastLink(t))).Get("verified"))
	})

	t.Run("repeated requests in one window are the same email", func(t *testing.T) {
		setup(t)
		registerUser(t, "v@example.com")
		mailFake.sent, mailFake.keys = nil, nil

		get(t, "/auth/verify-request", loginCookie(t, 1))
		get(t, "/auth/verify-request", loginCookie(t, 1))

		require.Len(t, mailFake.sent, 2)
		// Same key and same body, so Resend de-duplicates instead of rejecting.
		assert.Equal(t, mailFake.keys[0], mailFake.keys[1])
		assert.Equal(t, mailFake.sent[0].Text, mailFake.sent[1].Text)
	})

	t.Run("an already verified user gets no email", func(t *testing.T) {
		setup(t)
		registerUser(t, "v@example.com")
		get(t, lastLink(t))
		mailFake.sent = nil

		w := get(t, "/auth/verify-request", loginCookie(t, 1))

		assert.Equal(t, 200, w.Code)
		assert.Contains(t, w.Body.String(), "already verified")
		assert.Empty(t, mailFake.sent)
	})

	t.Run("a send failure is reported", func(t *testing.T) {
		setup(t)
		registerUser(t, "v@example.com")
		mailFake.sendErr = errors.New("resend down")

		w := get(t, "/auth/verify-request", loginCookie(t, 1))

		assert.Equal(t, 502, w.Code)
		assert.NotContains(t, w.Body.String(), "resend down", "internal errors must not leak")
	})

	t.Run("a placeholder address is not mailed", func(t *testing.T) {
		setup(t)
		require.NoError(t, db.Create(&models.User{
			Nickname: "gh", Role: models.RoleUser, Provider: models.AuthProviderGitHub,
			Email: "github_9@users.noreply.github.local", Identifier: "9",
		}).Error)

		w := get(t, "/auth/verify-request", loginCookie(t, 1))

		assert.Equal(t, 400, w.Code)
		assert.Empty(t, mailFake.sent)
	})
}

// forgedToken is shaped like a real verification token but signed with another key.
func forgedToken(t *testing.T) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, schemas.VerifyEmailClaims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "1", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
		Purpose:          schemas.VerifyEmailPurpose,
	}).SignedString([]byte("not-the-server-key"))
	require.NoError(t, err)
	return tok
}
