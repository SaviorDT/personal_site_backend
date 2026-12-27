package auth

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"personal_site/config"
	"personal_site/logging"
	"personal_site/models"
	"personal_site/schemas"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type registerRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Nickname string `json:"nickname" binding:"required,max=64"` // same as the column size
	Password string `json:"password" binding:"required,min=8"`
}

type loginRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required,min=8"`
}

type loginResponse struct {
	UserID   uint   `json:"user_id"`
	Message  string `json:"message"`
	Role     string `json:"role"`
	Nickname string `json:"nickname"`
	// Token        string `json:"token"`
	// RefreshToken string `json:"refresh_token,omitempty"` // 可選的刷新 token
}

type changePasswordRequest struct {
	OldPassword string `json:"old_password" binding:"required,min=8"`
	NewPassword string `json:"new_password" binding:"required,min=8"`
}

func Register(c *gin.Context, db *gorm.DB, sender VerificationSender) {
	var req registerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	hashedPassword, err := hashPassword(req.Password)
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "register: hash password failed", "error", err)
		c.JSON(500, gin.H{"error": "unable to hash password"})
		return
	}

	user := models.User{
		Nickname:   req.Nickname,
		Role:       models.RoleUser,
		Provider:   models.AuthProviderPassword,
		Email:      req.Email,
		Identifier: string(hashedPassword), // In a real application, you should hash the password
	}

	err = db.Create(&user).Error
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		slog.WarnContext(c.Request.Context(), "register: email already registered",
			"event", "auth.register_failed", "reason", "duplicate_email")
		c.JSON(http.StatusConflict, gin.H{"error": "Email already registered"})
		return
	}
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "register: create user failed", "error", err)
		c.JSON(500, gin.H{"error": "Failed to create user"})
		return
	}

	slog.InfoContext(c.Request.Context(), "user registered",
		"event", "auth.registered", "provider", user.Provider, "user_id", user.ID)

	// Registration stands even if the mail fails: the user can ask again via /auth/verify-request.
	sent := sendVerificationBestEffort(c.Request.Context(), sender, user)
	c.JSON(200, gin.H{
		"message":                 "User registered successfully",
		"user_id":                 user.ID,
		"verification_email_sent": sent,
	})
}

func Login(c *gin.Context, db *gorm.DB) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	// Attempt to login
	var user models.User
	err1 := db.Select("ID", "Role", "Nickname", "Identifier").Where("email = ?", req.Email).First(&user).Error // Cannot find user
	err2 := bcrypt.CompareHashAndPassword([]byte(user.Identifier), []byte(req.Password))                       // Password mismatch

	// Login failed
	if err1 != nil || err2 != nil {
		logPasswordLoginFailure(c, user.ID, err1)
		c.JSON(401, gin.H{"error": "Invalid email or password"})
		return
	}

	// login successful
	token, err := GenerateToken(schemas.TokenPayload{
		UserID:   user.ID,
		Role:     string(user.Role),
		Nickname: user.Nickname,
	}, user.ID)
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "login: generate token failed", "error", err, "user_id", user.ID)
		c.JSON(500, gin.H{"error": "Failed to generate token"})
		return
	}

	if !setAuthCookie(c, token) {
		return
	}
	logLoginSucceeded(c, user.ID, models.AuthProviderPassword)

	c.JSON(200, loginResponse{
		UserID:   user.ID,
		Message:  "Login successful",
		Role:     string(user.Role),
		Nickname: user.Nickname,
	})
}

// lookupErr is the error of finding the user by email, nil if one was found.
func logPasswordLoginFailure(c *gin.Context, userID uint, lookupErr error) {
	ctx := c.Request.Context()
	if lookupErr != nil && !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
		slog.ErrorContext(ctx, "login: load user failed", "error", lookupErr)
		return
	}
	attrs := []any{"event", "auth.login_failed", "provider", models.AuthProviderPassword}
	if lookupErr != nil {
		attrs = append(attrs, "reason", "unknown_email")
	} else {
		attrs = append(attrs, "reason", "wrong_password", "user_id", userID)
	}
	slog.WarnContext(ctx, "login failed", attrs...)
}

func logLoginSucceeded(c *gin.Context, userID uint, provider models.AuthProvider) {
	ctx := c.Request.Context()
	logging.SetUserID(ctx, userID)
	slog.InfoContext(ctx, "login succeeded", "event", "auth.login_succeeded", "provider", provider)
}

func Logout(c *gin.Context) {
	// 清除 auth_token cookie
	removeAuthCookie(c)

	c.JSON(200, gin.H{"message": "Logged out successfully"})
}

func hashPassword(password string) (string, error) {
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hashedPassword), nil
}

func checkPasswordHash(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

func ChangePassword(c *gin.Context, db *gorm.DB) {
	var req changePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	user, exists := c.Get("user")

	if !exists {
		c.JSON(401, gin.H{"error": "Unauthorized"})
		return
	}

	tokenUser, ok := user.(schemas.TokenUser)
	if !ok {
		c.JSON(401, gin.H{"error": "Unauthorized"})
		return
	}

	var dbUser models.User
	if err := db.First(&dbUser, tokenUser.ID).Error; err != nil {
		slog.ErrorContext(c.Request.Context(), "change password: load user failed", "error", err)
		c.JSON(500, gin.H{"error": "Failed to find user"})
		return
	}

	if dbUser.Provider != models.AuthProviderPassword {
		logPasswordChangeFailure(c, "not_a_password_account")
		c.JSON(403, gin.H{"error": "Password change only allowed for password-based accounts"})
		return
	}

	if !checkPasswordHash(req.OldPassword, dbUser.Identifier) {
		logPasswordChangeFailure(c, "wrong_old_password")
		c.JSON(403, gin.H{"error": "Old password is incorrect"})
		return
	}

	newHashedPassword, err := hashPassword(req.NewPassword)
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "change password: hash password failed", "error", err)
		c.JSON(500, gin.H{"error": "Failed to hash new password"})
		return
	}

	dbUser.Identifier = newHashedPassword
	if err := db.Save(&dbUser).Error; err != nil {
		slog.ErrorContext(c.Request.Context(), "change password: save failed", "error", err)
		c.JSON(500, gin.H{"error": "Failed to update password"})
		return
	}

	slog.InfoContext(c.Request.Context(), "password changed", "event", "auth.password_changed")
	c.JSON(200, gin.H{"message": "Password changed successfully"})
}

func logPasswordChangeFailure(c *gin.Context, reason string) {
	slog.WarnContext(c.Request.Context(), "change password: rejected",
		"event", "auth.password_change_failed", "reason", reason)
}

// ================= Helpers used by multiple providers =================

func fallbackNickname(parts ...string) string {
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			return p
		}
	}
	return "github_user"
}

// setAuthCookie reports whether the cookie was set. On failure the response is already written.
func setAuthCookie(c *gin.Context, token string) bool {
	exp, err := config.GetVariableAsTimeDuration("DEFAULT_TOKEN_EXPIRATION")
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "login: DEFAULT_TOKEN_EXPIRATION is missing or invalid", "error", err)
		c.JSON(500, gin.H{"error": "Failed to get token expiration duration"})
		return false
	}

	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(
		"auth_token",       // cookie name
		token,              // cookie value
		int(exp.Seconds()), // max age in seconds
		"/",                // path
		"",                 // domain (empty means current domain)
		true,               // secure (set to true in production with HTTPS)
		true,               // httpOnly
	)
	return true
}

func removeAuthCookie(c *gin.Context) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(
		"auth_token", // cookie name
		"",           // empty value
		-1,           // max age -1 (delete immediately)
		"/",          // path
		"",           // domain (empty means current domain)
		true,         // secure (set to true in production with HTTPS)
		true,         // httpOnly
	)
}
