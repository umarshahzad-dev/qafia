package platform

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	// DefaultPageLimit is the default cursor page size when limit is omitted.
	DefaultPageLimit = 20
	// MaxPageLimit is the hard upper bound for cursor pagination across list endpoints.
	MaxPageLimit = 50
)

// PaginationDTO represents standard cursor pagination metadata in list responses.
type PaginationDTO struct {
	NextCursor string `json:"nextCursor,omitempty" doc:"Opaque base64url cursor for fetching the next page"`
	HasMore    bool   `json:"hasMore" doc:"Whether additional items exist after this page"`
}

// Cursor holds the decoded timestamp and UUIDv7 tie-breaker for keyset pagination.
type Cursor struct {
	Timestamp time.Time
	ID        uuid.UUID
}

type cursorPayload struct {
	TS string `json:"ts"`
	ID string `json:"id"`
}

// EncodeCursor serializes a (timestamp, id) pair into an opaque base64url token.
func EncodeCursor(ts time.Time, id uuid.UUID) string {
	raw, _ := json.Marshal(cursorPayload{
		TS: ts.UTC().Format(time.RFC3339Nano),
		ID: id.String(),
	})
	return base64.RawURLEncoding.EncodeToString(raw)
}

// DecodeCursor validates and decodes an opaque base64url pagination cursor.
func DecodeCursor(raw string) (*Cursor, *ErrorResponse) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, BadRequest("Invalid pagination cursor.")
	}
	var payload cursorPayload
	if err := json.Unmarshal(decoded, &payload); err != nil {
		return nil, BadRequest("Invalid pagination cursor.")
	}
	ts, err := time.Parse(time.RFC3339Nano, payload.TS)
	if err != nil || ts.IsZero() {
		return nil, BadRequest("Invalid pagination cursor.")
	}
	id, err := uuid.Parse(payload.ID)
	if err != nil || id == uuid.Nil {
		return nil, BadRequest("Invalid pagination cursor.")
	}
	return &Cursor{
		Timestamp: ts.UTC(),
		ID:        id,
	}, nil
}

// ValidatePageLimit validates an explicit page limit (1..50).
func ValidatePageLimit(limit int) (int32, *ErrorResponse) {
	if limit < 1 || limit > MaxPageLimit {
		return 0, ValidationError("One or more fields are invalid.", map[string][]string{
			"limit": {"Must be between 1 and 50."},
		})
	}
	return int32(limit), nil
}
