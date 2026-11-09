package schemas

import (
	"personal_site/config"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type TokenClaims struct {
	jwt.RegisteredClaims
	Payload TokenPayload `json:"payload"`
	// Purpose is empty for login tokens. Tokens made for another job (e.g.
	// email verification) set it, so they can never be accepted as a login.
	Purpose string `json:"purpose,omitempty"`
}

// VerifyEmailPurpose marks a token that may only be used to verify an email address.
const VerifyEmailPurpose = "verify_email"

// VerifyEmailClaims is the body of a Verification Link token. It carries only
// the user id (as Subject): no role or nickname, so it grants nothing by itself.
type VerifyEmailClaims struct {
	jwt.RegisteredClaims
	Purpose string `json:"purpose"`
}

type TokenPayload struct {
	UserID   uint   `json:"user_id"`
	Role     string `json:"role"`
	Nickname string `json:"nickname"`
}

type TokenUser struct {
	ID       uint
	Role     string
	Nickname string
}

func NewTokenClaims[T interface{ ~string | ~uint }](sub T) *TokenClaims {
	var subject string
	switch v := any(sub).(type) {
	case string:
		subject = v
	case uint:
		subject = strconv.FormatUint(uint64(v), 10)
	}

	now := time.Now()
	exp, err := config.GetVariableAsTimeDuration("DEFAULT_TOKEN_EXPIRATION")
	if err != nil {
		exp = 12 * time.Hour // Default to 12 hours if not set
	}
	return &TokenClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "https://後端.夢.台灣",
			Subject:   subject,
			Audience:  []string{"https://夢.台灣", "https://後端.夢.台灣"},
			ExpiresAt: jwt.NewNumericDate(now.Add(exp)),
			NotBefore: jwt.NewNumericDate(now),
			IssuedAt:  jwt.NewNumericDate(now),
			ID:        randomString(16),
		},
	}
}

func (t *TokenPayload) ExtractUser() TokenUser {
	return TokenUser{
		ID:       t.UserID,
		Role:     t.Role,
		Nickname: t.Nickname,
	}
}

func randomString(n int) string {
	return uuid.NewString()
}
