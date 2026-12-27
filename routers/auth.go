package routers

import (
	"log/slog"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"personal_site/apipaths"
	"personal_site/config"
	authController "personal_site/controllers/auth"
	mailController "personal_site/controllers/mail"
	"personal_site/middlewares"
)

type authRouter struct {
	// mailClient sends Verification Emails; tests pass a fake.
	mailClient mailController.MailClient
}

func (a authRouter) RegisterRoutes(r *gin.RouterGroup, db *gorm.DB) {
	// VERIFY_FROM is optional: without it, accounts still work but no
	// Verification Email is sent (verify-request answers 503).
	verifyFrom, err := config.GetVariableAsString("VERIFY_FROM")
	if err != nil {
		slog.Warn("auth: VERIFY_FROM not set; verification emails will not be sent")
	}
	verification := authController.NewVerificationController(
		db, mailController.NewVerificationMailer(a.mailClient, verifyFrom))

	r.POST("/register", func(c *gin.Context) {
		authController.Register(c, db, verification)
	})

	r.GET(apipaths.VerifyRel, verification.Verify)
	r.GET(apipaths.VerifyRequestRel, middlewares.AuthRequired(), verification.Request)

	r.POST("/login", func(c *gin.Context) {
		authController.Login(c, db)
	})

	r.POST("/logout", func(c *gin.Context) {
		authController.Logout(c)
	})

	r.POST("/change-password", middlewares.AuthRequired(), func(c *gin.Context) {
		authController.ChangePassword(c, db)
	})

	// GitHub OAuth
	r.GET(apipaths.GitHubLoginRel, func(c *gin.Context) {
		authController.GitHubLoginStart(c)
	})
	r.GET(apipaths.GitHubCallbackRel, func(c *gin.Context) {
		authController.GitHubLoginCallback(c, db, verification)
	})

	// Google OAuth
	r.GET(apipaths.GoogleLoginRel, func(c *gin.Context) {
		authController.GoogleLoginStart(c)
	})
	r.GET(apipaths.GoogleCallbackRel, func(c *gin.Context) {
		authController.GoogleLoginCallback(c, db, verification)
	})
}
