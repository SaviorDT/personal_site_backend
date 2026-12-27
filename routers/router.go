package routers

import (
	"log/slog"

	"personal_site/config"
	"personal_site/controllers"
	mailController "personal_site/controllers/mail"
	"personal_site/middlewares"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Router interface {
	RegisterRoutes(r *gin.RouterGroup, db *gorm.DB)
}

// RegisterRouters wires every route with the real Resend client.
func RegisterRouters(r *gin.Engine, db *gorm.DB) {
	// Mail is optional: a missing key must not stop the site, but we say so at
	// startup. Without it, sending and forwarding fail at request time.
	apiKey, err := config.GetVariableAsString("RESEND_API_KEY")
	if err != nil {
		slog.Warn("mail: RESEND_API_KEY not set; sending and forwarding emails will not work")
	}
	RegisterRoutersWithMailClient(r, db, mailController.NewResendMailClient(apiKey))
}

// RegisterRoutersWithMailClient is RegisterRouters with the mail client given,
// so tests can send through a fake and never reach Resend. Every router that
// needs mail shares this one client.
func RegisterRoutersWithMailClient(r *gin.Engine, db *gorm.DB, mailClient mailController.MailClient) {
	apiPathPrefix, _ := config.GetVariableAsString("API_PATH_PREFIX")
	mainRouter := r.Group(apiPathPrefix)

	var authRouterVal Router = authRouter{mailClient: mailClient}
	authRouterVal.RegisterRoutes(mainRouter.Group("/auth"), db)

	var storageRouterVal Router = storageRouter{}
	storageRouterVal.RegisterRoutes(mainRouter.Group("/storage"), db)

	var battleCatRouterVal Router = battleCatRouter{}
	battleCatRouterVal.RegisterRoutes(mainRouter.Group("/battle-cat"), db)

	var reurlRouterVal Router = reurlRouter{}
	reurlRouterVal.RegisterRoutes(mainRouter.Group("/reurl"), db)

	var mailRouterVal Router = mailRouter{mailClient: mailClient}
	mailRouterVal.RegisterRoutes(mainRouter.Group("/mail"), db)

	mainRouter.GET("/get-yt-data-api-token", middlewares.AuthOptional(), func(c *gin.Context) {
		controllers.GetYTDataAPIToken(c, db)
	})
}
