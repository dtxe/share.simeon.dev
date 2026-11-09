package email

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestSMTPMessageHeadersAndMultipart(t *testing.T) {
	p := &SMTPProvider{From: "Share <share@example.com>"}
	msg, err := p.message(Message{To: "\"Last, First\" <owner@example.com>", Subject: "Your split", Text: "plain text", HTML: "<p>html</p>", MessageID: "<reply@example.com>", InReplyTo: "<original@example.com>", References: "<first@example.com> <original@example.com>", AutoSubmitted: true})
	if err != nil {
		t.Fatal(err)
	}
	var wire bytes.Buffer
	if _, err = msg.WriteTo(&wire); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Message-ID: <reply@example.com>", "In-Reply-To: <original@example.com>", "References: <first@example.com> <original@example.com>", "Auto-Submitted: auto-generated", "multipart/alternative", "text/plain", "text/html"} {
		if !strings.Contains(strings.ToLower(wire.String()), strings.ToLower(want)) {
			t.Errorf("missing %q in message", want)
		}
	}
}

func TestSMTPRejectsHeaderInjectionAndMultipleRecipients(t *testing.T) {
	p := &SMTPProvider{From: "share@example.com"}
	for _, msg := range []Message{
		{To: "a@example.com,b@example.com"}, {To: "group: a@example.com,b@example.com;"},
		{To: "a@example.com\r\nBcc: other@example.com"},
		{To: "a@example.com", Subject: "Hi\nBcc: other@example.com"},
		{To: "a@example.com", MessageID: "<id>\r\nBcc: other@example.com"},
		{To: "a@example.com", InReplyTo: "\x00bad"},
		{To: "a@example.com", References: "\tbad"},
	} {
		if _, err := p.message(msg); err == nil {
			t.Errorf("accepted unsafe message: %#v", msg)
		}
	}
	p.From = "share@example.com\nBcc: attacker@example.com"
	if _, err := p.message(Message{To: "a@example.com"}); err == nil {
		t.Fatal("accepted From injection")
	}
}

func TestSMTPModes(t *testing.T) {
	for _, auth := range []string{"", "auto", "none"} {
		for _, tls := range []string{"starttls", "smtps"} {
			p := &SMTPProvider{Host: "localhost", Port: 587, TLSMode: tls, AuthMode: auth}
			if _, err := p.client(); err != nil {
				t.Errorf("%s/%s: %v", auth, tls, err)
			}
		}
	}
	for _, p := range []*SMTPProvider{
		{Host: "localhost", Port: 587, TLSMode: "none"},
		{Host: "localhost", Port: 587, TLSMode: "starttls", AuthMode: "plain"},
	} {
		if _, err := p.client(); err == nil {
			t.Fatal("accepted insecure/unknown mode")
		}
	}
}

func TestSMTPRequiresSTARTTLSWithoutAuth(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	commands := make(chan []string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			commands <- nil
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		fmt.Fprint(conn, "220 local test SMTP\r\n")
		var got []string
		scan := bufio.NewScanner(conn)
		for scan.Scan() {
			line := scan.Text()
			got = append(got, line)
			if strings.HasPrefix(line, "EHLO") {
				fmt.Fprint(conn, "250-localhost\r\n250 AUTH PLAIN\r\n")
			} else {
				fmt.Fprint(conn, "221 bye\r\n")
				break
			}
		}
		commands <- got
	}()
	p := &SMTPProvider{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, From: "share@example.com", TLSMode: "starttls", AuthMode: "none", Timeout: time.Second}
	if err := p.Send(context.Background(), Message{To: "owner@example.com", Text: "secret"}); err == nil {
		t.Fatal("sent without required TLS")
	}
	for _, command := range <-commands {
		if strings.HasPrefix(command, "MAIL") || strings.HasPrefix(command, "AUTH") || strings.HasPrefix(command, "DATA") {
			t.Fatalf("sent sensitive command before TLS: %s", command)
		}
	}
}
