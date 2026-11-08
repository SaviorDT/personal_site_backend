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
)

// fakeMailClient stands in for Resend: nothing is fetched or sent for real.
type fakeMailClient struct {
	email       *resend.ReceivedEmail
	attachments map[string]*resend.EmailAttachment
	getErr      error
	sendErr     error

	sent []*resend.SendEmailRequest
	keys []string
	gets int
}

func (f *fakeMailClient) GetReceivedEmail(_ context.Context, _ string) (*resend.ReceivedEmail, error) {
	f.gets++
	return f.email, f.getErr
}

func (f *fakeMailClient) GetReceivedAttachment(_ context.Context, _, id string) (*resend.EmailAttachment, error) {
	return f.attachments[id], nil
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
	t.Run("forwards to fixed recipient with reply-to and idempotency key", func(t *testing.T) {
		client := &fakeMailClient{email: sampleEmail()}
		err := mailController.NewForwarder(client, forwardFrom, forwardTo).Handle(context.Background(), receivedEvent("alice@sender.example"))

		assert.NoError(t, err)
		if assert.Len(t, client.sent, 1) {
			req := client.sent[0]
			assert.Equal(t, forwardFrom, req.From)
			assert.Equal(t, []string{forwardTo}, req.To)
			assert.Equal(t, "Alice <alice@sender.example>", req.ReplyTo)
			assert.Equal(t, "hello", req.Subject)
			assert.Contains(t, req.Html, "<p>hi</p>")
			assert.Contains(t, req.Html, "alice@sender.example")
			assert.Contains(t, req.Text, "hi")
			assert.Equal(t, "forward-em_1", client.keys[0])
		}
	})

	t.Run("uses the original Reply-To when present", func(t *testing.T) {
		email := sampleEmail()
		email.ReplyTo = []string{"support@sender.example"}
		client := &fakeMailClient{email: email}
		assert.NoError(t, mailController.NewForwarder(client, forwardFrom, forwardTo).Handle(context.Background(), receivedEvent("alice@sender.example")))

		assert.Equal(t, "support@sender.example", client.sent[0].ReplyTo)
	})

	t.Run("passes attachments by download URL", func(t *testing.T) {
		email := sampleEmail()
		email.Attachments = []resend.ReceivedAttachment{{Id: "att_1"}}
		client := &fakeMailClient{email: email, attachments: map[string]*resend.EmailAttachment{
			"att_1": {Id: "att_1", Filename: "a.pdf", ContentType: "application/pdf", DownloadUrl: "https://files.example/a.pdf"},
		}}
		assert.NoError(t, mailController.NewForwarder(client, forwardFrom, forwardTo).Handle(context.Background(), receivedEvent("alice@sender.example")))

		if assert.Len(t, client.sent[0].Attachments, 1) {
			att := client.sent[0].Attachments[0]
			assert.Equal(t, "https://files.example/a.pdf", att.Path)
			assert.Equal(t, "a.pdf", att.Filename)
		}
	})

	t.Run("escapes outside data in the html header and strips line breaks", func(t *testing.T) {
		email := sampleEmail()
		email.From = `<script>x</script> <a@b.example>`
		email.Subject = "hi\r\nBcc: evil@x.example"
		client := &fakeMailClient{email: email}
		assert.NoError(t, mailController.NewForwarder(client, forwardFrom, forwardTo).Handle(context.Background(), receivedEvent("a@b.example")))

		req := client.sent[0]
		assert.NotContains(t, req.Html, "<script>")
		assert.NotContains(t, req.Subject, "\n")
		assert.NotContains(t, req.Subject, "\r")
	})

	t.Run("text-only mail is forwarded as text", func(t *testing.T) {
		email := sampleEmail()
		email.Html = ""
		client := &fakeMailClient{email: email}
		assert.NoError(t, mailController.NewForwarder(client, forwardFrom, forwardTo).Handle(context.Background(), receivedEvent("alice@sender.example")))

		assert.Empty(t, client.sent[0].Html)
		assert.Contains(t, client.sent[0].Text, "hi")
	})

	t.Run("mail from our own forward address is ignored (loop guard)", func(t *testing.T) {
		client := &fakeMailClient{email: sampleEmail()}
		err := mailController.NewForwarder(client, forwardFrom, forwardTo).Handle(context.Background(), receivedEvent("Forwarder <FORWARD@example.com>"))

		assert.NoError(t, err)
		assert.Zero(t, client.gets)
		assert.Empty(t, client.sent)
	})

	t.Run("errors are returned so Resend retries", func(t *testing.T) {
		fetchFail := &fakeMailClient{getErr: errors.New("boom")}
		assert.Error(t, mailController.NewForwarder(fetchFail, forwardFrom, forwardTo).Handle(context.Background(), receivedEvent("alice@sender.example")))

		sendFail := &fakeMailClient{email: sampleEmail(), sendErr: errors.New("boom")}
		assert.Error(t, mailController.NewForwarder(sendFail, forwardFrom, forwardTo).Handle(context.Background(), receivedEvent("alice@sender.example")))
	})

	t.Run("missing email_id is an error", func(t *testing.T) {
		client := &fakeMailClient{email: sampleEmail()}
		err := mailController.NewForwarder(client, forwardFrom, forwardTo).Handle(context.Background(),
			mailController.WebhookEvent{Type: "email.received", Data: []byte(`{}`)})

		assert.Error(t, err)
		assert.Empty(t, client.sent)
	})

	t.Run("not configured is an error", func(t *testing.T) {
		client := &fakeMailClient{email: sampleEmail()}
		assert.Error(t, mailController.NewForwarder(client, "", forwardTo).Handle(context.Background(), receivedEvent("alice@sender.example")))
		assert.Error(t, mailController.NewForwarder(client, forwardFrom, "").Handle(context.Background(), receivedEvent("alice@sender.example")))
		assert.Empty(t, client.sent)
	})

	t.Run("signed webhook end to end forwards once", func(t *testing.T) {
		client := &fakeMailClient{email: sampleEmail()}
		engine := newWebhookEngine(webhookTestSecret, mailController.NewForwarder(client, forwardFrom, forwardTo))
		body := `{"type":"email.received","data":{"email_id":"em_1","from":"alice@sender.example"}}`

		w := postWebhook(engine, body, signedHeaders(body, time.Now()))

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Len(t, client.sent, 1)
	})
}
