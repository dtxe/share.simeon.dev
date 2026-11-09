package email

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode"

	gomail "github.com/wneessen/go-mail"
)

// SMTPProvider requires verified TLS, even with authentication disabled for a
// trusted relay. AuthMode defaults to auto; none explicitly disables AUTH.
type SMTPProvider struct {
	Host     string
	Port     int
	User     string
	Pass     string
	From     string
	TLSMode  string
	AuthMode string
	Timeout  time.Duration
}

func (p *SMTPProvider) SendOTP(ctx context.Context, to, code string) error {
	return p.Send(ctx, Message{To: to, Subject: "Your Share sign-in code", Text: fmt.Sprintf("Your sign-in code is: %s\r\n\r\nThis code expires in a few minutes. If you didn't request this, you can ignore this email.\r\n", code), AutoSubmitted: true})
}

func (p *SMTPProvider) message(message Message) (*gomail.Msg, error) {
	for _, value := range []string{p.From, message.To, message.Subject, message.MessageID, message.InReplyTo, message.References} {
		if strings.ContainsFunc(value, unicode.IsControl) {
			return nil, fmt.Errorf("email: invalid header value")
		}
	}
	// ParseAddress (not ParseAddressList) rejects multiple mailboxes. Do not
	// split To on commas: a display name may contain a quoted comma.
	from, err := mail.ParseAddress(p.From)
	if err != nil {
		return nil, fmt.Errorf("email: invalid from address")
	}
	to, err := mail.ParseAddress(message.To)
	if err != nil {
		return nil, fmt.Errorf("email: invalid recipient address")
	}
	msg := gomail.NewMsg()
	if err = msg.From(from.String()); err != nil {
		return nil, err
	}
	if err = msg.To(to.String()); err != nil {
		return nil, err
	}
	msg.Subject(message.Subject)
	msg.SetDateWithValue(time.Now())
	msg.SetMessageID()
	for header, value := range map[string]string{"Message-ID": message.MessageID, "In-Reply-To": message.InReplyTo, "References": message.References} {
		if value != "" {
			msg.SetGenHeader(gomail.Header(header), value)
		}
	}
	if message.AutoSubmitted {
		msg.SetGenHeader(gomail.Header("Auto-Submitted"), "auto-generated")
	}
	msg.SetBodyString(gomail.TypeTextPlain, message.Text)
	if message.HTML != "" {
		msg.AddAlternativeString(gomail.TypeTextHTML, message.HTML)
	}
	return msg, nil
}

func (p *SMTPProvider) client() (*gomail.Client, error) {
	opts := []gomail.Option{
		gomail.WithPort(p.Port), gomail.WithTimeout(p.timeout()),
		gomail.WithTLSConfig(&tls.Config{ServerName: p.Host, MinVersion: tls.VersionTLS12}),
	}
	switch p.AuthMode {
	case "", "auto":
		opts = append(opts, gomail.WithSMTPAuth(gomail.SMTPAuthAutoDiscover), gomail.WithUsername(p.User), gomail.WithPassword(p.Pass))
	case "none":
		opts = append(opts, gomail.WithSMTPAuth(gomail.SMTPAuthNoAuth))
	default:
		return nil, fmt.Errorf("email: unsupported SMTP auth mode %q", p.AuthMode)
	}
	switch p.TLSMode {
	case "starttls":
		opts = append(opts, gomail.WithTLSPolicy(gomail.TLSMandatory))
	case "smtps":
		opts = append(opts, gomail.WithSSL())
	default:
		return nil, fmt.Errorf("email: unsupported SMTP TLS mode %q", p.TLSMode)
	}
	return gomail.NewClient(p.Host, opts...)
}

func (p *SMTPProvider) timeout() time.Duration {
	if p.Timeout == 0 {
		return 10 * time.Second
	}
	return p.Timeout
}

func (p *SMTPProvider) Send(ctx context.Context, message Message) error {
	msg, err := p.message(message)
	if err != nil {
		return err
	}
	client, err := p.client()
	if err != nil {
		return fmt.Errorf("email: smtp client: %w", err)
	}
	sendCtx, cancel := context.WithTimeout(ctx, p.timeout())
	defer cancel()
	if err = client.DialAndSendWithContext(sendCtx, msg); err != nil {
		return fmt.Errorf("email: send: %w", err)
	}
	return nil
}
