// Package email abstracts OTP delivery behind a small interface, mirroring
// the internal/llm provider pattern — swapping delivery mechanisms (SMTP
// relay, a transactional API) is an env var change, not a code change.
package email

import "context"

// Message is an outbound message to exactly one mailbox. Thread identifiers
// are header values, not raw headers; SMTP delivery rejects control characters.
type Message struct {
	To, Subject, Text, HTML, MessageID, InReplyTo, References string
	AutoSubmitted                                             bool
}

type Sender interface {
	Send(context.Context, Message) error
}

type Provider interface {
	SendOTP(ctx context.Context, to, code string) error
}
