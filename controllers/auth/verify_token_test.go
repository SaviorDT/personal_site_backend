package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"personal_site/schemas"
)

func useTestKey(t *testing.T) {
	t.Helper()
	oldKey, oldNow := getSecretKey, nowFunc
	getSecretKey = func() ([]byte, error) { return []byte("verify_test_secret"), nil }
	t.Cleanup(func() { getSecretKey, nowFunc = oldKey, oldNow })
}

func TestVerifyToken(t *testing.T) {
	t.Setenv("VERIFY_TOKEN_EXPIRATION", "1h")
	start := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)

	t.Run("round trip returns the user id", func(t *testing.T) {
		useTestKey(t)
		nowFunc = func() time.Time { return start.Add(time.Minute) }

		tok, err := newVerifyToken(42, verifyBucketStart(nowFunc()))
		require.NoError(t, err)

		id, err := parseVerifyToken(tok)
		require.NoError(t, err)
		assert.Equal(t, uint(42), id)
	})

	t.Run("same user and bucket give the same token", func(t *testing.T) {
		useTestKey(t)
		a, _ := newVerifyToken(7, start)
		b, _ := newVerifyToken(7, start)
		c, _ := newVerifyToken(8, start)
		assert.Equal(t, a, b)
		assert.NotEqual(t, a, c)
	})

	t.Run("lives at least the configured time, then expires", func(t *testing.T) {
		useTestKey(t)
		tok, _ := newVerifyToken(1, start)

		nowFunc = func() time.Time { return start.Add(time.Hour) }
		_, err := parseVerifyToken(tok)
		assert.NoError(t, err)

		nowFunc = func() time.Time { return start.Add(time.Hour + verifyBucket + time.Second) }
		_, err = parseVerifyToken(tok)
		assert.ErrorIs(t, err, ErrVerifyTokenExpired)
	})

	t.Run("a login token is not a verification token", func(t *testing.T) {
		useTestKey(t)
		login, err := GenerateToken(schemas.TokenPayload{UserID: 1, Role: "user"}, 1)
		require.NoError(t, err)

		_, err = parseVerifyToken(login)
		assert.ErrorIs(t, err, ErrVerifyTokenInvalid)
	})

	t.Run("a verification token is not a login token", func(t *testing.T) {
		useTestKey(t)
		tok, _ := newVerifyToken(1, verifyBucketStart(nowFunc()))

		_, err := ValidateToken(tok)
		assert.Error(t, err)
	})

	t.Run("a token without purpose or with another signature is invalid", func(t *testing.T) {
		useTestKey(t)
		claims := schemas.VerifyEmailClaims{RegisteredClaims: jwt.RegisteredClaims{
			Subject: "1", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		}}
		noPurpose, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("verify_test_secret"))
		claims.Purpose = schemas.VerifyEmailPurpose
		wrongKey, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("other"))
		noExp, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, schemas.VerifyEmailClaims{
			RegisteredClaims: jwt.RegisteredClaims{Subject: "1"}, Purpose: schemas.VerifyEmailPurpose,
		}).SignedString([]byte("verify_test_secret"))

		for name, tok := range map[string]string{"no purpose": noPurpose, "wrong key": wrongKey, "no expiry": noExp} {
			_, err := parseVerifyToken(tok)
			assert.ErrorIs(t, err, ErrVerifyTokenInvalid, name)
		}
	})
}
