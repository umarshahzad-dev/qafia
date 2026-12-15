package platform

import (
	"strings"
	"testing"
)

func validDevEnv() map[string]string {
	return map[string]string{
		"APP_ENV":           "development",
		"API_PORT":          "8080",
		"APP_BASE_URL":      "http://localhost:5173",
		"ALLOWED_ORIGINS":   "http://localhost:5173, http://127.0.0.1:5173",
		"COOKIE_SECURE":     "false",
		"DATABASE_URL":      "postgres://qafia:qafia@localhost:5432/qafia?sslmode=disable",
		"REDIS_URL":         "redis://localhost:6379/0",
		"JWT_ACCESS_SECRET": "dev-only-change-me-32-byte-secret-key",
		"MAIL_PROVIDER":     "smtp",
		"SMTP_ADDR":         "localhost:1025",
		"MAIL_FROM":         "Qafia <no-reply@qafia.local>",
	}
}

func mapGetenv(m map[string]string) func(string) string {
	return func(k string) string {
		return m[k]
	}
}

func TestLoadConfigValid(t *testing.T) {
	t.Run("development", func(t *testing.T) {
		cfg, err := LoadConfig(mapGetenv(validDevEnv()))
		if err != nil {
			t.Fatalf("expected valid dev config, got error: %v", err)
		}
		if cfg.AppEnv != "development" {
			t.Fatalf("AppEnv = %q, want development", cfg.AppEnv)
		}
		if len(cfg.AllowedOrigins) != 2 {
			t.Fatalf("AllowedOrigins len = %d, want 2", len(cfg.AllowedOrigins))
		}
		if cfg.GeminiModel != "gemini-2.5-flash" {
			t.Fatalf("GeminiModel default = %q, want gemini-2.5-flash", cfg.GeminiModel)
		}
	})

	t.Run("production", func(t *testing.T) {
		env := validDevEnv()
		env["APP_ENV"] = "production"
		env["COOKIE_SECURE"] = "true"
		env["MAIL_PROVIDER"] = "resend"
		env["SMTP_ADDR"] = ""
		env["RESEND_API_KEY"] = "re_test_12345"

		cfg, err := LoadConfig(mapGetenv(env))
		if err != nil {
			t.Fatalf("expected valid prod config, got error: %v", err)
		}
		if !cfg.CookieSecure {
			t.Fatal("expected CookieSecure=true")
		}
	})
}

func TestLoadConfigValidationFailures(t *testing.T) {
	cases := []struct {
		name      string
		mutate    func(map[string]string)
		wantInErr string
	}{
		{
			name:      "invalid APP_ENV",
			mutate:    func(m map[string]string) { m["APP_ENV"] = "local" },
			wantInErr: "APP_ENV",
		},
		{
			name:      "short JWT_ACCESS_SECRET",
			mutate:    func(m map[string]string) { m["JWT_ACCESS_SECRET"] = strings.Repeat("a", 31) },
			wantInErr: "JWT_ACCESS_SECRET",
		},
		{
			name: "production without COOKIE_SECURE",
			mutate: func(m map[string]string) {
				m["APP_ENV"] = "production"
				m["COOKIE_SECURE"] = "false"
			},
			wantInErr: "COOKIE_SECURE",
		},
		{
			name: "staging without COOKIE_SECURE",
			mutate: func(m map[string]string) {
				m["APP_ENV"] = "staging"
				m["COOKIE_SECURE"] = "false"
			},
			wantInErr: "COOKIE_SECURE",
		},
		{
			name:      "empty DATABASE_URL",
			mutate:    func(m map[string]string) { m["DATABASE_URL"] = "" },
			wantInErr: "DATABASE_URL",
		},
		{
			name:      "empty REDIS_URL",
			mutate:    func(m map[string]string) { m["REDIS_URL"] = "" },
			wantInErr: "REDIS_URL",
		},
		{
			name:      "invalid API_PORT",
			mutate:    func(m map[string]string) { m["API_PORT"] = "99999" },
			wantInErr: "API_PORT",
		},
		{
			name:      "invalid MAIL_PROVIDER",
			mutate:    func(m map[string]string) { m["MAIL_PROVIDER"] = "sendgrid" },
			wantInErr: "MAIL_PROVIDER",
		},
		{
			name:      "smtp missing SMTP_ADDR",
			mutate:    func(m map[string]string) { m["SMTP_ADDR"] = "" },
			wantInErr: "SMTP_ADDR",
		},
		{
			name: "resend missing RESEND_API_KEY",
			mutate: func(m map[string]string) {
				m["MAIL_PROVIDER"] = "resend"
				m["RESEND_API_KEY"] = ""
			},
			wantInErr: "RESEND_API_KEY",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := validDevEnv()
			tc.mutate(env)
			_, err := LoadConfig(mapGetenv(env))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantInErr)
			}
			if !strings.Contains(err.Error(), tc.wantInErr) {
				t.Fatalf("error %q does not mention %q", err.Error(), tc.wantInErr)
			}
		})
	}
}
