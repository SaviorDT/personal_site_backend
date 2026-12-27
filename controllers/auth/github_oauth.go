package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"personal_site/apipaths"
	"personal_site/config"
	"personal_site/models"
	"personal_site/schemas"

	"github.com/gin-gonic/gin"
	"golang.org/x/oauth2"
	oauthgithub "golang.org/x/oauth2/github"
	"gorm.io/gorm"
)

var githubOAuthConfig *oauth2.Config

func getGitHubOAuthConfig() (*oauth2.Config, error) {
	if githubOAuthConfig != nil {
		return githubOAuthConfig, nil
	}

	clientID, err := config.GetVariableAsString("GITHUB_CLIENT_ID")
	if err != nil {
		return nil, err
	}
	clientSecret, err := config.GetVariableAsString("GITHUB_CLIENT_SECRET")
	if err != nil {
		return nil, err
	}
	// Build redirect URL from shared path constant
	redirectURL := computeRedirectURL(apipaths.GitHubCallbackPath)
	githubOAuthConfig = &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Scopes:       []string{"read:user", "user:email"},
		Endpoint:     oauthgithub.Endpoint,
		RedirectURL:  redirectURL,
	}

	return githubOAuthConfig, nil
}

// GitHubLoginStart redirects user to GitHub authorization URL
func GitHubLoginStart(c *gin.Context) {
	conf, err := getGitHubOAuthConfig()
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "oauth login: provider is not configured", "error", err, "provider", models.AuthProviderGitHub)
		c.JSON(500, gin.H{"error": "GitHub OAuth not configured"})
		return
	}
	state, ok := startOAuth(c, models.AuthProviderGitHub)
	if !ok {
		return
	}
	authURL := conf.AuthCodeURL(state, oauth2.AccessTypeOnline)
	c.Redirect(302, authURL)
}

// GitHubLoginCallback handles GitHub redirect
func GitHubLoginCallback(c *gin.Context, db *gorm.DB, sender VerificationSender) {
	conf, err := getGitHubOAuthConfig()
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "oauth login: provider is not configured", "error", err, "provider", models.AuthProviderGitHub)
		c.JSON(500, gin.H{"error": "GitHub OAuth not configured"})
		return
	}

	redirectBack, ok := checkOAuthState(c, models.AuthProviderGitHub)
	if !ok {
		return
	}

	code := c.Query("code")
	if code == "" {
		c.JSON(400, gin.H{"error": "Missing code"})
		return
	}

	token, err := conf.Exchange(context.Background(), code)
	if err != nil {
		slog.WarnContext(c.Request.Context(), "oauth login: code exchange failed",
			"event", "auth.login_failed", "reason", "code_exchange_failed", "provider", models.AuthProviderGitHub, "error", err)
		c.JSON(401, gin.H{"error": "Code exchange failed"})
		return
	}

	ghUser, ghEmail, emailVerified, err := fetchGitHubUser(c.Request.Context(), token.AccessToken)
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "oauth login: fetch user profile failed", "error", err, "provider", models.AuthProviderGitHub)
		c.JSON(500, gin.H{"error": "Failed to fetch GitHub user"})
		return
	}

	// Ensure we have an email (GitHub can hide email)
	email := ghEmail
	if email == "" {
		// Create a synthetic email to satisfy NOT NULL + UNIQUE constraint
		email = fmt.Sprintf("github_%d@users.noreply.github.local", ghUser.ID)
	}

	// A placeholder address proves nothing, whatever GitHub said.
	user, created, err := ensureUserFromOAuth(db, models.AuthProviderGitHub, fmt.Sprintf("%d", ghUser.ID), email,
		emailVerified && ghEmail != "", ghUser.Login, ghUser.Name)
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "oauth login: find or create user failed", "error", err, "provider", models.AuthProviderGitHub)
		c.JSON(500, gin.H{"error": "Database error"})
		return
	}
	if created {
		slog.InfoContext(c.Request.Context(), "user registered",
			"event", "auth.registered", "provider", models.AuthProviderGitHub, "user_id", user.ID)
	}
	if created && !user.Verified {
		sendVerificationBestEffort(c.Request.Context(), sender, user)
	}

	// Generate our JWT token and set cookie
	jwtToken, err := GenerateToken(schemas.TokenPayload{UserID: user.ID, Role: string(user.Role), Nickname: user.Nickname}, user.ID)
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "oauth login: generate token failed", "error", err, "provider", models.AuthProviderGitHub, "user_id", user.ID)
		c.JSON(500, gin.H{"error": "Failed to generate token"})
		return
	}

	if !setAuthCookie(c, jwtToken) {
		return
	}
	logLoginSucceeded(c, user.ID, models.AuthProviderGitHub)
	finalizeLoginResponse(c, redirectBack, user, "GitHub login successful")
}

type gitHubUser struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name"`
}

type gitHubEmail struct {
	Email    string `json:"email"`
	Primary  bool   `json:"primary"`
	Verified bool   `json:"verified"`
}

// fetchGitHubUser also reports whether GitHub vouches for the returned email.
// Failing to get the email is not fatal: the user logs in with a placeholder address.
func fetchGitHubUser(ctx context.Context, accessToken string) (*gitHubUser, string, bool, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	req, _ := http.NewRequest("GET", "https://api.github.com/user", nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, "", false, fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}
	var u gitHubUser
	if err := json.NewDecoder(resp.Body).Decode(&u); err != nil {
		return nil, "", false, err
	}

	// Fetch emails
	req2, _ := http.NewRequest("GET", "https://api.github.com/user/emails", nil)
	req2.Header.Set("Authorization", "Bearer "+accessToken)
	req2.Header.Set("Accept", "application/vnd.github+json")
	resp2, err := client.Do(req2)
	if err != nil {
		slog.WarnContext(ctx, "oauth login: fetch GitHub emails failed", "error", err)
		return &u, "", false, nil
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != 200 {
		slog.WarnContext(ctx, "oauth login: fetch GitHub emails failed", "status", resp2.StatusCode)
		return &u, "", false, nil
	}
	var emails []gitHubEmail
	if err := json.NewDecoder(resp2.Body).Decode(&emails); err != nil {
		slog.WarnContext(ctx, "oauth login: decode GitHub emails failed", "error", err)
		return &u, "", false, nil
	}
	for _, e := range emails {
		if e.Primary && e.Verified && e.Email != "" {
			return &u, e.Email, true, nil
		}
	}
	// fallback first
	if len(emails) > 0 && emails[0].Email != "" {
		return &u, emails[0].Email, emails[0].Verified, nil
	}
	return &u, "", false, nil
}
