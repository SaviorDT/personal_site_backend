package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	mailController "personal_site/controllers/mail"
)

const (
	webhookTestKey    = "test-signing-key-bytes"
	webhookTestSecret = "whsec_" + "dGVzdC1zaWduaW5nLWtleS1ieXRlcw==" // base64(webhookTestKey)
	receivedBody      = `{"type":"email.received","created_at":"2026-11-08T14:56:00.000Z","data":{"email_id":"abc","subject":"test"}}`
)

// fakeInbound records calls instead of touching the filesystem.
type fakeInbound struct {
	calls []mailController.WebhookEvent
	err   error
}

func (f *fakeInbound) Handle(_ context.Context, e mailController.WebhookEvent) error {
	f.calls = append(f.calls, e)
	return f.err
}

// signWebhook signs locally the same way Svix does; no external service is used.
func signWebhook(id string, ts time.Time, body string) (timestamp, signature string) {
	timestamp = strconv.FormatInt(ts.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(webhookTestKey))
	mac.Write([]byte(id + "." + timestamp + "." + body))
	return timestamp, "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func newWebhookEngine(secret string, inbound mailController.InboundEmailHandler) *gin.Engine {
	engine := gin.New()
	ctrl := mailController.NewWebhookController(mailController.NewResendWebhookVerifier(secret), inbound)
	engine.POST("/mail/webhook/resend", ctrl.HandleResend)
	return engine
}

func postWebhook(engine *gin.Engine, body string, headers map[string]string) *httptest.ResponseRecorder {
	req, _ := http.NewRequest(http.MethodPost, "/mail/webhook/resend", strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

func signedHeaders(body string, ts time.Time) map[string]string {
	timestamp, sig := signWebhook("msg_1", ts, body)
	return map[string]string{"svix-id": "msg_1", "svix-timestamp": timestamp, "svix-signature": sig}
}

func TestMailWebhookResend(t *testing.T) {
	t.Run("valid signature dispatches email.received", func(t *testing.T) {
		inbound := &fakeInbound{}
		w := postWebhook(newWebhookEngine(webhookTestSecret, inbound), receivedBody, signedHeaders(receivedBody, time.Now()))

		assert.Equal(t, http.StatusOK, w.Code)
		if assert.Len(t, inbound.calls, 1) {
			assert.Equal(t, "email.received", inbound.calls[0].Type)
			assert.Equal(t, receivedBody, string(inbound.calls[0].Raw))
		}
	})

	t.Run("wrong signature is rejected", func(t *testing.T) {
		inbound := &fakeInbound{}
		headers := signedHeaders(receivedBody, time.Now())
		headers["svix-signature"] = "v1," + base64.StdEncoding.EncodeToString([]byte("forged"))
		w := postWebhook(newWebhookEngine(webhookTestSecret, inbound), receivedBody, headers)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.Empty(t, inbound.calls)
	})

	t.Run("body tampered after signing is rejected", func(t *testing.T) {
		inbound := &fakeInbound{}
		w := postWebhook(newWebhookEngine(webhookTestSecret, inbound), receivedBody+" ", signedHeaders(receivedBody, time.Now()))

		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.Empty(t, inbound.calls)
	})

	t.Run("missing headers are rejected", func(t *testing.T) {
		inbound := &fakeInbound{}
		w := postWebhook(newWebhookEngine(webhookTestSecret, inbound), receivedBody, nil)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.Empty(t, inbound.calls)
	})

	t.Run("expired timestamp is rejected", func(t *testing.T) {
		inbound := &fakeInbound{}
		w := postWebhook(newWebhookEngine(webhookTestSecret, inbound), receivedBody, signedHeaders(receivedBody, time.Now().Add(-10*time.Minute)))

		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.Empty(t, inbound.calls)
	})

	t.Run("secret not configured fails closed", func(t *testing.T) {
		inbound := &fakeInbound{}
		w := postWebhook(newWebhookEngine("", inbound), receivedBody, signedHeaders(receivedBody, time.Now()))

		assert.Equal(t, http.StatusServiceUnavailable, w.Code)
		assert.Empty(t, inbound.calls)
	})

	t.Run("unknown event type is acknowledged and ignored", func(t *testing.T) {
		inbound := &fakeInbound{}
		body := `{"type":"email.delivered","data":{}}`
		w := postWebhook(newWebhookEngine(webhookTestSecret, inbound), body, signedHeaders(body, time.Now()))

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Empty(t, inbound.calls)
	})

	t.Run("signed but malformed JSON returns 400", func(t *testing.T) {
		inbound := &fakeInbound{}
		body := `{not json`
		w := postWebhook(newWebhookEngine(webhookTestSecret, inbound), body, signedHeaders(body, time.Now()))

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Empty(t, inbound.calls)
	})

	t.Run("handler failure returns 500 without leaking the cause", func(t *testing.T) {
		inbound := &fakeInbound{err: errors.New("disk full at /secret/path")}
		w := postWebhook(newWebhookEngine(webhookTestSecret, inbound), receivedBody, signedHeaders(receivedBody, time.Now()))

		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.NotContains(t, w.Body.String(), "disk full")
	})

	t.Run("route is mounted and unsigned requests are rejected", func(t *testing.T) {
		// Uses the real router; the request is rejected before any handler runs,
		// so nothing is written to disk.
		setup(t)
		t.Setenv("RESEND_WEBHOOK_SECRET", webhookTestSecret)

		req, _ := http.NewRequest(http.MethodPost, "/mail/webhook/resend", strings.NewReader(receivedBody))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Contains(t, []int{http.StatusUnauthorized, http.StatusServiceUnavailable}, w.Code)
	})
}

func TestMailWebhookForwardsThroughInjectedClient(t *testing.T) {
	t.Setenv("RESEND_WEBHOOK_SECRET", webhookTestSecret)
	t.Setenv("MAIL_FORWARD_FROM", forwardFrom)
	t.Setenv("MAIL_FORWARD_TO", forwardTo)
	setup(t)
	mailFake.email = sampleEmail()

	body := `{"type":"email.received","created_at":"2026-11-08T14:56:00.000Z","data":{"email_id":"em_1","from":"alice@sender.example"}}`
	req, _ := http.NewRequest(http.MethodPost, "/mail/webhook/resend", strings.NewReader(body))
	for k, v := range signedHeaders(body, time.Now()) {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	// The forward goes out through the fake, so no real Resend is reached.
	assert.Equal(t, http.StatusOK, w.Code)
	if assert.Len(t, mailFake.sent, 1) {
		assert.Equal(t, []string{forwardTo}, mailFake.sent[0].To)
	}
}
