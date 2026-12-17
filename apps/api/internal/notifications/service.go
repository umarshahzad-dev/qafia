// Package notifications implements persistent user notifications, 24h anti-spam deduplication,
// per-type preferences, 90-day retention cleanup, and Redis Pub/Sub SSE delivery.
package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

const (
	// TypePoemLiked notifies a poem author when someone likes their poem.
	TypePoemLiked = "poem_liked"
	// TypeCommentCreated notifies a poem author when someone comments on their poem.
	TypeCommentCreated = "comment_created"
	// TypeCommentReplied notifies a comment author when someone replies to their comment.
	TypeCommentReplied = "comment_replied"
	// TypeCommentLiked notifies a comment author when someone likes their comment.
	TypeCommentLiked = "comment_liked"
	// TypePoemReposted notifies a poem author when someone reposts their poem.
	TypePoemReposted = "poem_reposted"
	// TypeUserFollowed notifies a user when someone follows them.
	TypeUserFollowed = "user_followed"
	// TypeAIJobCompleted notifies a user when an async AI job finishes.
	TypeAIJobCompleted = "ai_job_completed"

	// TargetPoem identifies a poem target entity.
	TargetPoem = "poem"
	// TargetComment identifies a comment target entity.
	TargetComment = "comment"
	// TargetUser identifies a user target entity.
	TargetUser = "user"
	// TargetAIJob identifies an AI job target entity.
	TargetAIJob = "ai_job"

	dedupeTTL = 24 * time.Hour
)

// Emitter defines the narrow cross-module interface used by social and AI services to emit notifications.
type Emitter interface {
	Emit(ctx context.Context, in EmitInput) error
}

// EmitInput captures the payload required to emit a persistent and realtime notification.
type EmitInput struct {
	RecipientID uuid.UUID
	ActorID     *uuid.UUID
	Type        string
	TargetType  string
	TargetID    uuid.UUID
	Metadata    NotificationMetadataDTO
}

// NotificationActorDTO represents the public profile summary of a notification's actor.
type NotificationActorDTO struct {
	ID          uuid.UUID `json:"id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"displayName"`
	AvatarURL   *string   `json:"avatarUrl,omitempty"`
}

// NotificationMetadataDTO holds structured context metadata attached to a notification.
type NotificationMetadataDTO struct {
	PoemID    *uuid.UUID `json:"poemId,omitempty"`
	PoemTitle *string    `json:"poemTitle,omitempty"`
	JobType   *string    `json:"jobType,omitempty"`
}

// NotificationDTO represents a notification item returned by REST endpoints and SSE frames.
type NotificationDTO struct {
	ID         uuid.UUID               `json:"id"`
	Type       string                  `json:"type" enum:"poem_liked,comment_created,comment_replied,comment_liked,poem_reposted,user_followed,ai_job_completed"`
	Actor      *NotificationActorDTO   `json:"actor,omitempty"`
	TargetType string                  `json:"targetType" enum:"poem,comment,user,ai_job"`
	TargetID   uuid.UUID               `json:"targetId"`
	Metadata   NotificationMetadataDTO `json:"metadata"`
	ReadAt     *time.Time              `json:"readAt,omitempty"`
	CreatedAt  time.Time               `json:"createdAt"`
}

// MarkNotificationReadDTO represents the response payload for POST /notifications/{notificationId}/read.
type MarkNotificationReadDTO struct {
	Notification NotificationDTO `json:"notification"`
	UnreadCount  int32           `json:"unreadCount"`
}

// MarkAllNotificationsReadDTO represents the response payload for POST /notifications/read-all.
type MarkAllNotificationsReadDTO struct {
	MarkedCount int32 `json:"markedCount"`
	UnreadCount int32 `json:"unreadCount"`
}

// NotificationPreferencesDTO represents the user's per-type notification preference toggles.
type NotificationPreferencesDTO struct {
	PoemLiked      bool `json:"poemLiked"`
	CommentCreated bool `json:"commentCreated"`
	CommentReplied bool `json:"commentReplied"`
	CommentLiked   bool `json:"commentLiked"`
	PoemReposted   bool `json:"poemReposted"`
	UserFollowed   bool `json:"userFollowed"`
	AIJobCompleted bool `json:"aiJobCompleted"`
}

// UpdatePreferencesInput captures partial preference updates for PATCH /notifications/preferences.
type UpdatePreferencesInput struct {
	PoemLiked      *bool `json:"poemLiked,omitempty"`
	CommentCreated *bool `json:"commentCreated,omitempty"`
	CommentReplied *bool `json:"commentReplied,omitempty"`
	CommentLiked   *bool `json:"commentLiked,omitempty"`
	PoemReposted   *bool `json:"poemReposted,omitempty"`
	UserFollowed   *bool `json:"userFollowed,omitempty"`
	AIJobCompleted *bool `json:"aiJobCompleted,omitempty"`
}

// SSETicketDTO represents the single-use SSE ticket response for POST /events/ticket.
type SSETicketDTO struct {
	Ticket    string `json:"ticket"`
	ExpiresIn int    `json:"expiresIn"`
}

// ListInput holds cursor pagination parameters for listing notifications.
type ListInput struct {
	Limit  int
	Cursor string
}

// NotificationListResult bundles a cursor-paginated notification slice and unread count.
type NotificationListResult struct {
	Items       []NotificationDTO
	UnreadCount int32
	Pagination  platform.PaginationDTO
}

// Service implements notification emission, listing, read tracking, preferences, SSE tickets, and cleanup.
type Service struct {
	queries         db.Querier
	redis           *redis.Client
	sseBroker       *platform.SSEBroker
	s3PublicBaseURL string
	logger          *slog.Logger
}

// NewService constructs a notifications Service.
func NewService(
	queries db.Querier,
	redisClient *redis.Client,
	sseBroker *platform.SSEBroker,
	s3PublicBaseURL string,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = platform.NewLogger(nil)
	}
	return &Service{
		queries:         queries,
		redis:           redisClient,
		sseBroker:       sseBroker,
		s3PublicBaseURL: strings.TrimRight(strings.TrimSpace(s3PublicBaseURL), "/"),
		logger:          logger,
	}
}

// Emit persists and broadcasts a notification when allowed by self-action, block, preference, and 24h dedupe rules.
func (s *Service) Emit(ctx context.Context, in EmitInput) error {
	if s == nil || s.queries == nil {
		return errors.New("notifications service is not initialized")
	}
	if in.RecipientID == uuid.Nil || in.TargetID == uuid.Nil {
		return errors.New("recipientId and targetId must be non-nil")
	}
	if !isValidNotificationType(in.Type) {
		return fmt.Errorf("invalid notification type %q", in.Type)
	}
	if !isValidTargetType(in.TargetType) {
		return fmt.Errorf("invalid notification target type %q", in.TargetType)
	}
	if in.ActorID != nil {
		if *in.ActorID == uuid.Nil {
			return errors.New("actorId must be non-nil when provided")
		}
		if *in.ActorID == in.RecipientID {
			return nil
		}
	}

	var actorNullUUID uuid.NullUUID
	if in.ActorID != nil {
		actorNullUUID = uuid.NullUUID{UUID: *in.ActorID, Valid: true}
	}

	gate, err := s.queries.CheckNotificationEmitAllowed(ctx, db.CheckNotificationEmitAllowedParams{
		RecipientID: in.RecipientID,
		ActorID:     actorNullUUID,
	})
	if err != nil {
		return fmt.Errorf("check notification emit gate: %w", err)
	}
	if !gate.RecipientActive || !gate.ActorAllowed {
		return nil
	}

	prefs, err := s.loadPreferencesDTO(ctx, in.RecipientID)
	if err != nil {
		return fmt.Errorf("load notification preferences: %w", err)
	}
	if !isNotificationTypeEnabled(prefs, in.Type) {
		return nil
	}

	if in.ActorID != nil && isDeduplicatedNotificationType(in.Type) && s.redis != nil {
		dedupeKey := fmt.Sprintf("notif:dedupe:%s:%s:%s:%s", in.RecipientID, *in.ActorID, in.Type, in.TargetID)
		acquired, dedupeErr := s.redis.SetNX(ctx, dedupeKey, "1", dedupeTTL).Result()
		if dedupeErr != nil {
			s.logger.Warn("notification_dedupe_redis_failed",
				"recipient_id", in.RecipientID.String(),
				"type", in.Type,
				"request_id", platform.RequestIDFromContext(ctx),
				"error", dedupeErr,
			)
		} else if !acquired {
			return nil
		}
	}

	notifID, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("generate notification id: %w", err)
	}

	metaBytes, err := json.Marshal(in.Metadata)
	if err != nil {
		return fmt.Errorf("marshal notification metadata: %w", err)
	}

	row, err := s.queries.InsertNotification(ctx, db.InsertNotificationParams{
		ID:          notifID,
		ActorID:     actorNullUUID,
		Type:        in.Type,
		TargetType:  in.TargetType,
		TargetID:    in.TargetID,
		Metadata:    metaBytes,
		RecipientID: in.RecipientID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("insert notification: %w", err)
	}

	dto := s.toNotificationDTO(
		row.ID,
		row.ActorID,
		row.Type,
		row.TargetType,
		row.TargetID,
		row.Metadata,
		row.ReadAt,
		row.CreatedAt,
		row.ActorUsername,
		row.ActorDisplayName,
		row.ActorAvatarStorageKey,
	)

	if s.sseBroker != nil {
		payload, marshalErr := json.Marshal(dto)
		if marshalErr != nil {
			s.logger.Warn("notification_sse_marshal_failed",
				"notification_id", dto.ID.String(),
				"error", marshalErr,
			)
			return nil
		}
		if pubErr := s.sseBroker.PublishEvent(ctx, in.RecipientID, platform.SSEEvent{
			ID:    dto.ID.String(),
			Event: "notification",
			Data:  payload,
		}); pubErr != nil {
			s.logger.Warn("notification_sse_publish_failed",
				"notification_id", dto.ID.String(),
				"recipient_id", in.RecipientID.String(),
				"request_id", platform.RequestIDFromContext(ctx),
				"error", pubErr,
			)
		}
	}

	return nil
}

// List returns cursor-paginated notifications and the filtered unread count for recipientID.
func (s *Service) List(ctx context.Context, recipientID uuid.UUID, in ListInput) (NotificationListResult, *platform.ErrorResponse) {
	limit, errResp := platform.ValidatePageLimit(in.Limit)
	if errResp != nil {
		return NotificationListResult{}, errResp
	}

	cursor, errResp := platform.DecodeCursor(in.Cursor)
	if errResp != nil {
		return NotificationListResult{}, errResp
	}

	if s == nil || s.queries == nil {
		return NotificationListResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	var cursorTS *time.Time
	var cursorID uuid.NullUUID
	if cursor != nil {
		ts := cursor.Timestamp
		cursorTS = &ts
		cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
	}

	rows, err := s.queries.ListNotificationsForRecipient(ctx, db.ListNotificationsForRecipientParams{
		RecipientID: recipientID,
		CursorTs:    cursorTS,
		CursorID:    cursorID,
		PageLimit:   limit + 1,
	})
	if err != nil {
		return NotificationListResult{}, platform.Internal(fmt.Errorf("list notifications for %s: %w", recipientID, err))
	}

	unreadCount, err := s.queries.CountUnreadNotifications(ctx, recipientID)
	if err != nil {
		return NotificationListResult{}, platform.Internal(fmt.Errorf("count unread notifications for %s: %w", recipientID, err))
	}

	hasMore := len(rows) > int(limit)
	if hasMore {
		rows = rows[:limit]
	}

	items := make([]NotificationDTO, 0, len(rows))
	for _, r := range rows {
		items = append(items, s.toNotificationDTO(
			r.ID,
			r.ActorID,
			r.Type,
			r.TargetType,
			r.TargetID,
			r.Metadata,
			r.ReadAt,
			r.CreatedAt,
			r.ActorUsername,
			r.ActorDisplayName,
			r.ActorAvatarStorageKey,
		))
	}

	var nextCursor string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = platform.EncodeCursor(last.CreatedAt, last.ID)
	}

	return NotificationListResult{
		Items:       items,
		UnreadCount: unreadCount,
		Pagination: platform.PaginationDTO{
			NextCursor: nextCursor,
			HasMore:    hasMore,
		},
	}, nil
}

// MarkRead idempotently marks a single owned, visible notification as read and returns the updated unreadCount.
func (s *Service) MarkRead(ctx context.Context, recipientID, notificationID uuid.UUID) (MarkNotificationReadDTO, *platform.ErrorResponse) {
	if s == nil || s.queries == nil {
		return MarkNotificationReadDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	row, err := s.queries.MarkNotificationRead(ctx, db.MarkNotificationReadParams{
		NotificationID: notificationID,
		RecipientID:    recipientID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return MarkNotificationReadDTO{}, platform.NotFound(platform.CodeNotFound, "Notification not found.")
	}
	if err != nil {
		return MarkNotificationReadDTO{}, platform.Internal(fmt.Errorf("mark notification %s read: %w", notificationID, err))
	}

	unreadCount, err := s.queries.CountUnreadNotifications(ctx, recipientID)
	if err != nil {
		return MarkNotificationReadDTO{}, platform.Internal(fmt.Errorf("count unread notifications for %s: %w", recipientID, err))
	}

	return MarkNotificationReadDTO{
		Notification: s.toNotificationDTO(
			row.ID,
			row.ActorID,
			row.Type,
			row.TargetType,
			row.TargetID,
			row.Metadata,
			row.ReadAt,
			row.CreatedAt,
			row.ActorUsername,
			row.ActorDisplayName,
			row.ActorAvatarStorageKey,
		),
		UnreadCount: unreadCount,
	}, nil
}

// MarkAllRead marks all unread notifications for recipientID as read and returns the marked count.
func (s *Service) MarkAllRead(ctx context.Context, recipientID uuid.UUID) (MarkAllNotificationsReadDTO, *platform.ErrorResponse) {
	if s == nil || s.queries == nil {
		return MarkAllNotificationsReadDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	markedCount, err := s.queries.MarkAllNotificationsRead(ctx, recipientID)
	if err != nil {
		return MarkAllNotificationsReadDTO{}, platform.Internal(fmt.Errorf("mark all notifications read for %s: %w", recipientID, err))
	}

	return MarkAllNotificationsReadDTO{
		MarkedCount: markedCount,
		UnreadCount: 0,
	}, nil
}

// GetPreferences returns the caller's notification preference toggles (defaulting all to true).
func (s *Service) GetPreferences(ctx context.Context, userID uuid.UUID) (NotificationPreferencesDTO, *platform.ErrorResponse) {
	if s == nil || s.queries == nil {
		return NotificationPreferencesDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	dto, err := s.loadPreferencesDTO(ctx, userID)
	if err != nil {
		return NotificationPreferencesDTO{}, platform.Internal(fmt.Errorf("get notification preferences for %s: %w", userID, err))
	}
	return dto, nil
}

// UpdatePreferences partially updates and persists notification preferences for userID.
func (s *Service) UpdatePreferences(ctx context.Context, userID uuid.UUID, in UpdatePreferencesInput) (NotificationPreferencesDTO, *platform.ErrorResponse) {
	if !in.hasAnyField() {
		return NotificationPreferencesDTO{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"preferences": {"At least one notification preference must be provided."},
		})
	}
	if s == nil || s.queries == nil {
		return NotificationPreferencesDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	row, err := s.queries.UpsertNotificationPreferences(ctx, db.UpsertNotificationPreferencesParams{
		UserID:         userID,
		PoemLiked:      boolPtrToPgBool(in.PoemLiked),
		CommentCreated: boolPtrToPgBool(in.CommentCreated),
		CommentReplied: boolPtrToPgBool(in.CommentReplied),
		CommentLiked:   boolPtrToPgBool(in.CommentLiked),
		PoemReposted:   boolPtrToPgBool(in.PoemReposted),
		UserFollowed:   boolPtrToPgBool(in.UserFollowed),
		AiJobCompleted: boolPtrToPgBool(in.AIJobCompleted),
	})
	if err != nil {
		return NotificationPreferencesDTO{}, platform.Internal(fmt.Errorf("update notification preferences for %s: %w", userID, err))
	}

	return preferencesRowToDTO(row), nil
}

// IssueSSETicket mints a single-use 30-second SSE stream ticket for userID.
func (s *Service) IssueSSETicket(ctx context.Context, userID uuid.UUID) (SSETicketDTO, *platform.ErrorResponse) {
	if s == nil || s.sseBroker == nil {
		return SSETicketDTO{}, platform.ServiceUnavailable("Realtime service unavailable.")
	}

	ticket, expiresIn, errResp := s.sseBroker.IssueTicket(ctx, userID)
	if errResp != nil {
		return SSETicketDTO{}, errResp
	}

	return SSETicketDTO{
		Ticket:    ticket,
		ExpiresIn: expiresIn,
	}, nil
}

// CleanupOld deletes notification rows older than 90 days and returns the deleted row count.
func (s *Service) CleanupOld(ctx context.Context) (int64, error) {
	if s == nil || s.queries == nil {
		return 0, errors.New("notifications service is not initialized")
	}
	return s.queries.DeleteNotificationsOlderThan90Days(ctx)
}

// NewRetentionCleaner returns a platform.NotificationsCleaner backed by queries for worker execution.
func NewRetentionCleaner(queries db.Querier) platform.NotificationsCleaner {
	return func(ctx context.Context) (int64, error) {
		if queries == nil {
			return 0, errors.New("queries is nil")
		}
		return queries.DeleteNotificationsOlderThan90Days(ctx)
	}
}

func (s *Service) loadPreferencesDTO(ctx context.Context, userID uuid.UUID) (NotificationPreferencesDTO, error) {
	row, err := s.queries.GetNotificationPreferences(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultPreferencesDTO(), nil
	}
	if err != nil {
		return NotificationPreferencesDTO{}, err
	}
	return preferencesRowToDTO(row), nil
}

func (s *Service) toNotificationDTO(
	id uuid.UUID,
	actorID uuid.NullUUID,
	notifType string,
	targetType string,
	targetID uuid.UUID,
	rawMetadata []byte,
	readAt *time.Time,
	createdAt time.Time,
	actorUsername string,
	actorDisplayName string,
	actorAvatarStorageKey string,
) NotificationDTO {
	var actor *NotificationActorDTO
	if actorID.Valid {
		actor = &NotificationActorDTO{
			ID:          actorID.UUID,
			Username:    actorUsername,
			DisplayName: actorDisplayName,
			AvatarURL:   s.optionalMediaURL(actorAvatarStorageKey),
		}
	}

	var meta NotificationMetadataDTO
	if len(rawMetadata) > 0 {
		if err := json.Unmarshal(rawMetadata, &meta); err != nil {
			s.logger.Warn("notification_metadata_unmarshal_failed",
				"notification_id", id.String(),
				"error", err,
			)
		}
	}

	return NotificationDTO{
		ID:         id,
		Type:       notifType,
		Actor:      actor,
		TargetType: targetType,
		TargetID:   targetID,
		Metadata:   meta,
		ReadAt:     readAt,
		CreatedAt:  createdAt,
	}
}

func (s *Service) optionalMediaURL(storageKey string) *string {
	trimmed := strings.TrimLeft(strings.TrimSpace(storageKey), "/")
	if trimmed == "" || s.s3PublicBaseURL == "" {
		return nil
	}
	full := s.s3PublicBaseURL + "/" + trimmed
	return &full
}

func (in UpdatePreferencesInput) hasAnyField() bool {
	return in.PoemLiked != nil ||
		in.CommentCreated != nil ||
		in.CommentReplied != nil ||
		in.CommentLiked != nil ||
		in.PoemReposted != nil ||
		in.UserFollowed != nil ||
		in.AIJobCompleted != nil
}

func defaultPreferencesDTO() NotificationPreferencesDTO {
	return NotificationPreferencesDTO{
		PoemLiked:      true,
		CommentCreated: true,
		CommentReplied: true,
		CommentLiked:   true,
		PoemReposted:   true,
		UserFollowed:   true,
		AIJobCompleted: true,
	}
}

func preferencesRowToDTO(row db.NotificationPreference) NotificationPreferencesDTO {
	return NotificationPreferencesDTO{
		PoemLiked:      row.PoemLiked,
		CommentCreated: row.CommentCreated,
		CommentReplied: row.CommentReplied,
		CommentLiked:   row.CommentLiked,
		PoemReposted:   row.PoemReposted,
		UserFollowed:   row.UserFollowed,
		AIJobCompleted: row.AiJobCompleted,
	}
}

func boolPtrToPgBool(v *bool) pgtype.Bool {
	if v == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *v, Valid: true}
}

func isValidNotificationType(t string) bool {
	switch t {
	case TypePoemLiked,
		TypeCommentCreated,
		TypeCommentReplied,
		TypeCommentLiked,
		TypePoemReposted,
		TypeUserFollowed,
		TypeAIJobCompleted:
		return true
	default:
		return false
	}
}

func isValidTargetType(t string) bool {
	switch t {
	case TargetPoem, TargetComment, TargetUser, TargetAIJob:
		return true
	default:
		return false
	}
}

func isDeduplicatedNotificationType(t string) bool {
	switch t {
	case TypePoemLiked, TypeCommentLiked, TypePoemReposted, TypeUserFollowed:
		return true
	default:
		return false
	}
}

func isNotificationTypeEnabled(prefs NotificationPreferencesDTO, t string) bool {
	switch t {
	case TypePoemLiked:
		return prefs.PoemLiked
	case TypeCommentCreated:
		return prefs.CommentCreated
	case TypeCommentReplied:
		return prefs.CommentReplied
	case TypeCommentLiked:
		return prefs.CommentLiked
	case TypePoemReposted:
		return prefs.PoemReposted
	case TypeUserFollowed:
		return prefs.UserFollowed
	case TypeAIJobCompleted:
		return prefs.AIJobCompleted
	default:
		return false
	}
}
