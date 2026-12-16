package poems

import (
	"time"

	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

const (
	// DefaultPageLimit is the default cursor page size when limit is omitted.
	DefaultPageLimit = platform.DefaultPageLimit
	// MaxPageLimit is the hard upper bound for cursor pagination across list endpoints.
	MaxPageLimit = platform.MaxPageLimit
)

// PaginationDTO represents standard cursor pagination metadata in list responses.
type PaginationDTO = platform.PaginationDTO

// Cursor holds the decoded timestamp and UUIDv7 tie-breaker for keyset pagination.
type Cursor = platform.Cursor

// EncodeCursor serializes a (timestamp, id) pair into an opaque base64url token.
func EncodeCursor(ts time.Time, id uuid.UUID) string {
	return platform.EncodeCursor(ts, id)
}

// DecodeCursor validates and decodes an opaque base64url pagination cursor.
func DecodeCursor(raw string) (*Cursor, *platform.ErrorResponse) {
	return platform.DecodeCursor(raw)
}

// ValidatePageLimit validates an explicit page limit (1..50).
func ValidatePageLimit(limit int) (int32, *platform.ErrorResponse) {
	return platform.ValidatePageLimit(limit)
}
