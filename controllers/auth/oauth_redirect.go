package auth

import (
	"net/url"
	"slices"
	"strings"

	"personal_site/config"
)

// parseLoginRedirect accepts only an http(s) URL whose origin is allowlisted.
// Unset allowlist rejects everything.
func parseLoginRedirect(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, false
	}
	allowed, err := config.GetVariableAsString("OAUTH_REDIRECT_ALLOWED_ORIGINS")
	if err != nil {
		return nil, false
	}
	origin := u.Scheme + "://" + u.Host
	ok := slices.ContainsFunc(strings.Split(allowed, ","), func(entry string) bool {
		return strings.EqualFold(origin, strings.TrimSuffix(strings.TrimSpace(entry), "/"))
	})
	return u, ok
}
