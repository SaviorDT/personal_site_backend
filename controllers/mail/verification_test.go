package mail

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/resend/resend-go/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recordingClient struct {
	sent []*resend.SendEmailRequest
	keys []string
	err  error
}

func (r *recordingClient) GetReceivedEmail(context.Context, string) (*resend.ReceivedEmail, error) {
	return nil, errors.New("not used")
}

func (r *recordingClient) GetReceivedAttachment(context.Context, string, string) (*resend.EmailAttachment, error) {
	return nil, errors.New("not used")
}

func (r *recordingClient) SendEmail(_ context.Context, req *resend.SendEmailRequest, key string) error {
	r.sent = append(r.sent, req)
	r.keys = append(r.keys, key)
	return r.err
}

func TestVerificationMailer(t *testing.T) {
	email := VerificationEmail{
		To: "u@example.com", Nickname: "Eve\r\n<script>alert(1)</script>",
		Link: "https://b.example/auth/verify?token=abc&x=1", ValidFor: time.Hour, IdempotencyKey: "k1",
	}

	t.Run("is bilingual and states the validity period", func(t *testing.T) {
		c := &recordingClient{}
		require.NoError(t, NewVerificationMailer(c, "from@example.com").SendVerificationEmail(context.Background(), email))

		require.Len(t, c.sent, 1)
		m := c.sent[0]
		assert.Equal(t, "from@example.com", m.From)
		assert.Equal(t, []string{"u@example.com"}, m.To)
		assert.Equal(t, "k1", c.keys[0])
		for _, want := range []string{"請在 1 小時內", "within 1 hour", "請忽略這封信", "you can ignore this email", email.Link} {
			assert.Contains(t, m.Text, want)
		}
	})

	t.Run("outside text cannot inject HTML or extra lines", func(t *testing.T) {
		c := &recordingClient{}
		require.NoError(t, NewVerificationMailer(c, "from@example.com").SendVerificationEmail(context.Background(), email))

		m := c.sent[0]
		assert.NotContains(t, m.Html, "<script>")
		assert.Contains(t, m.Html, "&lt;script&gt;")
		assert.Contains(t, m.Html, `href="https://b.example/auth/verify?token=abc&amp;x=1"`)
		assert.NotContains(t, m.Text, "Eve\r\n")
	})

	t.Run("without a sender nothing is sent", func(t *testing.T) {
		c := &recordingClient{}
		err := NewVerificationMailer(c, "").SendVerificationEmail(context.Background(), email)

		assert.ErrorIs(t, err, ErrVerificationNotConfigured)
		assert.Empty(t, c.sent)
	})

	t.Run("a send error is returned", func(t *testing.T) {
		c := &recordingClient{err: errors.New("boom")}
		assert.Error(t, NewVerificationMailer(c, "from@example.com").SendVerificationEmail(context.Background(), email))
	})
}

func TestDescribeDuration(t *testing.T) {
	cases := map[time.Duration][2]string{
		time.Hour:        {"1 小時", "1 hour"},
		2 * time.Hour:    {"2 小時", "2 hours"},
		30 * time.Minute: {"30 分鐘", "30 minutes"},
		time.Second:      {"1 分鐘", "1 minute"},
	}
	for d, want := range cases {
		zh, en := describeDuration(d)
		assert.Equal(t, want, [2]string{zh, en}, d.String())
	}
}
