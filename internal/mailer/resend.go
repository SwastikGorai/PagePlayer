package mailer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
)

type Resend struct {
	endpoint string // default "https://api.resend.com"; tests override
	apiKey   string
	from     *mail.Address
	client   *http.Client
}

func NewResend(apiKey, from string) (*Resend, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("RESEND_API_KEY must not be empty")
	}
	addr, err := mail.ParseAddress(from)
	if err != nil {
		return nil, fmt.Errorf("MAIL_FROM must be an email address: %w", err)
	}
	return &Resend{endpoint: "https://api.resend.com", apiKey: apiKey, from: addr,
		client: &http.Client{Timeout: sendTimeout}}, nil
}

type resendPayload struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Subject string `json:"subject"`
	HTML    string `json:"html"`
	Text    string `json:"text"`
}

func (m *Resend) Send(ctx context.Context, to, subject, body string) error {
	html, err := htmlPart(m.from, subject, body)
	if err != nil {
		return err
	}
	from := m.from.Address
	if m.from.Name != "" {
		from = m.from.String()
	}
	payload, err := json.Marshal(resendPayload{From: from, To: to, Subject: subject, HTML: html, Text: body})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.endpoint+"/emails", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+m.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("resend: %s: %s", resp.Status, snippet)
	}
	io.Copy(io.Discard, resp.Body)
	return nil
}
