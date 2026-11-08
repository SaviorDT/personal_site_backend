package routers

import (
	"log"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"personal_site/config"
	mailController "personal_site/controllers/mail"
)

type mailRouter struct{}

func (mailRouter) RegisterRoutes(r *gin.RouterGroup, _ *gorm.DB) {
	// Mail is optional: a missing setting must not stop the site, but we say so
	// at startup. Without the webhook secret the endpoint answers 503; without
	// the others, forwarding fails with 500 so Resend retries later.
	var missing []string
	get := func(name string) string {
		value, err := config.GetVariableAsString(name)
		if err != nil {
			missing = append(missing, name)
		}
		return value
	}
	secret := get("RESEND_WEBHOOK_SECRET")
	apiKey := get("RESEND_API_KEY")
	forwardFrom := get("MAIL_FORWARD_FROM")
	forwardTo := get("MAIL_FORWARD_TO")
	if len(missing) > 0 {
		log.Printf("mail: not set: %v; mail webhook/forwarding will not work properly", missing)
	}

	webhook := mailController.NewWebhookController(
		mailController.NewResendWebhookVerifier(secret),
		mailController.NewForwarder(mailController.NewResendMailClient(apiKey), forwardFrom, forwardTo),
	)
	r.POST("/webhook/resend", webhook.HandleResend)
}
