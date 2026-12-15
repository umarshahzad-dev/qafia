// Package platform provides configuration, error handling, HTTP middleware,
// observability, datastore pools, S3, mail, and server wiring for Qafia.
package platform

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Config holds validated runtime configuration loaded from environment variables.
type Config struct {
	AppEnv          string
	APIPort         string
	AppBaseURL      string
	AllowedOrigins  []string
	CookieSecure    bool
	DatabaseURL     string
	RedisURL        string
	JWTAccessSecret string
	GoogleClientID  string

	S3Endpoint      string
	S3Region        string
	S3Bucket        string
	S3AccessKey     string
	S3SecretKey     string
	S3PublicBaseURL string

	MailProvider string
	SMTPAddr     string
	ResendAPIKey string
	MailFrom     string

	GeminiAPIKey string
	GeminiModel  string
}

// LoadConfig loads and validates Config using os.Getenv.
func LoadConfig(getenv func(string) string) (Config, error) {
	var cookieSecure bool
	if raw := strings.TrimSpace(getenv("COOKIE_SECURE")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("invalid COOKIE_SECURE %q: %w", raw, err)
		}
		cookieSecure = parsed
	}

	s3Region := strings.TrimSpace(getenv("S3_REGION"))
	if s3Region == "" {
		s3Region = "us-east-1"
	}

	geminiModel := strings.TrimSpace(getenv("GEMINI_MODEL"))
	if geminiModel == "" {
		geminiModel = "gemini-2.5-flash"
	}

	cfg := Config{
		AppEnv:          strings.TrimSpace(getenv("APP_ENV")),
		APIPort:         strings.TrimSpace(getenv("API_PORT")),
		AppBaseURL:      strings.TrimSpace(getenv("APP_BASE_URL")),
		AllowedOrigins:  parseCSV(getenv("ALLOWED_ORIGINS")),
		CookieSecure:    cookieSecure,
		DatabaseURL:     strings.TrimSpace(getenv("DATABASE_URL")),
		RedisURL:        strings.TrimSpace(getenv("REDIS_URL")),
		JWTAccessSecret: getenv("JWT_ACCESS_SECRET"),
		GoogleClientID:  strings.TrimSpace(getenv("GOOGLE_CLIENT_ID")),
		S3Endpoint:      strings.TrimSpace(getenv("S3_ENDPOINT")),
		S3Region:        s3Region,
		S3Bucket:        strings.TrimSpace(getenv("S3_BUCKET")),
		S3AccessKey:     strings.TrimSpace(getenv("S3_ACCESS_KEY")),
		S3SecretKey:     strings.TrimSpace(getenv("S3_SECRET_KEY")),
		S3PublicBaseURL: strings.TrimSpace(getenv("S3_PUBLIC_BASE_URL")),
		MailProvider:    strings.TrimSpace(getenv("MAIL_PROVIDER")),
		SMTPAddr:        strings.TrimSpace(getenv("SMTP_ADDR")),
		ResendAPIKey:    strings.TrimSpace(getenv("RESEND_API_KEY")),
		MailFrom:        strings.TrimSpace(getenv("MAIL_FROM")),
		GeminiAPIKey:    strings.TrimSpace(getenv("GEMINI_API_KEY")),
		GeminiModel:     geminiModel,
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate enforces fail-fast startup invariants across all required fields.
func (c Config) Validate() error {
	var errs []error

	switch c.AppEnv {
	case "development", "staging", "production":
	default:
		errs = append(errs, fmt.Errorf("APP_ENV must be one of development, staging, production (got %q)", c.AppEnv))
	}

	port, err := strconv.Atoi(c.APIPort)
	if err != nil || port < 1 || port > 65535 {
		errs = append(errs, fmt.Errorf("API_PORT must be an integer between 1 and 65535 (got %q)", c.APIPort))
	}

	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL must not be empty"))
	}

	if c.RedisURL == "" {
		errs = append(errs, errors.New("REDIS_URL must not be empty"))
	}

	if len(c.JWTAccessSecret) < 32 {
		errs = append(errs, fmt.Errorf("JWT_ACCESS_SECRET must be at least 32 bytes (got %d)", len(c.JWTAccessSecret)))
	}

	if c.AppEnv != "development" && !c.CookieSecure {
		errs = append(errs, fmt.Errorf("COOKIE_SECURE must be true when APP_ENV=%s", c.AppEnv))
	}

	switch c.MailProvider {
	case "smtp":
		if c.SMTPAddr == "" {
			errs = append(errs, errors.New("SMTP_ADDR must not be empty when MAIL_PROVIDER=smtp"))
		}
	case "resend":
		if c.ResendAPIKey == "" {
			errs = append(errs, errors.New("RESEND_API_KEY must not be empty when MAIL_PROVIDER=resend"))
		}
	default:
		errs = append(errs, fmt.Errorf("MAIL_PROVIDER must be smtp or resend (got %q)", c.MailProvider))
	}

	return errors.Join(errs...)
}

func parseCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
