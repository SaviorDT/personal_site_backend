package routers

import (
	"log"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"personal_site/config"
	mailController "personal_site/controllers/mail"
)

// TEMPORARY debug output of received webhooks; see controllers/mail/inbound_dump.go.
const inboundDumpPath = "/app/backend/mail.txt"

type mailRouter struct{}

func (mailRouter) RegisterRoutes(r *gin.RouterGroup, _ *gorm.DB) {
	secret, err := config.GetVariableAsString("RESEND_WEBHOOK_SECRET")
	if err != nil {
		// Mail is optional: keep the site up, but the endpoint answers 503.
		log.Printf("mail: RESEND_WEBHOOK_SECRET is not set; /mail/webhook/resend is disabled")
	}

	webhook := mailController.NewWebhookController(
		mailController.NewResendWebhookVerifier(secret),
		mailController.NewFileDumpInboundHandler(inboundDumpPath),
	)
	r.POST("/webhook/resend", webhook.HandleResend)
}
