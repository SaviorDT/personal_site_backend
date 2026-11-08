package mail

import (
	"errors"

	"github.com/resend/resend-go/v4"
)

// ErrSecretNotConfigured means the signing secret is missing, so no request can be verified.
var ErrSecretNotConfigured = errors.New("webhook signing secret not configured")

// WebhookHeaders are the Svix headers that carry the signature.
type WebhookHeaders struct {
	ID        string
	Timestamp string
	Signature string
}

// WebhookVerifier checks that a webhook body really came from the provider.
// It is an interface so the provider library can be swapped or faked.
type WebhookVerifier interface {
	Verify(payload []byte, headers WebhookHeaders) error
}

type resendWebhookVerifier struct {
	secret   string
	webhooks resend.WebhooksSvc
}

// NewResendWebhookVerifier verifies with resend-go (Svix HMAC-SHA256, 5 minute
// timestamp tolerance). Verification is local; no network call is made.
func NewResendWebhookVerifier(secret string) WebhookVerifier {
	return &resendWebhookVerifier{secret: secret, webhooks: resend.NewClient("").Webhooks}
}

func (v *resendWebhookVerifier) Verify(payload []byte, headers WebhookHeaders) error {
	if v.secret == "" {
		return ErrSecretNotConfigured
	}
	return v.webhooks.Verify(&resend.VerifyWebhookOptions{
		Payload: string(payload),
		Headers: resend.WebhookHeaders{
			Id:        headers.ID,
			Timestamp: headers.Timestamp,
			Signature: headers.Signature,
		},
		WebhookSecret: v.secret,
	})
}
