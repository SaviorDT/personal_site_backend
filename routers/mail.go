package routers

import (
	"log/slog"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"personal_site/config"
	mailController "personal_site/controllers/mail"
)

type mailRouter struct {
	// mailClient fetches and sends mail for forwarding; tests pass a fake.
	mailClient mailController.MailClient
}

func (m mailRouter) RegisterRoutes(r *gin.RouterGroup, _ *gorm.DB) {
	// Mail is optional: a missing setting must not stop the site, but we say so
	// at startup. Without the webhook secret the endpoint answers 503; without
	// the forward addresses, forwarding fails with 500 so Resend retries later.
	// RESEND_API_KEY is checked where the client is built (RegisterRouters).
	var missing []string
	get := func(name string) string {
		value, err := config.GetVariableAsString(name)
		if err != nil {
			missing = append(missing, name)
		}
		return value
	}
	secret := get("RESEND_WEBHOOK_SECRET")
	forwardFrom := get("MAIL_FORWARD_FROM")
	forwardTo := get("MAIL_FORWARD_TO")
	// Optional: without it the notice simply has no Inbox Link.
	viewURLTemplate, err := config.GetVariableAsString("MAIL_VIEW_URL_TEMPLATE")
	if err != nil {
		slog.Warn("mail: MAIL_VIEW_URL_TEMPLATE not set; forward notices will have no link")
	}
	if len(missing) > 0 {
		slog.Warn("mail: settings not set; mail webhook/forwarding will not work properly", "missing", missing)
	}

	webhook := mailController.NewWebhookController(
		mailController.NewResendWebhookVerifier(secret),
		mailController.NewForwarder(m.mailClient, forwardFrom, forwardTo, viewURLTemplate),
	)
	r.POST("/webhook/resend", webhook.HandleResend)
}
