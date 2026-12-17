package platform

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	// SSETicketTTL is the single-use lifetime of an SSE connection ticket.
	SSETicketTTL = 30 * time.Second
	// SSETicketTTLSeconds is the numeric ticket lifetime returned in API responses.
	SSETicketTTLSeconds = 30
	// DefaultSSEHeartbeat is the interval between `: ping` SSE keepalive comments.
	DefaultSSEHeartbeat = 25 * time.Second

	sseTicketBytes           = 32
	sseTicketKeyPrefix       = "sse:ticket:"
	sseUserChannelPrefix     = "events:user:"
	sseControlSessionRevoked = "session_revoked"
)

// SSEEvent represents a realtime event published over Redis Pub/Sub to a user's SSE stream.
type SSEEvent struct {
	ID    string          `json:"id,omitempty"`
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// SSEBroker manages single-use SSE tickets, Redis Pub/Sub event publishing, and live HTTP streaming.
type SSEBroker struct {
	redis     *redis.Client
	logger    *slog.Logger
	heartbeat time.Duration
}

// NewSSEBroker constructs an SSEBroker backed by Redis Pub/Sub.
func NewSSEBroker(redisClient *redis.Client, logger *slog.Logger) *SSEBroker {
	if logger == nil {
		logger = NewLogger(nil)
	}
	return &SSEBroker{
		redis:     redisClient,
		logger:    logger,
		heartbeat: DefaultSSEHeartbeat,
	}
}

// WithHeartbeat overrides the SSE keepalive ping interval (used in tests).
func (b *SSEBroker) WithHeartbeat(interval time.Duration) *SSEBroker {
	if b != nil && interval > 0 {
		b.heartbeat = interval
	}
	return b
}

// UserEventsChannel returns the Redis Pub/Sub channel name for userID.
func UserEventsChannel(userID uuid.UUID) string {
	return sseUserChannelPrefix + userID.String()
}

// IssueTicket mints a single-use 30-second opaque base64url ticket bound to userID in Redis.
func (b *SSEBroker) IssueTicket(ctx context.Context, userID uuid.UUID) (string, int, *ErrorResponse) {
	if b == nil || b.redis == nil {
		return "", 0, ServiceUnavailable("Realtime service unavailable.")
	}
	if userID == uuid.Nil {
		return "", 0, Unauthorized(CodeUnauthenticated, "Authentication required.")
	}

	raw := make([]byte, sseTicketBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", 0, Internal(fmt.Errorf("generate sse ticket: %w", err))
	}
	ticket := base64.RawURLEncoding.EncodeToString(raw)

	if err := b.redis.Set(ctx, sseTicketKey(ticket), userID.String(), SSETicketTTL).Err(); err != nil {
		b.logger.Warn("sse_ticket_issue_failed",
			"user_id", userID.String(),
			"request_id", RequestIDFromContext(ctx),
			"error", err,
		)
		return "", 0, ServiceUnavailable("Realtime service unavailable.")
	}

	return ticket, SSETicketTTLSeconds, nil
}

// RedeemTicket atomically consumes a single-use SSE ticket via Redis GETDEL and returns its userID.
func (b *SSEBroker) RedeemTicket(ctx context.Context, ticket string) (uuid.UUID, *ErrorResponse) {
	if b == nil || b.redis == nil {
		return uuid.Nil, ServiceUnavailable("Realtime service unavailable.")
	}
	trimmed := strings.TrimSpace(ticket)
	if trimmed == "" || len(trimmed) < 16 || len(trimmed) > 128 {
		return uuid.Nil, Unauthorized(CodeUnauthenticated, "Invalid or expired stream ticket.")
	}

	val, err := b.redis.GetDel(ctx, sseTicketKey(trimmed)).Result()
	if errors.Is(err, redis.Nil) {
		return uuid.Nil, Unauthorized(CodeUnauthenticated, "Invalid or expired stream ticket.")
	}
	if err != nil {
		b.logger.Warn("sse_ticket_redeem_failed",
			"request_id", RequestIDFromContext(ctx),
			"error", err,
		)
		return uuid.Nil, ServiceUnavailable("Realtime service unavailable.")
	}

	userID, parseErr := uuid.Parse(strings.TrimSpace(val))
	if parseErr != nil || userID == uuid.Nil {
		return uuid.Nil, Unauthorized(CodeUnauthenticated, "Invalid or expired stream ticket.")
	}
	return userID, nil
}

// PublishEvent serializes ev and publishes it to userID's Redis Pub/Sub channel.
func (b *SSEBroker) PublishEvent(ctx context.Context, userID uuid.UUID, ev SSEEvent) error {
	if b == nil || b.redis == nil {
		return errors.New("sse broker is not initialized")
	}
	if userID == uuid.Nil {
		return errors.New("user id must not be nil")
	}
	eventName := sanitizeSSELineValue(ev.Event)
	if eventName == "" {
		return errors.New("sse event name must not be empty")
	}
	ev.Event = eventName
	ev.ID = sanitizeSSELineValue(ev.ID)

	payload, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("marshal sse event: %w", err)
	}
	if err := b.redis.Publish(ctx, UserEventsChannel(userID), payload).Err(); err != nil {
		return fmt.Errorf("publish sse event: %w", err)
	}
	return nil
}

// RevokeUserStream publishes a control message that immediately closes active SSE streams for userID.
func (b *SSEBroker) RevokeUserStream(ctx context.Context, userID uuid.UUID) error {
	return b.PublishEvent(ctx, userID, SSEEvent{
		Event: sseControlSessionRevoked,
	})
}

// StreamHandler returns the raw HTTP handler for GET /api/v1/events/stream?ticket=<ticket>.
func (b *SSEBroker) StreamHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if b == nil || b.redis == nil {
			WriteJSONError(w, r, http.StatusServiceUnavailable, CodeServiceUnavailable, "Realtime service unavailable.")
			return
		}

		ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
		userID, errResp := b.RedeemTicket(r.Context(), ticket)
		if errResp != nil {
			WriteJSONError(w, r, errResp.GetStatus(), errResp.ErrorBody.Code, errResp.Error())
			return
		}

		pubsub := b.redis.Subscribe(r.Context(), UserEventsChannel(userID))
		defer func() {
			_ = pubsub.Close()
		}()
		if _, err := pubsub.Receive(r.Context()); err != nil {
			b.logger.Warn("sse_subscribe_failed",
				"user_id", userID.String(),
				"request_id", RequestIDFromContext(r.Context()),
				"error", err,
			)
			WriteJSONError(w, r, http.StatusServiceUnavailable, CodeServiceUnavailable, "Realtime service unavailable.")
			return
		}

		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache, no-transform")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)

		rc := http.NewResponseController(w)
		if _, err := io.WriteString(w, ": connected\n\n"); err != nil {
			return
		}
		if err := rc.Flush(); err != nil {
			return
		}

		heartbeat := b.heartbeat
		if heartbeat <= 0 {
			heartbeat = DefaultSSEHeartbeat
		}
		ticker := time.NewTicker(heartbeat)
		defer ticker.Stop()

		msgCh := pubsub.Channel()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
				if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
					return
				}
				if err := rc.Flush(); err != nil {
					return
				}
			case msg, ok := <-msgCh:
				if !ok {
					return
				}
				var ev SSEEvent
				if err := json.Unmarshal([]byte(msg.Payload), &ev); err != nil {
					b.logger.Warn("sse_invalid_pubsub_payload",
						"user_id", userID.String(),
						"error", err,
					)
					continue
				}
				if ev.Event == sseControlSessionRevoked {
					return
				}
				if err := writeSSEFrame(w, ev); err != nil {
					return
				}
				if err := rc.Flush(); err != nil {
					return
				}
			}
		}
	}
}

func writeSSEFrame(w io.Writer, ev SSEEvent) error {
	eventName := sanitizeSSELineValue(ev.Event)
	if eventName == "" {
		return nil
	}
	id := sanitizeSSELineValue(ev.ID)

	var buf bytes.Buffer
	if id != "" {
		buf.WriteString("id: ")
		buf.WriteString(id)
		buf.WriteByte('\n')
	}
	buf.WriteString("event: ")
	buf.WriteString(eventName)
	buf.WriteByte('\n')

	buf.WriteString("data: ")
	if len(bytes.TrimSpace(ev.Data)) == 0 {
		buf.WriteString("{}")
	} else {
		var compacted bytes.Buffer
		if err := json.Compact(&compacted, ev.Data); err != nil {
			return fmt.Errorf("compact sse data: %w", err)
		}
		buf.Write(compacted.Bytes())
	}
	buf.WriteString("\n\n")

	_, err := w.Write(buf.Bytes())
	return err
}

func sseTicketKey(ticket string) string {
	return sseTicketKeyPrefix + ticket
}

func sanitizeSSELineValue(raw string) string {
	cleaned := strings.TrimSpace(raw)
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, cleaned)
}
