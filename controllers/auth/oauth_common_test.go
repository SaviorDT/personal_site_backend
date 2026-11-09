package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"personal_site/models"
)

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&models.User{}))
	return db
}

func TestEnsureUserFromOAuth(t *testing.T) {
	g := models.AuthProviderGoogle

	t.Run("a new user starts as the provider says", func(t *testing.T) {
		db := newTestDB(t)
		yes, created, err := ensureUserFromOAuth(db, g, "sub-1", "a@example.com", true, "A")
		require.NoError(t, err)
		assert.True(t, created)
		assert.True(t, yes.Verified)

		no, created, err := ensureUserFromOAuth(db, g, "sub-2", "b@example.com", false, "B")
		require.NoError(t, err)
		assert.True(t, created)
		assert.False(t, no.Verified)

		var stored models.User
		require.NoError(t, db.First(&stored, no.ID).Error)
		assert.False(t, stored.Verified)
	})

	t.Run("an unverified user is upgraded once the provider vouches", func(t *testing.T) {
		db := newTestDB(t)
		_, _, err := ensureUserFromOAuth(db, g, "sub-1", "a@example.com", false, "A")
		require.NoError(t, err)

		user, created, err := ensureUserFromOAuth(db, g, "sub-1", "a@example.com", true, "A")
		require.NoError(t, err)
		assert.False(t, created)
		assert.True(t, user.Verified)

		var stored models.User
		require.NoError(t, db.First(&stored, user.ID).Error)
		assert.True(t, stored.Verified)
	})

	t.Run("a verified user is never downgraded", func(t *testing.T) {
		db := newTestDB(t)
		_, _, err := ensureUserFromOAuth(db, g, "sub-1", "a@example.com", true, "A")
		require.NoError(t, err)

		user, _, err := ensureUserFromOAuth(db, g, "sub-1", "a@example.com", false, "A")
		require.NoError(t, err)
		assert.True(t, user.Verified)
	})
}

type stubSender struct {
	calls int
	err   error
}

func (s *stubSender) SendVerification(context.Context, models.User) error {
	s.calls++
	return s.err
}

func TestSendVerificationBestEffort(t *testing.T) {
	ctx := context.Background()
	real := models.User{Email: "a@example.com"}

	t.Run("reports whether a mail went out", func(t *testing.T) {
		ok := &stubSender{}
		assert.True(t, sendVerificationBestEffort(ctx, ok, real))
		assert.Equal(t, 1, ok.calls)

		failing := &stubSender{err: errors.New("boom")}
		assert.False(t, sendVerificationBestEffort(ctx, failing, real))
	})

	t.Run("placeholder addresses are skipped", func(t *testing.T) {
		s := &stubSender{}
		assert.False(t, sendVerificationBestEffort(ctx, s, models.User{Email: "github_1@users.noreply.github.local"}))
		assert.Zero(t, s.calls)
	})
}
