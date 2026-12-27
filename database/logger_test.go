package database

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"personal_site/logging"
	"personal_site/models"
)

func TestQueryLogger(t *testing.T) {
	var logs bytes.Buffer
	logging.Setup(&logs, &logs, "", "debug")
	t.Cleanup(func() { logging.Setup(io.Discard, io.Discard, "", "") })

	db, err := initSQLiteDB(":memory:")
	require.NoError(t, err)
	user := func() *models.User {
		return &models.User{Nickname: "n", Role: models.RoleUser, Provider: models.AuthProviderPassword,
			Email: "alice@example.com", Identifier: "bcrypt-hash"}
	}
	require.NoError(t, db.Create(user()).Error)
	logs.Reset()

	assert.ErrorIs(t, db.Create(user()).Error, gorm.ErrDuplicatedKey)
	assert.Empty(t, logs.String(), "query errors are left to the caller")

	// Real SQL goes through the ParamsFilter, then is reported as if it had been slow.
	statement := db.Session(&gorm.Session{DryRun: true}).Where("email = ?", "alice@example.com").Find(&models.User{}).Statement
	sql, params := queryLogger{}.ParamsFilter(context.Background(), statement.SQL.String(), statement.Vars...)
	queryLogger{}.Trace(context.Background(), time.Now().Add(-time.Second), func() (string, int64) {
		return db.Dialector.Explain(sql, params...), 1
	}, nil)
	assert.Contains(t, logs.String(), "slow query")
	assert.Contains(t, logs.String(), "email = ?")
	assert.NotContains(t, logs.String(), "alice@example.com")
}
