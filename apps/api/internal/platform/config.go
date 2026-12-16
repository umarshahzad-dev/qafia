// Package platform provides configuration, error handling, HTTP middleware,
// observability, datastore pools, S3, mail, and server wiring for Qafia.
package platform

import (
	"errors"
	"fmt"
	"net/mail"
	"net/url"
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

	S3Endpoint        string
	S3PresignEndpoint string
	S3Region          string
	S3Bucket          string
	S3AccessKey       string
	S3SecretKey       string
	S3PublicBaseURL   string

	MailProvider string
	SMTPAddr     string
	ResendAPIKey string
	MailFrom     string

	GeminiAPIKey string
	GeminiModel  string
}

// LoadConfig loads and validates API Config using getenv.
func LoadConfig(getenv func(string) string) (Config, error) {
	cfg, err := loadRawConfig(getenv)
	if err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// LoadWorkerConfig loads and validates worker-scoped Config using getenv.
func LoadWorkerConfig(getenv func(string) string) (Config, error) {
	cfg, err := loadRawConfig(getenv)
	if err != nil {
		return Config{}, err
	}
	if err := cfg.ValidateWorker(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func loadRawConfig(getenv func(string) string) (Config, error) {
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

	return Config{
		AppEnv:          strings.TrimSpace(getenv("APP_ENV")),
		APIPort:         strings.TrimSpace(getenv("API_PORT")),
		AppBaseURL:      strings.TrimSpace(getenv("APP_BASE_URL")),
		AllowedOrigins:  parseCSV(getenv("ALLOWED_ORIGINS")),
		CookieSecure:    cookieSecure,
		DatabaseURL:     strings.TrimSpace(getenv("DATABASE_URL")),
		RedisURL:        strings.TrimSpace(getenv("REDIS_URL")),
		JWTAccessSecret: getenv("JWT_ACCESS_SECRET"),
		GoogleClientID:  strings.TrimSpace(getenv("GOOGLE_CLIENT_ID")),
		S3Endpoint:        strings.TrimSpace(getenv("S3_ENDPOINT")),
		S3PresignEndpoint: strings.TrimSpace(getenv("S3_PRESIGN_ENDPOINT")),
		S3Region:          s3Region,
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
	}, nil
}

// Validate enforces fail-fast startup invariants across all required API fields.
func (c Config) Validate() error {
	var errs []error

	if err := c.validateAppEnv(); err != nil {
		errs = append(errs, err)
	}

	port, err := strconv.Atoi(c.APIPort)
	if err != nil || port < 1 || port > 65535 {
		errs = append(errs, fmt.Errorf("API_PORT must be an integer between 1 and 65535 (got %q)", c.APIPort))
	}

	errs = append(errs, c.validateDatastores()...)

	if len(c.JWTAccessSecret) < 32 {
		errs = append(errs, fmt.Errorf("JWT_ACCESS_SECRET must be at least 32 bytes (got %d)", len(c.JWTAccessSecret)))
	}

	if c.AppEnv != "development" && !c.CookieSecure {
		errs = append(errs, fmt.Errorf("COOKIE_SECURE must be true when APP_ENV=%s", c.AppEnv))
	}

	if c.S3PresignEndpoint != "" && !isValidHTTPURL(c.S3PresignEndpoint) {
		errs = append(errs, fmt.Errorf("S3_PRESIGN_ENDPOINT must be a valid http(s) URL (got %q)", c.S3PresignEndpoint))
	}

	errs = append(errs, c.validateMail()...)

	return errors.Join(errs...)
}

// ValidateWorker enforces fail-fast startup invariants for worker-scoped fields.
func (c Config) ValidateWorker() error {
	var errs []error

	if err := c.validateAppEnv(); err != nil {
		errs = append(errs, err)
	}

	if !isValidHTTPURL(c.AppBaseURL) {
		errs = append(errs, fmt.Errorf("APP_BASE_URL must be a valid http(s) URL (got %q)", c.AppBaseURL))
	}

	errs = append(errs, c.validateDatastores()...)

	if c.S3Bucket == "" {
		errs = append(errs, errors.New("S3_BUCKET must not be empty"))
	}
	if c.S3Region == "" {
		errs = append(errs, errors.New("S3_REGION must not be empty"))
	}
	if c.S3PresignEndpoint != "" && !isValidHTTPURL(c.S3PresignEndpoint) {
		errs = append(errs, fmt.Errorf("S3_PRESIGN_ENDPOINT must be a valid http(s) URL (got %q)", c.S3PresignEndpoint))
	}

	errs = append(errs, c.validateMail()...)

	if c.MailFrom == "" {
		errs = append(errs, errors.New("MAIL_FROM must not be empty"))
	} else if _, err := mail.ParseAddress(c.MailFrom); err != nil {
		errs = append(errs, fmt.Errorf("MAIL_FROM must be a valid email address: %w", err))
	}

	return errors.Join(errs...)
}

func (c Config) validateAppEnv() error {
	switch c.AppEnv {
	case "development", "staging", "production":
		return nil
	default:
		return fmt.Errorf("APP_ENV must be one of development, staging, production (got %q)", c.AppEnv)
	}
}

func (c Config) validateDatastores() []error {
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL must not be empty"))
	}
	if c.RedisURL == "" {
		errs = append(errs, errors.New("REDIS_URL must not be empty"))
	}
	return errs
}

func (c Config) validateMail() []error {
	var errs []error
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
	return errs
}

func isValidHTTPURL(raw string) bool {
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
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
