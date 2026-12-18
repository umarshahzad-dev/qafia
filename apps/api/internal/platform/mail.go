package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

const defaultResendBaseURL = "https://api.resend.com"

// EmailMessage represents a transactional email payload.
type EmailMessage struct {
	To       string
	Subject  string
	TextBody string
	HTMLBody string
}

// EmailSender sends transactional emails via a configured provider.
type EmailSender interface {
	Send(ctx context.Context, msg EmailMessage) error
}

// SMTPSender delivers email over plain SMTP (used for local Mailpit).
type SMTPSender struct {
	addr     string
	fromHdr  string
	fromAddr string
}

// NewSMTPSender constructs an SMTPSender targeting addr (host:port) with the given From header.
func NewSMTPSender(addr, from string) (*SMTPSender, error) {
	if strings.TrimSpace(addr) == "" {
		return nil, errors.New("smtp address must not be empty")
	}
	if strings.TrimSpace(from) == "" {
		from = "Qafia <no-reply@qafia.local>"
	}
	parsed, err := mail.ParseAddress(from)
	if err != nil {
		return nil, fmt.Errorf("parse MAIL_FROM %q: %w", from, err)
	}
	return &SMTPSender{
		addr:     addr,
		fromHdr:  from,
		fromAddr: parsed.Address,
	}, nil
}

// Send transmits msg via SMTP.
func (s *SMTPSender) Send(_ context.Context, msg EmailMessage) error {
	if strings.TrimSpace(msg.To) == "" {
		return errors.New("email recipient must not be empty")
	}
	body := msg.TextBody
	contentType := "text/plain; charset=utf-8"
	if msg.HTMLBody != "" {
		body = msg.HTMLBody
		contentType = "text/html; charset=utf-8"
	}

	var buf bytes.Buffer
	buf.WriteString("From: ")
	buf.WriteString(sanitizeHeader(s.fromHdr))
	buf.WriteString("\r\nTo: ")
	buf.WriteString(sanitizeHeader(msg.To))
	buf.WriteString("\r\nSubject: ")
	buf.WriteString(sanitizeHeader(msg.Subject))
	buf.WriteString("\r\nMIME-Version: 1.0\r\nContent-Type: ")
	buf.WriteString(contentType)
	buf.WriteString("\r\n\r\n")
	buf.WriteString(body)

	if err := smtp.SendMail(s.addr, nil, s.fromAddr, []string{msg.To}, buf.Bytes()); err != nil {
		return fmt.Errorf("send smtp mail: %w", err)
	}
	return nil
}

func sanitizeHeader(v string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(v)
}

// ResendSender delivers email using the Resend HTTP API.
type ResendSender struct {
	apiKey     string
	from       string
	baseURL    string
	httpClient *http.Client
}

// NewResendSender constructs a ResendSender using the given API key and From address.
func NewResendSender(apiKey, from, baseURL string, client *http.Client) (*ResendSender, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("resend api key must not be empty")
	}
	if strings.TrimSpace(from) == "" {
		from = "Qafia <no-reply@qafia.local>"
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultResendBaseURL
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &ResendSender{
		apiKey:     apiKey,
		from:       from,
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: client,
	}, nil
}

type resendEmailRequest struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Text    string   `json:"text,omitempty"`
	HTML    string   `json:"html,omitempty"`
}

// Send submits an email request to the Resend HTTP API.
func (r *ResendSender) Send(ctx context.Context, msg EmailMessage) error {
	if strings.TrimSpace(msg.To) == "" {
		return errors.New("email recipient must not be empty")
	}

	payload, err := json.Marshal(resendEmailRequest{
		From:    r.from,
		To:      []string{msg.To},
		Subject: msg.Subject,
		Text:    msg.TextBody,
		HTML:    msg.HTMLBody,
	})
	if err != nil {
		return fmt.Errorf("marshal resend payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseURL+"/emails", bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("create resend request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+r.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("execute resend request: %w", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("resend api returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
	}

	return nil
}

// NewEmailSender selects and constructs the EmailSender configured by Config.MailProvider.
func NewEmailSender(cfg Config) (EmailSender, error) {
	switch cfg.MailProvider {
	case "smtp":
		return NewSMTPSender(cfg.SMTPAddr, cfg.MailFrom)
	case "resend":
		return NewResendSender(cfg.ResendAPIKey, cfg.MailFrom, "", nil)
	default:
		return nil, fmt.Errorf("unsupported MAIL_PROVIDER %q", cfg.MailProvider)
	}
}
