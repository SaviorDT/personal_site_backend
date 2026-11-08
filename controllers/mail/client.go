package mail

import (
	"context"

	"github.com/resend/resend-go/v4"
)

// MailClient is the part of Resend this package uses. It exists so tests can
// fake it: tests must never call the real Resend or send real mail.
type MailClient interface {
	GetReceivedEmail(ctx context.Context, emailID string) (*resend.ReceivedEmail, error)
	GetReceivedAttachment(ctx context.Context, emailID, attachmentID string) (*resend.EmailAttachment, error)
	// SendEmail sends at most once per idempotencyKey, so retries are safe.
	SendEmail(ctx context.Context, req *resend.SendEmailRequest, idempotencyKey string) error
}

type resendMailClient struct {
	client *resend.Client
}

func NewResendMailClient(apiKey string) MailClient {
	return &resendMailClient{client: resend.NewClient(apiKey)}
}

func (c *resendMailClient) GetReceivedEmail(ctx context.Context, emailID string) (*resend.ReceivedEmail, error) {
	return c.client.Emails.Receiving.GetWithContext(ctx, emailID)
}

func (c *resendMailClient) GetReceivedAttachment(ctx context.Context, emailID, attachmentID string) (*resend.EmailAttachment, error) {
	return c.client.Emails.Receiving.GetAttachmentWithContext(ctx, emailID, attachmentID)
}

func (c *resendMailClient) SendEmail(ctx context.Context, req *resend.SendEmailRequest, idempotencyKey string) error {
	_, err := c.client.Emails.SendWithOptions(ctx, req, &resend.SendEmailOptions{IdempotencyKey: idempotencyKey})
	return err
}
