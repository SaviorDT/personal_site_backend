package main

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"

	"personal_site/config"
	"personal_site/controllers/storage"
	"personal_site/database"
	"personal_site/logging"
	"personal_site/middlewares"
	"personal_site/routers"
	"personal_site/tasks"
)

const (
	listenAddress      = ":80"
	databaseRetryDelay = 30 * time.Second
)

func main() {
	// Log settings live in .env, so log with the defaults until it is loaded.
	logging.Setup(os.Stdout, os.Stderr, "", "")

	// load env
	err := config.Init()
	if err != nil {
		fatal("startup: cannot load configuration", err)
	}
	logFormat, _ := config.GetVariableAsString("LOG_FORMAT")
	logLevel, _ := config.GetVariableAsString("LOG_LEVEL")
	logging.Setup(os.Stdout, os.Stderr, logFormat, logLevel)

	// connect database
	db, err := database.InitDB()
	if err != nil {
		slog.Warn("startup: database not ready, retrying", "error", err, "retry_in", databaseRetryDelay.String())
		time.Sleep(databaseRetryDelay)
		db, err = database.InitDB()
		if err != nil {
			fatal("startup: cannot connect to database", err)
		}
	}

	startSetup()

	// CORS 配置
	allowedOrigins, _ := config.GetVariableAsString("CORS_ALLOWED_ORIGINS")

	corsConfig := cors.Config{
		AllowMethods: []string{
			"GET",
			"POST",
			"PUT",
			"PATCH",
			"DELETE",
			"HEAD",
			"OPTIONS",
		},
		AllowHeaders: []string{
			"Origin",
			"Content-Length",
			"Content-Type",
			"Authorization",
			"Accept",
			"X-Requested-With",
			"Cache-Control",
		},
		ExposeHeaders: []string{
			"Content-Length",
			"Content-Type",
			middlewares.RequestIDHeader,
		},
		AllowCredentials: true,
		MaxAge:           30 * 24 * time.Hour,
	}

	if allowedOrigins != "" {
		corsConfig.AllowOrigins = strings.Split(allowedOrigins, ",")
	}

	r := gin.New()
	r.Use(middlewares.RequestLogger(), middlewares.Recovery())
	r.Use(cors.New(corsConfig))    // cors
	routers.RegisterRouters(r, db) // endpoints

	slog.Info("startup: server listening", "address", listenAddress)
	if err := r.Run(listenAddress); err != nil {
		fatal("server stopped", err)
	}
}

func fatal(msg string, err error) {
	slog.Error(msg, "error", err)
	os.Exit(1)
}

func startSetup() {
	// set timezone, before any goroutine reads time.Local
	if timezone, err := config.GetVariableAsString("TIMEZONE"); err == nil {
		loc, err := time.LoadLocation(timezone)
		if err != nil {
			fatal("startup: invalid TIMEZONE", err)
		}
		time.Local = loc
	}

	gin.DebugPrintFunc = func(format string, values ...any) {
		slog.Debug("gin: " + strings.TrimSpace(fmt.Sprintf(format, values...)))
	}

	// gin debug mode
	ginmode, err := config.GetVariableAsString("GIN_MODE")
	if err != nil {
		gin.SetMode(gin.DebugMode)
	} else if ginmode == "debug" {
		gin.SetMode(gin.DebugMode)
	} else {
		gin.SetMode(gin.ReleaseMode)
	}

	// 清理重啟前殘留的上傳（須在 router 接受請求前執行）
	if err := storage.CleanupOrphanedUploads(); err != nil {
		slog.Error("startup: clean up orphaned uploads failed", "error", err)
	}
	tasks.ClearExpiredUploads()
}
