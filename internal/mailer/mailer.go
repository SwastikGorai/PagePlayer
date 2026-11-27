package mailer

import (
	"bytes"
	"context"
	"crypto/tls"
	_ "embed"
	"fmt"
	"html/template"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"net/url"
	"strings"
	"time"
)

//go:embed mail.html
var mailHTML string

var mailTemplate = template.Must(template.New("mail").Parse(mailHTML))

type block struct {
	Text, URL string
}

func buttonLabel(link string) string {
	switch {
	case strings.Contains(link, "#/verify/"):
		return "Confirm email"
	case strings.Contains(link, "#/reset/"):
		return "Choose a new password"
	}
	return "Open the dashboard"
}

func htmlPart(from *mail.Address, subject, body string) (string, error) {
	name := from.Name
	if name == "" {
		name = "PagePlayer"
	}
	var blocks []block
	for _, line := range strings.Split(body, "\n") {
		switch line = strings.TrimSpace(line); {
		case line == "":
		case strings.HasPrefix(line, "http://"), strings.HasPrefix(line, "https://"):
			blocks = append(blocks, block{buttonLabel(line), line})
		default:
			blocks = append(blocks, block{Text: line})
		}
	}
	var page bytes.Buffer
	if err := mailTemplate.Execute(&page, map[string]any{"Subject": subject, "Name": name, "Blocks": blocks}); err != nil {
		return "", err
	}
	return page.String(), nil
}

func (m *SMTP) message(to, subject, body string) ([]byte, error) {
	page, err := htmlPart(m.from, subject, body)
	if err != nil {
		return nil, err
	}

	var msg bytes.Buffer
	parts := multipart.NewWriter(&msg)
	fmt.Fprintf(&msg, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=%s\r\n\r\n",
		m.from.String(), to, mime.QEncoding.Encode("utf-8", subject), time.Now().Format(time.RFC1123Z), parts.Boundary())
	text, err := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/plain; charset=utf-8"}, "Content-Transfer-Encoding": {"8bit"}})
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(text, "%s\r\n", strings.ReplaceAll(body, "\n", "\r\n"))
	html, err := parts.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/html; charset=utf-8"}, "Content-Transfer-Encoding": {"quoted-printable"}})
	if err != nil {
		return nil, err
	}
	qp := quotedprintable.NewWriter(html)
	qp.Write([]byte(page))
	if err := qp.Close(); err != nil {
		return nil, err
	}
	return msg.Bytes(), parts.Close()
}

const sendTimeout = 30 * time.Second

type Sender interface {
	Send(ctx context.Context, to, subject, body string) error
}

type SMTP struct {
	addr     string
	host     string
	implicit bool
	auth     smtp.Auth
	from     *mail.Address
}

func NewSMTP(rawURL, from string) (*SMTP, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "smtp" && u.Scheme != "smtps") || u.Hostname() == "" {
		return nil, fmt.Errorf("SMTP_URL must look like smtp://user:pass@host:587 or smtps://user:pass@host:465")
	}
	addr, err := mail.ParseAddress(from)
	if err != nil {
		return nil, fmt.Errorf("MAIL_FROM must be an email address: %w", err)
	}
	m := &SMTP{host: u.Hostname(), implicit: u.Scheme == "smtps", from: addr}
	port := u.Port()
	if port == "" {
		port = map[bool]string{false: "587", true: "465"}[m.implicit]
	}
	m.addr = net.JoinHostPort(m.host, port)
	if u.User != nil {
		password, _ := u.User.Password()
		m.auth = smtp.PlainAuth("", u.User.Username(), password, m.host)
	}
	return m, nil
}

func (m *SMTP) Send(ctx context.Context, to, subject, body string) error {
	msg, err := m.message(to, subject, body)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	tlsConfig := &tls.Config{ServerName: m.host}
	var conn net.Conn
	if m.implicit {
		conn, err = (&tls.Dialer{Config: tlsConfig}).DialContext(ctx, "tcp", m.addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", m.addr)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	conn.SetDeadline(deadline)

	c, err := smtp.NewClient(conn, m.host)
	if err != nil {
		return err
	}
	if !m.implicit {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsConfig); err != nil {
				return err
			}
		} else if ip := net.ParseIP(m.host); m.host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return fmt.Errorf("smtp: %s does not offer STARTTLS", m.host)
		}
	}
	if m.auth != nil {
		if err := c.Auth(m.auth); err != nil {
			return err
		}
	}
	if err := c.Mail(m.from.Address); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

type Message struct {
	To, Subject, Body string
}

type Fake struct {
	C   chan Message
	Err error
}

func NewFake() *Fake {
	return &Fake{C: make(chan Message, 32)}
}

func (f *Fake) Send(_ context.Context, to, subject, body string) error {
	if f.Err != nil {
		return f.Err
	}
	f.C <- Message{to, subject, body}
	return nil
}
