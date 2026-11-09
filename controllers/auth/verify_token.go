package auth

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"personal_site/config"
	"personal_site/schemas"
)

var (
	// ErrVerifyTokenExpired means the Verification Link was valid once but is too old.
	ErrVerifyTokenExpired = errors.New("verification link expired")
	// ErrVerifyTokenInvalid means the token is malformed, forged, or not a verification token.
	ErrVerifyTokenInvalid = errors.New("verification link invalid")
)

const (
	// verifyBucket is the window in which repeated requests for one user share a
	// token and a mail idempotency key, so a double click sends one email.
	verifyBucket = 5 * time.Minute

	defaultVerifyTokenTTL = time.Hour

	// maxVerifyTokenLen bounds untrusted input before it is parsed.
	maxVerifyTokenLen = 2048
)

// nowFunc is replaced in tests.
var nowFunc = time.Now

// verifyBucketStart returns the start of the bucket that contains now.
func verifyBucketStart(now time.Time) time.Time {
	step := int64(verifyBucket / time.Second)
	return time.Unix(now.Unix()/step*step, 0)
}

func verifyTokenTTL() time.Duration {
	ttl, err := config.GetVariableAsTimeDuration("VERIFY_TOKEN_EXPIRATION")
	if err != nil || ttl <= 0 {
		return defaultVerifyTokenTTL
	}
	return ttl
}

// newVerifyToken makes the token for a Verification Link. It is deterministic
// for one (user, bucket): Resend rejects a reused idempotency key whose payload
// differs, so two requests in the same bucket must produce the same email.
// Expiry counts from the end of the bucket, so a link always lives at least the
// configured time, whenever in the bucket it was requested.
func newVerifyToken(userID uint, bucketStart time.Time) (string, error) {
	key, err := getSecretKey()
	if err != nil {
		return "", err
	}
	claims := schemas.VerifyEmailClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.FormatUint(uint64(userID), 10),
			IssuedAt:  jwt.NewNumericDate(bucketStart),
			NotBefore: jwt.NewNumericDate(bucketStart),
			ExpiresAt: jwt.NewNumericDate(bucketStart.Add(verifyBucket + verifyTokenTTL())),
		},
		Purpose: schemas.VerifyEmailPurpose,
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(key)
}

// parseVerifyToken returns the user id in a verification token. Failures are
// ErrVerifyTokenExpired or ErrVerifyTokenInvalid; any other error is a server problem.
func parseVerifyToken(tokenString string) (uint, error) {
	if tokenString == "" || len(tokenString) > maxVerifyTokenLen {
		return 0, ErrVerifyTokenInvalid
	}
	key, err := getSecretKey()
	if err != nil {
		return 0, err
	}

	claims := &schemas.VerifyEmailClaims{}
	_, err = jwt.ParseWithClaims(tokenString, claims,
		func(*jwt.Token) (interface{}, error) { return key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(nowFunc),
	)
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return 0, ErrVerifyTokenExpired
		}
		return 0, ErrVerifyTokenInvalid
	}

	// A login token has the same key but no purpose: never accept it here.
	if claims.Purpose != schemas.VerifyEmailPurpose {
		return 0, ErrVerifyTokenInvalid
	}
	id, err := strconv.ParseUint(claims.Subject, 10, 64)
	if err != nil || id == 0 {
		return 0, fmt.Errorf("%w: bad subject", ErrVerifyTokenInvalid)
	}
	return uint(id), nil
}
