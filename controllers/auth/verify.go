package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"personal_site/apipaths"
	"personal_site/config"
	mailController "personal_site/controllers/mail"
	"personal_site/models"
	"personal_site/schemas"
)

// errNoDeliverableEmail means the account only has a placeholder address (a
// provider that hid the email), so a Verification Email would go nowhere.
var errNoDeliverableEmail = errors.New("account has no deliverable email address")

// Reasons reported to the frontend when verification fails.
const (
	verifyReasonExpired  = "expired"
	verifyReasonInvalid  = "invalid"
	verifyReasonNotFound = "not_found"
)

// VerificationSender sends a Verification Email to a user's own address.
// Register and the OAuth callbacks depend on this, not on the mail package.
type VerificationSender interface {
	SendVerification(ctx context.Context, user models.User) error
}

// VerificationController handles the Verification Link and its re-request.
type VerificationController struct {
	db     *gorm.DB
	mailer mailController.VerificationMailer
}

func NewVerificationController(db *gorm.DB, mailer mailController.VerificationMailer) *VerificationController {
	return &VerificationController{db: db, mailer: mailer}
}

// SendVerification emails user a fresh Verification Link.
func (v *VerificationController) SendVerification(ctx context.Context, user models.User) error {
	if !hasDeliverableEmail(user.Email) {
		return errNoDeliverableEmail
	}

	bucket := verifyBucketStart(nowFunc())
	token, err := newVerifyToken(user.ID, bucket)
	if err != nil {
		return fmt.Errorf("make verification token: %w", err)
	}

	link := computeRedirectURL(apipaths.VerifyPath) + "?" + url.Values{"token": {token}}.Encode()
	err = v.mailer.SendVerificationEmail(ctx, mailController.VerificationEmail{
		To:             user.Email,
		Link:           link,
		ValidFor:       verifyTokenTTL(),
		IdempotencyKey: fmt.Sprintf("verify-%d-%d", user.ID, bucket.Unix()),
	})
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "verification email sent", "event", "mail.verification_sent", "user_id", user.ID)
	return nil
}

// Verify is the target of the Verification Link. It marks the user Verified
// and redirects to the frontend with the outcome. See
// docs/adr/0001-verify-email-on-get.md for why a plain GET is enough.
func (v *VerificationController) Verify(c *gin.Context) {
	// The URL carries a credential: keep it out of caches.
	c.Header("Cache-Control", "no-store")

	// Check config first so a misconfigured server changes nothing.
	target, err := verifyRedirectBase()
	if err != nil {
		slog.ErrorContext(c.Request.Context(), "verify email: not configured", "error", err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Email verification is not configured"})
		return
	}

	userID, err := parseVerifyToken(c.Query("token"))
	switch {
	case errors.Is(err, ErrVerifyTokenExpired):
		redirectVerifyResult(c, target, verifyReasonExpired)
		return
	case errors.Is(err, ErrVerifyTokenInvalid):
		redirectVerifyResult(c, target, verifyReasonInvalid)
		return
	case err != nil:
		slog.ErrorContext(c.Request.Context(), "verify email: token check failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify"})
		return
	}

	var user models.User
	if err := v.db.First(&user, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			redirectVerifyResult(c, target, verifyReasonNotFound)
			return
		}
		slog.ErrorContext(c.Request.Context(), "verify email: load user failed", "error", err, "user_id", userID)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify"})
		return
	}

	// Already verified counts as success, so opening the link twice is harmless.
	if !user.Verified {
		if err := v.db.Model(&user).Update("verified", true).Error; err != nil {
			slog.ErrorContext(c.Request.Context(), "verify email: mark user verified failed", "error", err, "user_id", user.ID)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify"})
			return
		}
		slog.InfoContext(c.Request.Context(), "email verified", "event", "auth.email_verified", "user_id", user.ID)
	}
	redirectVerifyResult(c, target, "")
}

// Request sends the logged-in user a Verification Email again.
func (v *VerificationController) Request(c *gin.Context) {
	rawUser, _ := c.Get("user")
	tokenUser, ok := rawUser.(schemas.TokenUser)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var user models.User
	if err := v.db.First(&user, tokenUser.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
			return
		}
		slog.ErrorContext(c.Request.Context(), "request verification email: load user failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to find user"})
		return
	}

	// Nothing to prove, and a send costs money.
	if user.Verified {
		c.JSON(http.StatusOK, gin.H{"message": "Email already verified"})
		return
	}

	switch err := v.SendVerification(c.Request.Context(), user); {
	case err == nil:
		c.JSON(http.StatusOK, gin.H{"message": "Verification email sent"})
	case errors.Is(err, errNoDeliverableEmail):
		c.JSON(http.StatusBadRequest, gin.H{"error": "Account has no email address that can receive mail"})
	case errors.Is(err, mailController.ErrVerificationNotConfigured):
		slog.ErrorContext(c.Request.Context(), "request verification email: not configured", "error", err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Verification email is not configured"})
	default:
		slog.ErrorContext(c.Request.Context(), "request verification email: send failed", "error", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "Failed to send verification email"})
	}
}

// verifyRedirectBase reads the fixed frontend page. It is never taken from the
// request, so the endpoint cannot be used as an open redirect.
func verifyRedirectBase() (*url.URL, error) {
	raw, err := config.GetVariableAsString("FRONTEND_VERIFY_REDIRECT")
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("FRONTEND_VERIFY_REDIRECT is not an http(s) URL")
	}
	return u, nil
}

// redirectVerifyResult sends the browser back to the frontend; an empty
// failReason means success.
func redirectVerifyResult(c *gin.Context, base *url.URL, failReason string) {
	u := *base
	q := u.Query()
	if failReason == "" {
		q.Set("verified", "success")
	} else {
		q.Set("verified", "failed")
		q.Set("reason", failReason)
	}
	u.RawQuery = q.Encode()
	c.Redirect(http.StatusFound, u.String())
}

// hasDeliverableEmail is false for the placeholder addresses we invent when a
// provider hides the user's email (they end in the reserved ".local").
func hasDeliverableEmail(email string) bool {
	return email != "" && !strings.HasSuffix(strings.ToLower(email), ".local")
}

// sendVerificationBestEffort is for flows (register, first OAuth login) that
// must succeed even if the mail does not: the user can ask again later.
// It reports whether an email was handed to the mail service.
func sendVerificationBestEffort(ctx context.Context, sender VerificationSender, user models.User) bool {
	if sender == nil || !hasDeliverableEmail(user.Email) {
		return false
	}
	if err := sender.SendVerification(ctx, user); err != nil {
		slog.WarnContext(ctx, "verification email not sent", "error", err, "user_id", user.ID)
		return false
	}
	return true
}
