package mail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/mail"
	"net/url"
	"strings"

	"github.com/resend/resend-go/v4"
)

var errForwardNotConfigured = errors.New("mail forwarding is not configured (MAIL_FORWARD_FROM / MAIL_FORWARD_TO)")

// forwarder notifies one fixed recipient of every Inbound Email. It sends a
// short notice, never the original body or attachments: those can carry
// phishing links or malware, and the owner reads the mail in Resend instead.
type forwarder struct {
	client MailClient
	from   string // verified sender address; Resend cannot send as the original sender
	to     string
	// viewURLTemplate builds the Inbox Link; "{id}" is replaced by the email id.
	viewURLTemplate string
}

// NewForwarder returns the InboundEmailHandler that notifies `to` of each
// Inbound Email, sent from `from`. An empty viewURLTemplate omits the Inbox Link.
func NewForwarder(client MailClient, from, to, viewURLTemplate string) InboundEmailHandler {
	return &forwarder{client: client, from: from, to: to, viewURLTemplate: viewURLTemplate}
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

	subject := singleLine(email.Subject)
	text, htmlBody := forwardBodies(email, subject, f.inboxLink(data.EmailID))
	req := &resend.SendEmailRequest{
		From:    f.from,
		To:      []string{f.to},
		Subject: subject,
		Text:    text,
		Html:    htmlBody,
	}

	// email_id as idempotency key: a webhook retry never forwards twice.
	if err := f.client.SendEmail(ctx, req, "forward-"+data.EmailID); err != nil {
		return fmt.Errorf("send forward: %w", err)
	}
	slog.InfoContext(ctx, "inbound email forwarded", "event", "mail.forwarded", "email_id", data.EmailID)
	return nil
}

// inboxLink returns the Inbox Link, or "" when no template is configured.
// The id comes from the webhook payload, so it is path-escaped.
func (f *forwarder) inboxLink(emailID string) string {
	if f.viewURLTemplate == "" {
		return ""
	}
	return strings.ReplaceAll(f.viewURLTemplate, "{id}", url.PathEscape(emailID))
}

// forwardBodies builds the notice. Header values come from the outside world:
// they are escaped in HTML and stripped of line breaks in text.
func forwardBodies(email *resend.ReceivedEmail, subject, link string) (text, htmlBody string) {
	fields := [][2]string{
		{"From", singleLine(email.From)},
		{"To", singleLine(strings.Join(email.To, ", "))},
		{"Subject", subject},
	}
	if n := len(email.Attachments); n > 0 {
		fields = append(fields, [2]string{"Attachments", fmt.Sprintf("%d", n)})
	}

	var t, h strings.Builder
	for _, f := range fields {
		t.WriteString(f[0] + ": " + f[1] + "\n")
		h.WriteString("<div><b>" + f[0] + ":</b> " + html.EscapeString(f[1]) + "</div>")
	}
	if link != "" {
		t.WriteString("\n" + link + "\n")
		escaped := html.EscapeString(link)
		h.WriteString(`<p><a href="` + escaped + `">` + escaped + `</a></p>`)
	}
	return t.String(), h.String()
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
