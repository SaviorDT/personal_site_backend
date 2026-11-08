package mail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/mail"
	"strings"

	"github.com/resend/resend-go/v4"
)

var errForwardNotConfigured = errors.New("mail forwarding is not configured (MAIL_FORWARD_FROM / MAIL_FORWARD_TO)")

// forwarder forwards every Inbound Email to one fixed recipient.
type forwarder struct {
	client MailClient
	from   string // verified sender address; Resend cannot send as the original sender
	to     string
}

// NewForwarder returns the InboundEmailHandler that forwards each Inbound Email
// to `to`, sent from `from`. The original sender goes into Reply-To.
func NewForwarder(client MailClient, from, to string) InboundEmailHandler {
	return &forwarder{client: client, from: from, to: to}
}

func (f *forwarder) Handle(ctx context.Context, event WebhookEvent) error {
	if f.from == "" || f.to == "" {
		return errForwardNotConfigured
	}

	var data struct {
		EmailID string `json:"email_id"`
		From    string `json:"from"`
	}
	if err := json.Unmarshal(event.Data, &data); err != nil || data.EmailID == "" {
		return errors.New("email.received event has no email_id")
	}

	// A forward sent back to this domain would arrive from our own address and
	// loop forever, so ignore mail that we sent ourselves.
	if sameAddress(data.From, f.from) {
		return nil
	}

	email, err := f.client.GetReceivedEmail(ctx, data.EmailID)
	if err != nil {
		return fmt.Errorf("fetch received email: %w", err)
	}

	// Attachments are passed by download URL, so Resend fetches them itself.
	var attachments []*resend.Attachment
	for _, a := range email.Attachments {
		att, err := f.client.GetReceivedAttachment(ctx, data.EmailID, a.Id)
		if err != nil {
			return fmt.Errorf("fetch attachment: %w", err)
		}
		attachments = append(attachments, &resend.Attachment{
			Path:        att.DownloadUrl,
			Filename:    att.Filename,
			ContentType: att.ContentType,
			ContentId:   att.ContentId,
		})
	}

	req := &resend.SendEmailRequest{
		From:        f.from,
		To:          []string{f.to},
		Subject:     singleLine(email.Subject),
		ReplyTo:     singleLine(replyToOf(email)),
		Attachments: attachments,
	}
	req.Text, req.Html = forwardBodies(email)

	// email_id as idempotency key: a webhook retry never forwards twice.
	if err := f.client.SendEmail(ctx, req, "forward-"+data.EmailID); err != nil {
		return fmt.Errorf("send forward: %w", err)
	}
	return nil
}

func replyToOf(email *resend.ReceivedEmail) string {
	if len(email.ReplyTo) > 0 && email.ReplyTo[0] != "" {
		return email.ReplyTo[0]
	}
	return email.From
}

// forwardBodies prepends the original sender info (which a forward would
// otherwise lose) to the original text/html bodies.
func forwardBodies(email *resend.ReceivedEmail) (text, htmlBody string) {
	fields := [][2]string{
		{"From", email.From},
		{"To", strings.Join(email.To, ", ")},
	}
	if len(email.Cc) > 0 {
		fields = append(fields, [2]string{"Cc", strings.Join(email.Cc, ", ")})
	}
	fields = append(fields, [2]string{"Date", email.CreatedAt})

	var t, h strings.Builder
	h.WriteString(`<div style="border-bottom:1px solid #ccc;margin-bottom:12px;padding-bottom:8px;color:#555">`)
	t.WriteString("---------- Forwarded message ----------\n")
	for _, f := range fields {
		t.WriteString(f[0] + ": " + f[1] + "\n")
		// Header values come from the outside world: escape them in HTML.
		h.WriteString("<div><b>" + f[0] + ":</b> " + html.EscapeString(f[1]) + "</div>")
	}
	t.WriteString("\n")
	h.WriteString("</div>")

	if email.Html != "" {
		htmlBody = h.String() + email.Html
	}
	if email.Text != "" || email.Html == "" {
		text = t.String() + email.Text
	}
	return text, htmlBody
}

// sameAddress compares two addresses, tolerating `Name <addr>` form and case.
func sameAddress(a, b string) bool {
	return strings.EqualFold(bareAddress(a), bareAddress(b))
}

func bareAddress(s string) string {
	if parsed, err := mail.ParseAddress(s); err == nil {
		return parsed.Address
	}
	return strings.TrimSpace(s)
}

// singleLine strips line breaks so outside data cannot inject mail headers.
func singleLine(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}
