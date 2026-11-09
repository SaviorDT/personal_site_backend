package mail

import (
	"context"
	"errors"
	"fmt"
	"html"
	"time"

	"github.com/resend/resend-go/v4"
)

// ErrVerificationNotConfigured means VERIFY_FROM is missing, so nothing is sent.
var ErrVerificationNotConfigured = errors.New("verification mail is not configured (VERIFY_FROM)")

// VerificationEmail is what a Verification Email needs; the caller owns the
// token and the link, this package owns the wording.
type VerificationEmail struct {
	To       string
	Nickname string
	// Link is the full Verification Link.
	Link string
	// ValidFor is how long the link works, shown to the reader.
	ValidFor time.Duration
	// IdempotencyKey makes a repeated send of the same email a no-op.
	IdempotencyKey string
}

// VerificationMailer sends Verification Emails. It exists so the auth code does
// not depend on Resend and tests can fake it.
type VerificationMailer interface {
	SendVerificationEmail(ctx context.Context, email VerificationEmail) error
}

type verificationMailer struct {
	client MailClient
	from   string
}

func NewVerificationMailer(client MailClient, from string) VerificationMailer {
	return &verificationMailer{client: client, from: from}
}

func (m *verificationMailer) SendVerificationEmail(ctx context.Context, email VerificationEmail) error {
	if m.from == "" {
		return ErrVerificationNotConfigured
	}

	zh, en := describeDuration(email.ValidFor)
	// The nickname is user input: keep it on one line in text, escape it in HTML.
	nick := singleLine(email.Nickname)

	text := fmt.Sprintf(`嗨 %s，

請在 %s內開啟下方連結，驗證你的 Email：
%s

如果你沒有註冊或要求驗證，請忽略這封信。

----------

Hi %s,

Please open the link below within %s to verify your email address:
%s

If you did not sign up or request this, you can ignore this email.
`, nick, zh, email.Link, nick, en, email.Link)

	link := html.EscapeString(email.Link)
	htmlBody := fmt.Sprintf(`<p>嗨 %[1]s，</p>
<p>請在 %[2]s內開啟下方連結，驗證你的 Email：<br><a href="%[4]s">%[4]s</a></p>
<p>如果你沒有註冊或要求驗證，請忽略這封信。</p>
<hr>
<p>Hi %[1]s,</p>
<p>Please open the link below within %[3]s to verify your email address:<br><a href="%[4]s">%[4]s</a></p>
<p>If you did not sign up or request this, you can ignore this email.</p>
`, html.EscapeString(nick), zh, en, link)

	req := &resend.SendEmailRequest{
		From:    m.from,
		To:      []string{email.To},
		Subject: "請驗證你的 Email / Please verify your email",
		Text:    text,
		Html:    htmlBody,
	}
	return m.client.SendEmail(ctx, req, email.IdempotencyKey)
}

// describeDuration renders a validity period in Chinese and English.
func describeDuration(d time.Duration) (zh, en string) {
	if d >= time.Hour && d%time.Hour == 0 {
		h := int(d / time.Hour)
		if h == 1 {
			return "1 小時", "1 hour"
		}
		return fmt.Sprintf("%d 小時", h), fmt.Sprintf("%d hours", h)
	}
	m := int(d.Round(time.Minute) / time.Minute)
	if m < 1 {
		m = 1
	}
	if m == 1 {
		return "1 分鐘", "1 minute"
	}
	return fmt.Sprintf("%d 分鐘", m), fmt.Sprintf("%d minutes", m)
}
