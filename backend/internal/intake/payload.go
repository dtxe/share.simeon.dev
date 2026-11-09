package intake

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/mail"
	"strconv"
	"strings"
	"unicode"
)

const (
	maxBody       = 32 << 20
	maxAttachment = 10 << 20
	maxDecoded    = 15 << 20
	maxText       = 100 << 10
	maxHTML       = 1 << 20
	maxParts      = 20
)

// Forward Email's on-data-mx.js serializes mailparser output plus top-level
// mailauth verdicts, original headers, recipients and session.sender. It replaces
// mailparser's headers Map with a string-valued original-header object.
// Reference: github.com/forwardemail/forwardemail.net/helpers/on-data-mx.js
// (inspected 2026-07). Configure the webhook URL with ?raw=false.
type providerMail struct {
	From struct {
		Value []struct {
			Address string `json:"address"`
		} `json:"value"`
	} `json:"from"`
	Recipients []string          `json:"recipients"`
	MessageID  string            `json:"messageId"`
	Text       string            `json:"text"`
	HTML       json.RawMessage   `json:"html"` // mailparser emits false when absent
	Headers    map[string]string `json:"headers"`
	Session    struct {
		Sender string `json:"sender"`
	} `json:"session"`
	DMARC       json.RawMessage `json:"dmarc"` // mailauth also emits false
	Attachments []attachment    `json:"attachments"`
}

type nodeBuffer []byte
type bufferByte byte

func (b *bufferByte) UnmarshalJSON(raw []byte) error {
	n, err := strconv.ParseUint(string(raw), 10, 8)
	if err != nil {
		return errors.New("invalid attachment byte")
	}
	*b = bufferByte(n)
	return nil
}
func (b *nodeBuffer) UnmarshalJSON(raw []byte) error {
	var v struct {
		Type string       `json:"type"`
		Data []bufferByte `json:"data"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	if v.Type != "Buffer" || len(v.Data) > maxAttachment {
		return errors.New("invalid attachment buffer")
	}
	data := make([]byte, len(v.Data))
	for i, n := range v.Data {
		data[i] = byte(n)
	}
	*b = data
	return nil
}

type attachment struct {
	Content            nodeBuffer `json:"content"`
	ContentType        string     `json:"contentType"`
	ContentDisposition string     `json:"contentDisposition"`
	CID                string     `json:"cid"`
	ContentID          string     `json:"contentId"`
}

type normalized struct {
	Sender, Recipient, MessageID, Text, MIME, Reason string
	Data                                             []byte
	Dedupe, PayloadDigest, SenderKey                 [32]byte
	Rejected                                         bool
}

func address(s string) string {
	if len(s) > 320 || strings.ContainsAny(s, "\r\n\x00") {
		return ""
	}
	a, err := mail.ParseAddress(s)
	if err != nil || !strings.Contains(a.Address, "@") || strings.ContainsAny(a.Address, " <>\t") {
		return ""
	}
	return strings.ToLower(a.Address)
}

func parsePayload(raw []byte, recipient, from string) normalized {
	n := normalized{Rejected: true, Reason: "invalid_payload", PayloadDigest: sha256.Sum256(raw)}
	var p providerMail
	if err := json.Unmarshal(raw, &p); err != nil {
		n.Dedupe = n.PayloadDigest
		n.SenderKey = sha256.Sum256(nil)
		return n
	}
	// Hash canonical content, not delivery metadata, JSON formatting, header order,
	// subject, authentication verdicts, filenames, or attachment Buffer encoding.
	var content struct {
		Sender, Recipient, MessageID, Text, HTML string
		Attachments                              [][32]byte
	}
	if len(p.From.Value) == 1 {
		n.Sender = address(p.From.Value[0].Address)
	}
	n.Recipient = address(recipient)
	n.SenderKey = sha256.Sum256([]byte(n.Sender))
	n.MessageID = threadID(p.MessageID)
	var htmlText string
	if len(p.HTML) > 0 && !bytes.Equal(p.HTML, []byte("false")) && !bytes.Equal(p.HTML, []byte("null")) {
		_ = json.Unmarshal(p.HTML, &htmlText)
	}
	content.Sender, content.Recipient, content.MessageID = n.Sender, n.Recipient, n.MessageID
	content.Text, content.HTML = normalizeText(p.Text), strings.TrimSpace(htmlText)
	for _, a := range p.Attachments {
		content.Attachments = append(content.Attachments, sha256.Sum256(a.Content))
	}
	canonical, _ := json.Marshal(content)
	n.Dedupe = sha256.Sum256(append([]byte("share-intake-v1\x00"), canonical...))
	if n.Sender == "" || n.Recipient == "" {
		n.Reason = "invalid_sender"
		return n
	}
	matched := false
	for _, r := range p.Recipients {
		if address(r) == n.Recipient {
			matched = true
		}
	}
	if !matched {
		n.Reason = "wrong_recipient"
		return n
	}
	if !alignedDMARC(p.DMARC, n.Sender) {
		n.Reason = "sender_auth"
		return n
	}
	headers := make(map[string]string, len(p.Headers))
	for k, v := range p.Headers {
		headers[strings.ToLower(k)] = v
	}
	// Use the original outer From too: do not accept mailparser silently selecting
	// one mailbox from an ambiguous or malformed outer header.
	outer, err := mail.ParseAddressList(headers["from"])
	if err != nil || len(outer) != 1 || address(outer[0].Address) != n.Sender {
		n.Reason = "invalid_sender"
		return n
	}
	if suppress(p.Session.Sender, n.Sender, n.Recipient, address(from), headers) {
		n.Reason = "suppressed"
		return n
	}
	n.Rejected = false
	if len(p.Attachments) > maxParts || len(p.Text) > maxText || len(htmlText) > maxHTML {
		n.Reason = "content_limits"
		return n
	}
	total := len(p.Text) + len(htmlText)
	for _, a := range p.Attachments {
		total += len(a.Content)
	}
	if total > maxDecoded {
		n.Reason = "content_limits"
		return n
	}
	n.Text, n.Data, n.MIME, n.Reason = selectSource(p.Attachments, p.Text, htmlText)
	return n
}

func alignedDMARC(raw []byte, sender string) bool {
	var d struct {
		Status struct {
			Result string `json:"result"`
			Header struct {
				From string `json:"from"`
				D    string `json:"d"`
			} `json:"header"`
		} `json:"status"`
	}
	if json.Unmarshal(raw, &d) != nil {
		return false
	}
	domain := sender[strings.LastIndex(sender, "@")+1:]
	// A bare ARC pass attests chain integrity, not a trusted aligned author.
	// Forward Email does not export isTrustedArc; ARC-only mail is quarantined.
	if d.Status.Result != "pass" {
		return false
	}
	from := strings.ToLower(d.Status.Header.From)
	// Provider-pinned mailauth 4.12.0 emits the organizational domain in
	// header.from and the exact author domain in header.d. Newer mailauth
	// emits the exact author in header.from instead. Require an exact provider
	// attestation of the outer author; a parent-domain suffix alone is unsafe.
	return from == domain || (from != "" && strings.EqualFold(d.Status.Header.D, domain) && strings.HasSuffix(domain, "."+from))
}

func suppress(envelope, sender, recipient, from string, h map[string]string) bool {
	if address(envelope) == "" || sender == recipient || sender == from {
		return true
	}
	local := strings.SplitN(sender, "@", 2)[0]
	if local == "mailer-daemon" || local == "postmaster" {
		return true
	}
	if v := strings.ToLower(strings.TrimSpace(h["auto-submitted"])); v != "" && v != "no" {
		return true
	}
	for k, v := range h {
		if strings.HasPrefix(k, "list-") && v != "" {
			return true
		}
	}
	for _, k := range []string{"x-auto-response-suppress", "x-autoreply", "x-autorespond", "x-share-intake"} {
		if h[k] != "" {
			return true
		}
	}
	switch strings.ToLower(strings.TrimSpace(h["precedence"])) {
	case "bulk", "junk", "list":
		return true
	}
	ct := strings.ToLower(h["content-type"])
	return strings.Contains(ct, "multipart/report") || strings.Contains(ct, "delivery-status")
}

func threadID(s string) string {
	if len(s) < 5 || len(s) > 254 || s[0] != '<' || s[len(s)-1] != '>' || !strings.Contains(s, "@") {
		return ""
	}
	for _, r := range s[1 : len(s)-1] {
		if r <= 32 || r >= 127 || r == '<' || r == '>' {
			return ""
		}
	}
	return s
}

func sniff(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		return "application/pdf"
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		return "image/jpeg"
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	case len(data) >= 12 && string(data[4:8]) == "ftyp":
		switch string(data[8:12]) {
		case "heic", "heix", "hevc", "hevx":
			return "image/heic"
		case "mif1", "msf1":
			return "image/heif"
		case "avif", "avis":
			return "image/avif"
		}
	}
	return ""
}

func selectSource(parts []attachment, text, markup string) (string, []byte, string, string) {
	var attached, inline []attachment
	unsupported := false
	for _, a := range parts {
		typ := sniff(a.Content)
		isInline := strings.EqualFold(a.ContentDisposition, "inline") || a.CID != "" || a.ContentID != ""
		if typ == "" {
			if !isInline {
				unsupported = true
			}
			continue
		}
		if isInline && typ != "application/pdf" {
			// Small CID icons are decorations, not plausible receipt photographs.
			if len(a.Content) >= 8<<10 {
				inline = append(inline, a)
			}
		} else {
			attached = append(attached, a)
		}
	}
	if len(attached) > 1 || (len(attached) == 0 && len(inline) > 1) {
		return "", nil, "", "ambiguous_sources"
	}
	if unsupported {
		return "", nil, "", "unsupported_attachment"
	}
	if len(attached) == 1 {
		a := attached[0]
		return "", a.Content, sniff(a.Content), ""
	}
	if len(inline) == 1 {
		a := inline[0]
		return "", a.Content, sniff(a.Content), ""
	}
	text = normalizeText(text)
	if len(text) < 20 {
		text = htmlPlain(markup)
	}
	if len(text) < 20 {
		return "", nil, "", "no_receipt"
	}
	if len(text) > maxText {
		return "", nil, "", "content_limits"
	}
	return text, nil, "text/plain", ""
}

func normalizeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			return r
		}
		return -1
	}, s)
	return strings.TrimSpace(s)
}

// htmlPlain is a bounded, non-rendering tokenizer. It ignores all attributes and
// remote resources and drops scripts/styles, including an unterminated block.
// It preserves receipt table/line boundaries without executing or fetching HTML.
func htmlPlain(s string) string {
	if len(s) > maxHTML {
		return ""
	}
	var out strings.Builder
	skip := ""
	for i := 0; i < len(s); {
		if strings.HasPrefix(s[i:], "<!--") {
			end := strings.Index(s[i+4:], "-->")
			if end < 0 {
				break
			}
			i += end + 7
			continue
		}
		if s[i] != '<' {
			end := strings.IndexByte(s[i:], '<')
			if end < 0 {
				end = len(s) - i
			}
			if skip == "" {
				out.WriteString(s[i : i+end])
			}
			i += end
			continue
		}
		j := i + 1
		quote := byte(0)
		for ; j < len(s); j++ {
			c := s[j]
			if quote != 0 {
				if c == quote {
					quote = 0
				}
			} else if c == '\'' || c == '"' {
				quote = c
			} else if c == '>' {
				break
			}
		}
		if j == len(s) {
			break
		}
		fields := strings.Fields(strings.ToLower(strings.TrimSpace(s[i+1 : j])))
		tag := ""
		if len(fields) > 0 {
			tag = strings.TrimSuffix(fields[0], "/")
		}
		if skip != "" {
			if tag == "/"+skip {
				skip = ""
			}
		} else {
			switch tag {
			case "script", "style", "head", "template":
				skip = tag
			case "br", "p", "/p", "div", "/div", "tr", "/tr", "li", "/li", "hr":
				out.WriteByte('\n')
			case "td", "/td", "th", "/th":
				out.WriteByte('\t')
			}
		}
		i = j + 1
		if out.Len() > maxText {
			return ""
		}
	}
	result := normalizeText(html.UnescapeString(out.String()))
	if len(result) > maxText {
		return ""
	}
	return result
}

func (n normalized) validate() error {
	if len(n.Text) > maxText || len(n.Data) > maxAttachment {
		return fmt.Errorf("source exceeds bounds")
	}
	return nil
}
