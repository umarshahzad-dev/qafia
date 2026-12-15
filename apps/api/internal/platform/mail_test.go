package platform

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestResendSender(t *testing.T) {
	t.Run("posts JSON with bearer auth", func(t *testing.T) {
		var gotAuth, gotPath string
		var gotBody resendEmailRequest

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth = r.Header.Get("Authorization")
			gotPath = r.URL.Path
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatalf("read request body: %v", err)
			}
			if err := json.Unmarshal(body, &gotBody); err != nil {
				t.Fatalf("unmarshal resend body: %v", err)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"email_123"}`))
		}))
		defer srv.Close()

		sender, err := NewResendSender("re_secret_key", "Qafia <no-reply@qafia.app>", srv.URL, srv.Client())
		if err != nil {
			t.Fatalf("NewResendSender: %v", err)
		}

		err = sender.Send(context.Background(), EmailMessage{
			To:       "poet@example.com",
			Subject:  "Verify your email",
			TextBody: "Click link",
		})
		if err != nil {
			t.Fatalf("Send: %v", err)
		}

		if gotAuth != "Bearer re_secret_key" {
			t.Fatalf("Authorization = %q, want Bearer re_secret_key", gotAuth)
		}
		if gotPath != "/emails" {
			t.Fatalf("path = %q, want /emails", gotPath)
		}
		if gotBody.Subject != "Verify your email" || len(gotBody.To) != 1 || gotBody.To[0] != "poet@example.com" {
			t.Fatalf("unexpected resend payload: %+v", gotBody)
		}
	})

	t.Run("surfaces non-2xx API error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"message":"invalid domain"}`))
		}))
		defer srv.Close()

		sender, err := NewResendSender("re_secret_key", "Qafia <no-reply@qafia.app>", srv.URL, srv.Client())
		if err != nil {
			t.Fatalf("NewResendSender: %v", err)
		}

		err = sender.Send(context.Background(), EmailMessage{
			To:       "poet@example.com",
			Subject:  "Hello",
			TextBody: "Body",
		})
		if err == nil || !strings.Contains(err.Error(), "422") {
			t.Fatalf("expected 422 error, got %v", err)
		}
	})
}

func TestSMTPSender(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock smtp: %v", err)
	}
	defer func() {
		_ = ln.Close()
	}()

	var (
		mu          sync.Mutex
		capturedMsg strings.Builder
		wg          sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		defer func() {
			_ = conn.Close()
		}()

		rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
		writeLine := func(line string) {
			_, _ = rw.WriteString(line + "\r\n")
			_ = rw.Flush()
		}

		writeLine("220 mock-smtp ESMTP")
		inData := false
		for {
			line, readErr := rw.ReadString('\n')
			if readErr != nil {
				return
			}
			trimmed := strings.TrimRight(line, "\r\n")
			if inData {
				if trimmed == "." {
					inData = false
					writeLine("250 2.0.0 OK")
					continue
				}
				mu.Lock()
				capturedMsg.WriteString(line)
				mu.Unlock()
				continue
			}

			upper := strings.ToUpper(trimmed)
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				writeLine("250-mock-smtp")
				writeLine("250 OK")
			case strings.HasPrefix(upper, "MAIL FROM:"), strings.HasPrefix(upper, "RCPT TO:"):
				writeLine("250 OK")
			case upper == "DATA":
				inData = true
				writeLine("354 End data with <CR><LF>.<CR><LF>")
			case upper == "QUIT":
				writeLine("221 Bye")
				return
			default:
				writeLine("250 OK")
			}
		}
	}()

	sender, err := NewSMTPSender(ln.Addr().String(), "Qafia <no-reply@qafia.local>")
	if err != nil {
		t.Fatalf("NewSMTPSender: %v", err)
	}

	err = sender.Send(context.Background(), EmailMessage{
		To:       "poet@example.com",
		Subject:  "Verify Qafia",
		TextBody: "Welcome poet",
	})
	if err != nil {
		t.Fatalf("SMTPSender.Send: %v", err)
	}
	wg.Wait()

	mu.Lock()
	msg := capturedMsg.String()
	mu.Unlock()
	if !strings.Contains(msg, "Subject: Verify Qafia") || !strings.Contains(msg, "Welcome poet") {
		t.Fatalf("unexpected captured SMTP message: %q", msg)
	}
}
