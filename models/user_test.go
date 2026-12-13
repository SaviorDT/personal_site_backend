package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestUserJSONExposesOnlyPublicFields(t *testing.T) {
	user := User{
		Model:      gorm.Model{ID: 7},
		Nickname:   "alice",
		Role:       RoleAdmin,
		Provider:   AuthProviderPassword,
		Email:      "alice@example.com",
		Identifier: "secret-hash",
		Verified:   true,
	}
	const public = `{"ID":7,"Nickname":"alice"}`

	for name, value := range map[string]any{"value": user, "pointer": &user} {
		t.Run(name, func(t *testing.T) {
			got, err := json.Marshal(value)
			require.NoError(t, err)
			assert.JSONEq(t, public, string(got))
		})
	}

	t.Run("nested as reurl owner", func(t *testing.T) {
		got, err := json.Marshal([]Reurl{{Owner: user}})
		require.NoError(t, err)

		var decoded []struct {
			Owner json.RawMessage `json:"owner"`
		}
		require.NoError(t, json.Unmarshal(got, &decoded))
		require.Len(t, decoded, 1)
		assert.JSONEq(t, public, string(decoded[0].Owner))
	})
}
