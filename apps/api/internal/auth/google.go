package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"google.golang.org/api/idtoken"
)

// GoogleClaims holds verified identity claims extracted from a Google ID token.
type GoogleClaims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	IssuedAt      time.Time
}

// GoogleTokenVerifier validates Google OIDC ID tokens against the configured client ID.
type GoogleTokenVerifier interface {
	VerifyIDToken(ctx context.Context, idToken, audience string) (GoogleClaims, error)
}

// IDTokenVerifier verifies Google OIDC ID tokens using Google's public JWKS.
type IDTokenVerifier struct{}

// NewIDTokenVerifier constructs an IDTokenVerifier.
func NewIDTokenVerifier() *IDTokenVerifier {
	return &IDTokenVerifier{}
}

// VerifyIDToken validates idToken against audience using google.golang.org/api/idtoken.
func (v *IDTokenVerifier) VerifyIDToken(ctx context.Context, idToken, audience string) (GoogleClaims, error) {
	if strings.TrimSpace(idToken) == "" {
		return GoogleClaims{}, errors.New("google id token must not be empty")
	}
	if strings.TrimSpace(audience) == "" {
		return GoogleClaims{}, errors.New("google client id must not be empty")
	}

	payload, err := idtoken.Validate(ctx, idToken, audience)
	if err != nil {
		return GoogleClaims{}, fmt.Errorf("validate google id token: %w", err)
	}

	sub := strings.TrimSpace(payload.Subject)
	if sub == "" {
		return GoogleClaims{}, errors.New("google id token missing sub")
	}

	email, _ := payload.Claims["email"].(string)
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return GoogleClaims{}, errors.New("google id token missing email")
	}

	var emailVerified bool
	switch raw := payload.Claims["email_verified"].(type) {
	case bool:
		emailVerified = raw
	case string:
		emailVerified = strings.EqualFold(strings.TrimSpace(raw), "true")
	}

	name, _ := payload.Claims["name"].(string)
	var issuedAt time.Time
	if payload.IssuedAt > 0 {
		issuedAt = time.Unix(payload.IssuedAt, 0).UTC()
	}

	return GoogleClaims{
		Subject:       sub,
		Email:         email,
		EmailVerified: emailVerified,
		Name:          strings.TrimSpace(name),
		IssuedAt:      issuedAt,
	}, nil
}
