package mailer

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
)

func serve(t *testing.T) (string, chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		say := func(s string) { conn.Write([]byte(s + "\r\n")) }
		say("220 test")
		var log strings.Builder
		data := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			log.WriteString(line)
			switch {
			case data && line == ".\r\n":
				data = false
				say("250 ok")
			case data:
			case strings.HasPrefix(line, "EHLO"):
				say("250 test")
			case strings.HasPrefix(line, "DATA"):
				data = true
				say("354 go")
			case strings.HasPrefix(line, "QUIT"):
				say("221 bye")
				got <- log.String()
				return
			default:
				say("250 ok")
			}
		}
	}()
	return ln.Addr().String(), got
}

func TestSMTPSendsOneMailAsTextAndHTML(t *testing.T) {
	addr, got := serve(t)
	m, err := NewSMTP("smtp://"+addr, "PagePlayer <noreply@pod.test>")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Send(context.Background(), "a@example.com", "Confirm your email", "line one\nhttp://pod.test/app/#/verify/abc"); err != nil {
		t.Fatal(err)
	}
	log := strings.ReplaceAll(<-got, "=\r\n", "")
	for _, want := range []string{
		"MAIL FROM:<noreply@pod.test>", "RCPT TO:<a@example.com>", "Subject: Confirm your email",
		"To: a@example.com", `From: "PagePlayer" <noreply@pod.test>`, "\r\nhttp://pod.test/app/#/verify/abc\r\n",
		"multipart/alternative", "text/plain; charset=utf-8", "text/html; charset=utf-8",
		`href=3D"http://pod.test/app/#/verify/abc"`, "Confirm email", ">line one</p>",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("missing %q in\n%s", want, log)
		}
	}
}

func TestNewSMTPRejectsBadSettings(t *testing.T) {
	for _, c := range [][2]string{{"http://host", "a@b.test"}, {"smtp://", "a@b.test"}, {"smtp://host", "not an address"}} {
		if _, err := NewSMTP(c[0], c[1]); err == nil {
			t.Errorf("NewSMTP(%q, %q) accepted", c[0], c[1])
		}
	}
	m, err := NewSMTP("smtps://user:pass@mail.test", "a@b.test")
	if err != nil || m.addr != "mail.test:465" || !m.implicit || m.auth == nil {
		t.Fatalf("smtps defaults = %+v, %v", m, err)
	}
}

func TestSMTPRefusesPlainTextToARemoteRelay(t *testing.T) {
	addr, _ := serve(t)
	m, err := NewSMTP("smtp://"+addr, "PagePlayer <noreply@pod.test>")
	if err != nil {
		t.Fatal(err)
	}
	m.host = "mail.test"
	if err := m.Send(context.Background(), "a@example.com", "Reset", "secret link"); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("send without STARTTLS = %v", err)
	}
}
