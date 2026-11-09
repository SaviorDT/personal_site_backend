package api

import (
	"personal_site/database"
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

	var err error
	db, err = database.InitDB()
	if err != nil {
		panic(err)
	}

	router = gin.Default()
	mailFake = &fakeMailClient{}
	routers.RegisterRoutersWithMailClient(router, db, mailFake)
}
