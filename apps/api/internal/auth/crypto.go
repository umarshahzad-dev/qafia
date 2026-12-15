// Package auth implements authentication, password hashing, JWT/refresh token handling,
// CSRF verification, and Huma auth middleware guards.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/argon2"
)

const (
	// AccessTokenTTL is the lifetime of short-lived HS256 access JWTs.
	AccessTokenTTL = 15 * time.Minute
	// RefreshTokenTTL is the lifetime of opaque DB-backed refresh tokens.
	RefreshTokenTTL = 7 * 24 * time.Hour

	argonTime    uint32 = 3
	argonMemory  uint32 = 64 * 1024
	argonThreads uint8  = 2
	argonSaltLen        = 16
	argonKeyLen  uint32 = 32
	refreshBytes        = 32
)

var (
	// ErrInvalidToken indicates an expired, malformed, or unverified JWT.
	ErrInvalidToken = errors.New("invalid token")

	dummyArgon2Hash = mustGenerateDummyHash()
)

func mustGenerateDummyHash() string {
	h, err := HashPassword("qafia-constant-time-dummy-password")
	if err != nil {
		panic(fmt.Errorf("init dummy password hash: %w", err))
	}
	return h
}

// AccessClaims defines the HS256 JWT payload issued by Qafia.
type AccessClaims struct {
	Role         string `json:"role"`
	TokenVersion int32  `json:"ver"`
	jwt.RegisteredClaims
}

// ParsedAccessToken holds verified claims extracted from an access JWT.
type ParsedAccessToken struct {
	UserID       uuid.UUID
	Role         string
	TokenVersion int32
}

// HashPassword hashes password with Argon2id using a random 16-byte salt and PHC encoding.
func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate argon2 salt: %w", err)
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64Salt := base64.RawStdEncoding.EncodeToString(salt)
	b64Hash := base64.RawStdEncoding.EncodeToString(hash)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads, b64Salt, b64Hash), nil
}

// VerifyPassword checks password against a PHC-encoded Argon2id hash in constant time.
func VerifyPassword(password, encodedHash string) (bool, error) {
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false, errors.New("malformed argon2id hash")
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errors.New("unsupported argon2 version")
	}

	mem, timeCost, threads, err := parseArgonParams(parts[3])
	if err != nil {
		return false, err
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return false, errors.New("invalid argon2 salt")
	}

	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expectedHash) == 0 || len(expectedHash) > 1024 {
		return false, errors.New("invalid argon2 hash digest")
	}

	keyLen := uint32(len(expectedHash))
	derived := argon2.IDKey([]byte(password), salt, timeCost, mem, threads, keyLen)
	return subtle.ConstantTimeCompare(derived, expectedHash) == 1, nil
}

// VerifyDummyPassword performs an Argon2id check against a dummy hash to prevent user-existence timing leaks.
func VerifyDummyPassword(password string) {
	_, _ = VerifyPassword(password, dummyArgon2Hash)
}

func parseArgonParams(raw string) (mem uint32, timeCost uint32, threads uint8, err error) {
	items := strings.Split(raw, ",")
	if len(items) != 3 {
		return 0, 0, 0, errors.New("invalid argon2 params")
	}
	var seenM, seenT, seenP bool
	for _, item := range items {
		k, v, ok := strings.Cut(item, "=")
		if !ok {
			return 0, 0, 0, errors.New("invalid argon2 param pair")
		}
		parsed, parseErr := strconv.ParseUint(v, 10, 32)
		if parseErr != nil {
			return 0, 0, 0, errors.New("invalid argon2 param integer")
		}
		switch k {
		case "m":
			if parsed == 0 || parsed > 1024*1024 {
				return 0, 0, 0, errors.New("argon2 memory out of range")
			}
			mem = uint32(parsed)
			seenM = true
		case "t":
			if parsed == 0 || parsed > 32 {
				return 0, 0, 0, errors.New("argon2 time out of range")
			}
			timeCost = uint32(parsed)
			seenT = true
		case "p":
			if parsed == 0 || parsed > 64 {
				return 0, 0, 0, errors.New("argon2 threads out of range")
			}
			threads = uint8(parsed)
			seenP = true
		default:
			return 0, 0, 0, errors.New("unknown argon2 param")
		}
	}
	if !seenM || !seenT || !seenP {
		return 0, 0, 0, errors.New("incomplete argon2 params")
	}
	return mem, timeCost, threads, nil
}

// SignAccessToken mints a 15-minute HS256 JWT containing sub, role, ver, iat, and exp.
func SignAccessToken(secret string, userID uuid.UUID, role string, tokenVersion int32, now time.Time) (string, error) {
	if len(secret) < 32 {
		return "", errors.New("jwt secret must be at least 32 bytes")
	}
	if userID == uuid.Nil {
		return "", errors.New("user id must not be nil")
	}
	if role == "" {
		return "", errors.New("role must not be empty")
	}
	claims := AccessClaims{
		Role:         role,
		TokenVersion: tokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(AccessTokenTTL)),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString([]byte(secret))
	if err != nil {
		return "", fmt.Errorf("sign jwt: %w", err)
	}
	return signed, nil
}

// ParseAccessToken verifies an HS256 access JWT and extracts ParsedAccessToken.
func ParseAccessToken(secret, tokenStr string, now time.Time) (ParsedAccessToken, error) {
	if len(secret) < 32 || strings.TrimSpace(tokenStr) == "" {
		return ParsedAccessToken{}, ErrInvalidToken
	}

	var claims AccessClaims
	parsed, err := jwt.ParseWithClaims(
		tokenStr,
		&claims,
		func(_ *jwt.Token) (any, error) {
			return []byte(secret), nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithTimeFunc(func() time.Time { return now }),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
	)
	if err != nil || !parsed.Valid {
		return ParsedAccessToken{}, ErrInvalidToken
	}

	userID, err := uuid.Parse(claims.Subject)
	if err != nil || userID == uuid.Nil {
		return ParsedAccessToken{}, ErrInvalidToken
	}
	if claims.Role == "" || claims.TokenVersion < 1 {
		return ParsedAccessToken{}, ErrInvalidToken
	}

	return ParsedAccessToken{
		UserID:       userID,
		Role:         claims.Role,
		TokenVersion: claims.TokenVersion,
	}, nil
}

// GenerateOpaqueToken produces a 32-byte cryptographically random base64url token and its SHA-256 hex digest.
func GenerateOpaqueToken() (rawToken string, tokenHash string, err error) {
	buf := make([]byte, refreshBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("generate opaque token: %w", err)
	}
	rawToken = base64.RawURLEncoding.EncodeToString(buf)
	return rawToken, HashToken(rawToken), nil
}

// GenerateRefreshToken produces a 32-byte cryptographically random base64url token and its SHA-256 hex digest.
func GenerateRefreshToken() (rawToken string, tokenHash string, err error) {
	return GenerateOpaqueToken()
}

// HashToken returns the lowercase SHA-256 hex digest of an opaque token.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
