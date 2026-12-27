package mail

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

// Resend delivers every webhook event through the same signed envelope, so one
// endpoint verifies once and dispatches on `type`. Adding a new event (e.g.
// email.bounced) means registering one more entry in the dispatch table.
const eventTypeEmailReceived = "email.received"

// WebhookEvent is the common envelope of a verified Resend webhook delivery.
type WebhookEvent struct {
	Type      string          `json:"type"`
	CreatedAt string          `json:"created_at"`
	Data      json.RawMessage `json:"data"`
	// Raw is the verified request body, kept for handlers that need it as-is.
	Raw []byte `json:"-"`
}

// InboundEmailHandler processes an Inbound Email notification (email.received).
type InboundEmailHandler interface {
	Handle(ctx context.Context, event WebhookEvent) error
}

type eventHandler func(ctx context.Context, event WebhookEvent) error

// WebhookController receives Resend webhooks: verify signature, then dispatch.
type WebhookController struct {
	verifier WebhookVerifier
	handlers map[string]eventHandler
}

func NewWebhookController(verifier WebhookVerifier, inbound InboundEmailHandler) *WebhookController {
	return &WebhookController{
		verifier: verifier,
		handlers: map[string]eventHandler{
			eventTypeEmailReceived: inbound.Handle,
		},
	}
}

// HandleResend serves POST /mail/webhook/resend. It is authenticated by the
// Svix signature instead of JWT, because Resend cannot send a JWT.
//
// Body size and rate limits are deliberately deferred: nothing enforces them yet,
// neither here nor in the Caddy reverse proxy.
func (w *WebhookController) HandleResend(c *gin.Context) {
	// The signature covers the exact bytes sent, so read the raw body and
	// only parse it after verification.
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	err = w.verifier.Verify(body, WebhookHeaders{
		ID:        c.GetHeader("svix-id"),
		Timestamp: c.GetHeader("svix-timestamp"),
		Signature: c.GetHeader("svix-signature"),
	})
	if errors.Is(err, ErrSecretNotConfigured) {
		// Fail closed: never accept unverified requests.
		slog.ErrorContext(c.Request.Context(), "mail webhook: signing secret is not configured", "error", err)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "webhook not available"})
		return
	}
	if err != nil {
		// Do not tell the caller why verification failed.
		slog.WarnContext(c.Request.Context(), "mail webhook: invalid signature",
			"event", "mail.webhook_rejected", "error", err)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid signature"})
		return
	}

	var event WebhookEvent
	if err := json.Unmarshal(body, &event); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid payload"})
		return
	}
	event.Raw = body

	handler, ok := w.handlers[event.Type]
	if !ok {
		// Acknowledge unsupported events so Resend does not keep retrying them.
		c.JSON(http.StatusOK, gin.H{"message": "ignored"})
		return
	}

	if err := handler(c.Request.Context(), event); err != nil {
		// Log the cause server-side only (never the body: it holds personal data).
		slog.ErrorContext(c.Request.Context(), "mail webhook: handle event failed", "error", err, "webhook_type", event.Type)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "ok"})
}
