package api

import (
	"personal_site/database"
	"personal_site/middlewares"
	"personal_site/routers"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var router *gin.Engine
var db *gorm.DB

// mailFake receives every email the app tries to send: tests never reach Resend.
var mailFake *fakeMailClient

const (
	testVerifyFrom     = "verify@example.com"
	testFrontendVerify = "https://frontend.example/verified"
	testOAuthOrigin    = "https://frontend.example"
)

func setup(t *testing.T) {
	t.Setenv("DATABASE_DSN", ":memory:")
	t.Setenv("JWT_SECRET_KEY", "testsecretkey")
	t.Setenv("DEFAULT_TOKEN_EXPIRATION", "12h")
	t.Setenv("YT_DATA_API_TOKEN", "YT_DATA_API_TOKEN")
	t.Setenv("PUBLIC_BASE_URL", "https://backend.example")
	t.Setenv("VERIFY_FROM", testVerifyFrom)
	t.Setenv("VERIFY_TOKEN_EXPIRATION", "1h")
	t.Setenv("FRONTEND_VERIFY_REDIRECT", testFrontendVerify)
	t.Setenv("OAUTH_REDIRECT_ALLOWED_ORIGINS", testOAuthOrigin)
	t.Setenv("GITHUB_CLIENT_ID", "test-id")
	t.Setenv("GITHUB_CLIENT_SECRET", "test-secret")
	t.Setenv("GOOGLE_CLIENT_ID", "test-id")
	t.Setenv("GOOGLE_CLIENT_SECRET", "test-secret")

	var err error
	db, err = database.InitDB()
	if err != nil {
		panic(err)
	}

	router = gin.New()
	router.Use(middlewares.RequestLogger(), middlewares.Recovery())
	mailFake = &fakeMailClient{}
	routers.RegisterRoutersWithMailClient(router, db, mailFake)
}
