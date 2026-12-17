package api

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/resend/resend-go/v4"
	"github.com/stretchr/testify/assert"

	mailController "personal_site/controllers/mail"
)

const (
	forwardFrom = "forward@example.com"
	forwardTo   = "me@gmail.example"
	viewURL     = "https://resend.example/emails/{id}"
)

// fakeMailClient stands in for Resend: nothing is fetched or sent for real.
type fakeMailClient struct {
	email   *resend.ReceivedEmail
	getErr  error
	sendErr error

	sent []*resend.SendEmailRequest
	keys []string
	gets int
}

func (f *fakeMailClient) GetReceivedEmail(_ context.Context, _ string) (*resend.ReceivedEmail, error) {
	f.gets++
	return f.email, f.getErr
}

func (f *fakeMailClient) SendEmail(_ context.Context, req *resend.SendEmailRequest, key string) error {
	f.sent = append(f.sent, req)
	f.keys = append(f.keys, key)
	return f.sendErr
}

func receivedEvent(from string) mailController.WebhookEvent {
	return mailController.WebhookEvent{
		Type: "email.received",
		Data: []byte(`{"email_id":"em_1","from":"` + from + `"}`),
	}
}

func sampleEmail() *resend.ReceivedEmail {
	return &resend.ReceivedEmail{
		Id:        "em_1",
		From:      "Alice <alice@sender.example>",
		To:        []string{"admin@example.com"},
		Subject:   "hello",
		Html:      "<p>hi</p>",
		Text:      "hi",
		CreatedAt: "2026-11-08 14:56:13",
	}
}

func TestMailForwarder(t *testing.T) {
	t.Run("sends a notice with sender, recipients, subject and inbox link", func(t *testing.T) {
		client := &fakeMailClient{email: sampleEmail()}
		err := mailController.NewForwarder(client, forwardFrom, forwardTo, viewURL).Handle(context.Background(), receivedEvent("alice@sender.example"))

		assert.NoError(t, err)
		if assert.Len(t, client.sent, 1) {
			req := client.sent[0]
			assert.Equal(t, forwardFrom, req.From)
			assert.Equal(t, []string{forwardTo}, req.To)
			assert.Equal(t, "hello", req.Subject)
			assert.Empty(t, req.ReplyTo)
			assert.Empty(t, req.Attachments)
			assert.Contains(t, req.Text, "From: Alice <alice@sender.example>")
			assert.Contains(t, req.Text, "To: admin@example.com")
			assert.Contains(t, req.Text, "https://resend.example/emails/em_1")
			assert.Contains(t, req.Html, `<a href="https://resend.example/emails/em_1">`)
			assert.Equal(t, "forward-em_1", client.keys[0])
		}
	})

	t.Run("never forwards the original body or attachments", func(t *testing.T) {
		email := sampleEmail()
		email.Attachments = []resend.ReceivedAttachment{{Id: "att_1"}, {Id: "att_2"}}
		client := &fakeMailClient{email: email}
		assert.NoError(t, mailController.NewForwarder(client, forwardFrom, forwardTo, viewURL).Handle(context.Background(), receivedEvent("alice@sender.example")))

		req := client.sent[0]
		assert.NotContains(t, req.Html, "<p>hi</p>")
		assert.NotContains(t, req.Text, "hi\n")
		assert.Empty(t, req.Attachments)
		assert.Contains(t, req.Text, "Attachments: 2")
	})

	t.Run("omits the inbox link when no template is configured", func(t *testing.T) {
		client := &fakeMailClient{email: sampleEmail()}
		assert.NoError(t, mailController.NewForwarder(client, forwardFrom, forwardTo, "").Handle(context.Background(), receivedEvent("alice@sender.example")))

		assert.NotContains(t, client.sent[0].Text, "http")
		assert.NotContains(t, client.sent[0].Html, "<a ")
	})

	t.Run("path-escapes the email id in the inbox link", func(t *testing.T) {
		client := &fakeMailClient{email: sampleEmail()}
		event := mailController.WebhookEvent{Type: "email.received", Data: []byte(`{"email_id":"a/../b?x=1","from":"a@b.example"}`)}
		assert.NoError(t, mailController.NewForwarder(client, forwardFrom, forwardTo, viewURL).Handle(context.Background(), event))

		assert.Contains(t, client.sent[0].Text, "https://resend.example/emails/a%2F..%2Fb%3Fx=1")
	})

	t.Run("escapes outside data in html and strips line breaks", func(t *testing.T) {
		email := sampleEmail()
		email.From = `<script>x</script> <a@b.example>`
		email.Subject = "hi\r\nBcc: evil@x.example"
		client := &fakeMailClient{email: email}
		assert.NoError(t, mailController.NewForwarder(client, forwardFrom, forwardTo, viewURL).Handle(context.Background(), receivedEvent("a@b.example")))

		req := client.sent[0]
		assert.NotContains(t, req.Html, "<script>")
		assert.NotContains(t, req.Subject, "\n")
		assert.NotContains(t, req.Subject, "\r")
		assert.NotContains(t, req.Text, "\r")
		assert.NotContains(t, req.Text, "\nBcc:")
	})

	t.Run("mail from our own forward address is ignored (loop guard)", func(t *testing.T) {
		client := &fakeMailClient{email: sampleEmail()}
		err := mailController.NewForwarder(client, forwardFrom, forwardTo, viewURL).Handle(context.Background(), receivedEvent("Forwarder <FORWARD@example.com>"))

		assert.NoError(t, err)
		assert.Zero(t, client.gets)
		assert.Empty(t, client.sent)
	})

	t.Run("errors are returned so Resend retries", func(t *testing.T) {
		fetchFail := &fakeMailClient{getErr: errors.New("boom")}
		assert.Error(t, mailController.NewForwarder(fetchFail, forwardFrom, forwardTo, viewURL).Handle(context.Background(), receivedEvent("alice@sender.example")))

		sendFail := &fakeMailClient{email: sampleEmail(), sendErr: errors.New("boom")}
		assert.Error(t, mailController.NewForwarder(sendFail, forwardFrom, forwardTo, viewURL).Handle(context.Background(), receivedEvent("alice@sender.example")))
	})

	t.Run("missing email_id is an error", func(t *testing.T) {
		client := &fakeMailClient{email: sampleEmail()}
		err := mailController.NewForwarder(client, forwardFrom, forwardTo, viewURL).Handle(context.Background(),
			mailController.WebhookEvent{Type: "email.received", Data: []byte(`{}`)})

		assert.Error(t, err)
		assert.Empty(t, client.sent)
	})

	t.Run("not configured is an error", func(t *testing.T) {
		client := &fakeMailClient{email: sampleEmail()}
		assert.Error(t, mailController.NewForwarder(client, "", forwardTo, viewURL).Handle(context.Background(), receivedEvent("alice@sender.example")))
		assert.Error(t, mailController.NewForwarder(client, forwardFrom, "", viewURL).Handle(context.Background(), receivedEvent("alice@sender.example")))
		assert.Empty(t, client.sent)
	})

	t.Run("signed webhook end to end forwards once", func(t *testing.T) {
		client := &fakeMailClient{email: sampleEmail()}
		engine := newWebhookEngine(webhookTestSecret, mailController.NewForwarder(client, forwardFrom, forwardTo, viewURL))
		body := `{"type":"email.received","data":{"email_id":"em_1","from":"alice@sender.example"}}`

		w := postWebhook(engine, body, signedHeaders(body, time.Now()))

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Len(t, client.sent, 1)
	})
}
