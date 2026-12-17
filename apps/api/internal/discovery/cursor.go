package discovery

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

const (
	forYouPhaseHot     = "hot"
	forYouPhaseArchive = "archive"

	exploreSortPopular = "popular"
	exploreSortRecent  = "recent"

	cursorScopeWriters = "writers"
	cursorScopeSearch  = "search"
)

// ForYouCursor encodes stable anchor-pinned keyset pagination state for GET /feeds/for-you.
type ForYouCursor struct {
	Anchor time.Time  `json:"anchor"`
	Phase  string     `json:"phase"`
	Score  *float64   `json:"score,omitempty"`
	TS     *time.Time `json:"ts,omitempty"`
	ID     *uuid.UUID `json:"id,omitempty"`
}

// ExploreCursor encodes sort-specific keyset pagination state for GET /explore.
type ExploreCursor struct {
	Sort   string     `json:"sort"`
	Anchor *time.Time `json:"anchor,omitempty"`
	Score  *float64   `json:"score,omitempty"`
	TS     *time.Time `json:"ts,omitempty"`
	ID     uuid.UUID  `json:"id"`
}

// ScoreIDCursor encodes scoped (score, id) keyset pagination state for writers and search.
type ScoreIDCursor struct {
	Scope string    `json:"scope"`
	Type  string    `json:"type,omitempty"`
	Score float64   `json:"score"`
	ID    uuid.UUID `json:"id"`
}

func encodeBase64JSON(v any) string {
	raw, _ := json.Marshal(v)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeBase64JSON(raw string, dst any) *platform.ErrorResponse {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(trimmed)
	if err != nil {
		return platform.BadRequest("Invalid pagination cursor.")
	}
	if err := json.Unmarshal(decoded, dst); err != nil {
		return platform.BadRequest("Invalid pagination cursor.")
	}
	return nil
}

// EncodeForYouCursor serializes a ForYouCursor into an opaque base64url string.
func EncodeForYouCursor(c ForYouCursor) string {
	c.Anchor = c.Anchor.UTC()
	if c.TS != nil {
		ts := c.TS.UTC()
		c.TS = &ts
	}
	return encodeBase64JSON(c)
}

// DecodeForYouCursor validates and decodes a For You pagination cursor.
func DecodeForYouCursor(raw string) (*ForYouCursor, *platform.ErrorResponse) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var c ForYouCursor
	if errResp := decodeBase64JSON(raw, &c); errResp != nil {
		return nil, errResp
	}
	if c.Anchor.IsZero() {
		return nil, platform.BadRequest("Invalid pagination cursor.")
	}
	c.Anchor = c.Anchor.UTC()

	switch c.Phase {
	case forYouPhaseHot:
		if c.Score == nil || math.IsNaN(*c.Score) || math.IsInf(*c.Score, 0) {
			return nil, platform.BadRequest("Invalid pagination cursor.")
		}
		if c.ID == nil || *c.ID == uuid.Nil {
			return nil, platform.BadRequest("Invalid pagination cursor.")
		}
	case forYouPhaseArchive:
		hasTS := c.TS != nil && !c.TS.IsZero()
		hasID := c.ID != nil && *c.ID != uuid.Nil
		if hasTS != hasID {
			return nil, platform.BadRequest("Invalid pagination cursor.")
		}
		if hasTS {
			ts := c.TS.UTC()
			c.TS = &ts
		}
	default:
		return nil, platform.BadRequest("Invalid pagination cursor.")
	}
	return &c, nil
}

// EncodeExploreCursor serializes an ExploreCursor into an opaque base64url string.
func EncodeExploreCursor(c ExploreCursor) string {
	if c.Anchor != nil {
		a := c.Anchor.UTC()
		c.Anchor = &a
	}
	if c.TS != nil {
		ts := c.TS.UTC()
		c.TS = &ts
	}
	return encodeBase64JSON(c)
}

// DecodeExploreCursor validates and decodes an Explore cursor matching expectedSort.
func DecodeExploreCursor(raw, expectedSort string) (*ExploreCursor, *platform.ErrorResponse) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var c ExploreCursor
	if errResp := decodeBase64JSON(raw, &c); errResp != nil {
		return nil, errResp
	}
	if c.Sort != expectedSort || c.ID == uuid.Nil {
		return nil, platform.BadRequest("Invalid pagination cursor.")
	}
	switch expectedSort {
	case exploreSortPopular:
		if c.Anchor == nil || c.Anchor.IsZero() || c.Score == nil || math.IsNaN(*c.Score) || math.IsInf(*c.Score, 0) {
			return nil, platform.BadRequest("Invalid pagination cursor.")
		}
		a := c.Anchor.UTC()
		c.Anchor = &a
	case exploreSortRecent:
		if c.TS == nil || c.TS.IsZero() {
			return nil, platform.BadRequest("Invalid pagination cursor.")
		}
		ts := c.TS.UTC()
		c.TS = &ts
	default:
		return nil, platform.BadRequest("Invalid pagination cursor.")
	}
	return &c, nil
}

// EncodeScoreIDCursor serializes a ScoreIDCursor into an opaque base64url string.
func EncodeScoreIDCursor(c ScoreIDCursor) string {
	return encodeBase64JSON(c)
}

// DecodeScoreIDCursor validates and decodes a ScoreIDCursor matching expectedScope and expectedType.
func DecodeScoreIDCursor(raw, expectedScope, expectedType string) (*ScoreIDCursor, *platform.ErrorResponse) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var c ScoreIDCursor
	if errResp := decodeBase64JSON(raw, &c); errResp != nil {
		return nil, errResp
	}
	if c.Scope != expectedScope || c.ID == uuid.Nil || math.IsNaN(c.Score) || math.IsInf(c.Score, 0) {
		return nil, platform.BadRequest("Invalid pagination cursor.")
	}
	if expectedType != "" && c.Type != expectedType {
		return nil, platform.BadRequest("Invalid pagination cursor.")
	}
	return &c, nil
}
