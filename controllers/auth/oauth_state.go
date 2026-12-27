package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"personal_site/models"

	"github.com/gin-gonic/gin"
)

const oauthStateTTL = 10 * time.Minute

type oauthState struct {
	Nonce    string `json:"n"`
	Redirect string `json:"r"`
}

// startOAuth validates ?redirect, binds a nonce to this browser and returns the
// state for the provider. On failure the response is already written.
func startOAuth(c *gin.Context, provider models.AuthProvider) (string, bool) {
	redirect := c.Query("redirect")
	if redirect != "" {
		if _, ok := parseLoginRedirect(redirect); !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Redirect URL is not allowed"})
			return "", false
		}
	}

	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		slog.ErrorContext(c.Request.Context(), "oauth login: create state failed", "error", err, "provider", provider)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to start login"})
		return "", false
	}
	nonce := base64.RawURLEncoding.EncodeToString(b)
	state, err := json.Marshal(oauthState{Nonce: nonce, Redirect: redirect})
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "oauth login: create state failed", "error", err, "provider", provider)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to start login"})
		return "", false
	}

	setOAuthStateCookie(c, provider, nonce, int(oauthStateTTL.Seconds()))
	return base64.RawURLEncoding.EncodeToString(state), true
}

// checkOAuthState rejects a callback this browser did not start (login CSRF) and
// returns the redirect target, nil if none. On failure the response is already written.
func checkOAuthState(c *gin.Context, provider models.AuthProvider) (*url.URL, bool) {
	var state oauthState
	raw, err := base64.RawURLEncoding.DecodeString(c.Query("state"))
	if err == nil {
		err = json.Unmarshal(raw, &state)
	}
	nonce, cookieErr := c.Cookie(oauthStateCookie(provider))
	if err != nil || cookieErr != nil || nonce == "" ||
		subtle.ConstantTimeCompare([]byte(nonce), []byte(state.Nonce)) != 1 {
		logStateRejected(c, provider, "state_mismatch")
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid or expired state"})
		return nil, false
	}
	// Single use. Cleared only on a match, so a forged callback cannot cancel a real login.
	setOAuthStateCookie(c, provider, "", -1)

	if state.Redirect == "" {
		return nil, true
	}
	// State is unsigned: validate again.
	target, ok := parseLoginRedirect(state.Redirect)
	if !ok {
		logStateRejected(c, provider, "redirect_not_allowed")
		c.JSON(http.StatusBadRequest, gin.H{"error": "Redirect URL is not allowed"})
		return nil, false
	}
	return target, true
}

func logStateRejected(c *gin.Context, provider models.AuthProvider, reason string) {
	slog.WarnContext(c.Request.Context(), "oauth login: callback state rejected",
		"event", "auth.oauth_state_rejected", "provider", provider, "reason", reason)
}

func oauthStateCookie(provider models.AuthProvider) string {
	return "oauth_state_" + string(provider)
}

func setOAuthStateCookie(c *gin.Context, provider models.AuthProvider, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     oauthStateCookie(provider),
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   true,
		HttpOnly: true,
		// Lax: must survive the top-level redirect back from the provider.
		SameSite: http.SameSiteLaxMode,
	})
}
