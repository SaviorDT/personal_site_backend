package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func oauthState(nonce, redirect string) string {
	b, _ := json.Marshal(map[string]string{"n": nonce, "r": redirect})
	return base64.RawURLEncoding.EncodeToString(b)
}

// No case here reaches the code exchange, so no provider is ever called.
func TestOAuthRedirectAndState(t *testing.T) {
	setup(t)

	for _, provider := range []string{"github", "google"} {
		start := "/auth/login-" + provider
		callback := start + "-callback"
		cookieName := "oauth_state_" + provider

		t.Run(provider+" start rejects a redirect outside the allowlist", func(t *testing.T) {
			for _, bad := range []string{
				"https://evil.example/",
				"https://frontend.example.evil.example/",
				"https://frontend.example@evil.example/",
				"https://evil.example\\@frontend.example/",
				"http://frontend.example/",
				"https://frontend.example:8443/",
				"//evil.example/",
				"/relative",
				"javascript:alert(1)",
				"http://[::1",
			} {
				w := get(t, start+"?"+url.Values{"redirect": {bad}}.Encode())
				assert.Equal(t, http.StatusBadRequest, w.Code, bad)
				assert.Empty(t, w.Result().Cookies(), bad)
			}
		})

		t.Run(provider+" start binds the state to a cookie", func(t *testing.T) {
			target := testOAuthOrigin + "/after?x=1"
			w := get(t, start+"?"+url.Values{"redirect": {target}}.Encode())
			require.Equal(t, http.StatusFound, w.Code)

			cookies := w.Result().Cookies()
			require.Len(t, cookies, 1)
			assert.Equal(t, cookieName, cookies[0].Name)
			assert.True(t, cookies[0].HttpOnly)
			assert.True(t, cookies[0].Secure)
			assert.Equal(t, http.SameSiteLaxMode, cookies[0].SameSite)

			loc, err := url.Parse(w.Header().Get("Location"))
			require.NoError(t, err)
			assert.Equal(t, oauthState(cookies[0].Value, target), loc.Query().Get("state"))
		})

		t.Run(provider+" callback requires the matching cookie", func(t *testing.T) {
			path := callback + "?code=x&state=" + oauthState("attacker", "")
			for _, w := range []int{
				get(t, path).Code,
				get(t, path, &http.Cookie{Name: cookieName, Value: "victim"}).Code,
				get(t, callback+"?code=x", &http.Cookie{Name: cookieName, Value: "victim"}).Code,
			} {
				assert.Equal(t, http.StatusBadRequest, w)
			}
		})

		t.Run(provider+" callback rechecks the redirect in state", func(t *testing.T) {
			w := get(t, callback+"?code=x&state="+oauthState("n1", "https://evil.example/"),
				&http.Cookie{Name: cookieName, Value: "n1"})
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.Contains(t, w.Body.String(), "not allowed")
		})

		t.Run(provider+" callback accepts a matching state", func(t *testing.T) {
			// Without a code it stops right after the state check.
			w := get(t, callback+"?state="+oauthState("n1", testOAuthOrigin),
				&http.Cookie{Name: cookieName, Value: "n1"})
			assert.Contains(t, w.Body.String(), "Missing code")
		})
	}
}
