package social

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/notifications"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

// Service implements social graph mutations, engagement counters, comments, blocks, and reports.
type Service struct {
	pool            *pgxpool.Pool
	queries         db.Querier
	emitter         notifications.Emitter
	s3PublicBaseURL string
	logger          *slog.Logger
}

// NewService constructs a social Service.
func NewService(
	pool *pgxpool.Pool,
	queries db.Querier,
	s3PublicBaseURL string,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = platform.NewLogger(nil)
	}
	return &Service{
		pool:            pool,
		queries:         queries,
		s3PublicBaseURL: strings.TrimRight(strings.TrimSpace(s3PublicBaseURL), "/"),
		logger:          logger,
	}
}

// WithEmitter configures an optional notification emitter invoked best-effort after commit.
func (s *Service) WithEmitter(emitter notifications.Emitter) {
	s.emitter = emitter
}

func (s *Service) emitNotification(ctx context.Context, in notifications.EmitInput) {
	if s == nil || s.emitter == nil {
		return
	}
	if err := s.emitter.Emit(ctx, in); err != nil {
		s.logger.Warn("social_notification_emit_failed",
			"type", in.Type,
			"recipient_id", in.RecipientID.String(),
			"target_type", in.TargetType,
			"target_id", in.TargetID.String(),
			"request_id", platform.RequestIDFromContext(ctx),
			"error", err,
		)
	}
}

// FollowUser atomically follows targetUserID, updating both users' social counters without drift.
func (s *Service) FollowUser(ctx context.Context, actorID, targetUserID uuid.UUID) (FollowStateDTO, *platform.ErrorResponse) {
	if actorID == targetUserID {
		return FollowStateDTO{}, platform.Forbidden(platform.CodeForbidden, "You cannot follow yourself.")
	}
	if s.pool == nil || s.queries == nil {
		return FollowStateDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return FollowStateDTO{}, platform.Internal(fmt.Errorf("begin follow tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	actor, target, errResp := lockTwoUsers(ctx, qtx, actorID, targetUserID)
	if errResp != nil {
		return FollowStateDTO{}, errResp
	}
	if actor.Status != "active" {
		return FollowStateDTO{}, platform.Forbidden(platform.CodeAccountSuspended, "Account is suspended.")
	}
	if target.Status != "active" {
		return FollowStateDTO{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}

	blocked, err := qtx.IsBlockedBetween(ctx, db.IsBlockedBetweenParams{
		BlockerID: actorID,
		BlockedID: targetUserID,
	})
	if err != nil {
		return FollowStateDTO{}, platform.Internal(fmt.Errorf("check block before follow: %w", err))
	}
	if blocked {
		return FollowStateDTO{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}

	followersCount := target.FollowersCount
	followed := false
	if _, err := qtx.InsertFollow(ctx, db.InsertFollowParams{
		FollowerID:  actorID,
		FollowingID: targetUserID,
	}); err == nil {
		followed = true
		if _, err := qtx.IncrementUserFollowingCount(ctx, actorID); err != nil {
			return FollowStateDTO{}, platform.Internal(fmt.Errorf("increment following_count: %w", err))
		}
		followersCount, err = qtx.IncrementUserFollowersCount(ctx, targetUserID)
		if err != nil {
			return FollowStateDTO{}, platform.Internal(fmt.Errorf("increment followers_count: %w", err))
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return FollowStateDTO{}, platform.Internal(fmt.Errorf("insert follow: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		return FollowStateDTO{}, platform.Internal(fmt.Errorf("commit follow tx: %w", err))
	}

	if followed {
		actorCopy := actorID
		s.emitNotification(ctx, notifications.EmitInput{
			RecipientID: targetUserID,
			ActorID:     &actorCopy,
			Type:        notifications.TypeUserFollowed,
			TargetType:  notifications.TargetUser,
			TargetID:    actorID,
		})
	}

	return FollowStateDTO{
		Following:      true,
		FollowersCount: followersCount,
	}, nil
}

// UnfollowUser atomically unfollows targetUserID and decrements counters strictly by deleted rows.
func (s *Service) UnfollowUser(ctx context.Context, actorID, targetUserID uuid.UUID) (FollowStateDTO, *platform.ErrorResponse) {
	if actorID == targetUserID {
		return FollowStateDTO{}, platform.Forbidden(platform.CodeForbidden, "You cannot unfollow yourself.")
	}
	if s.pool == nil || s.queries == nil {
		return FollowStateDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return FollowStateDTO{}, platform.Internal(fmt.Errorf("begin unfollow tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	actor, target, errResp := lockTwoUsers(ctx, qtx, actorID, targetUserID)
	if errResp != nil {
		return FollowStateDTO{}, errResp
	}
	if actor.Status != "active" {
		return FollowStateDTO{}, platform.Forbidden(platform.CodeAccountSuspended, "Account is suspended.")
	}
	if target.Status != "active" {
		return FollowStateDTO{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}

	blocked, err := qtx.IsBlockedBetween(ctx, db.IsBlockedBetweenParams{
		BlockerID: actorID,
		BlockedID: targetUserID,
	})
	if err != nil {
		return FollowStateDTO{}, platform.Internal(fmt.Errorf("check block before unfollow: %w", err))
	}
	if blocked {
		return FollowStateDTO{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}

	followersCount := target.FollowersCount
	if _, err := qtx.DeleteFollow(ctx, db.DeleteFollowParams{
		FollowerID:  actorID,
		FollowingID: targetUserID,
	}); err == nil {
		if _, err := qtx.DecrementUserFollowingCount(ctx, actorID); err != nil {
			return FollowStateDTO{}, platform.Internal(fmt.Errorf("decrement following_count: %w", err))
		}
		followersCount, err = qtx.DecrementUserFollowersCount(ctx, targetUserID)
		if err != nil {
			return FollowStateDTO{}, platform.Internal(fmt.Errorf("decrement followers_count: %w", err))
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return FollowStateDTO{}, platform.Internal(fmt.Errorf("delete follow: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		return FollowStateDTO{}, platform.Internal(fmt.Errorf("commit unfollow tx: %w", err))
	}

	return FollowStateDTO{
		Following:      false,
		FollowersCount: followersCount,
	}, nil
}

// ListFollowers returns a cursor-paginated list of active, non-blocked followers for username.
func (s *Service) ListFollowers(ctx context.Context, username string, viewerID uuid.NullUUID, in ListInput) (UserSummaryListResult, *platform.ErrorResponse) {
	return s.listFollowGraph(ctx, username, viewerID, in, true)
}

// ListFollowing returns a cursor-paginated list of active, non-blocked accounts username follows.
func (s *Service) ListFollowing(ctx context.Context, username string, viewerID uuid.NullUUID, in ListInput) (UserSummaryListResult, *platform.ErrorResponse) {
	return s.listFollowGraph(ctx, username, viewerID, in, false)
}

func (s *Service) listFollowGraph(ctx context.Context, username string, viewerID uuid.NullUUID, in ListInput, followers bool) (UserSummaryListResult, *platform.ErrorResponse) {
	limit, errResp := platform.ValidatePageLimit(in.Limit)
	if errResp != nil {
		return UserSummaryListResult{}, errResp
	}

	cursor, errResp := platform.DecodeCursor(in.Cursor)
	if errResp != nil {
		return UserSummaryListResult{}, errResp
	}

	if s.queries == nil {
		return UserSummaryListResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	normalized := strings.ToLower(strings.TrimSpace(username))
	if normalized == "" {
		return UserSummaryListResult{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}

	profile, err := s.queries.GetPublicProfileByUsername(ctx, db.GetPublicProfileByUsernameParams{
		ViewerID: viewerID,
		Username: normalized,
	})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && profile.IsBlocked) {
		return UserSummaryListResult{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}
	if err != nil {
		return UserSummaryListResult{}, platform.Internal(fmt.Errorf("lookup user %q for follow list: %w", normalized, err))
	}

	var cursorTS *time.Time
	var cursorID uuid.NullUUID
	if cursor != nil {
		ts := cursor.Timestamp
		cursorTS = &ts
		cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
	}

	items := make([]UserSummaryDTO, 0)
	var hasMore bool
	var lastTS time.Time
	var lastID uuid.UUID

	if followers {
		rows, listErr := s.queries.ListFollowersByUser(ctx, db.ListFollowersByUserParams{
			TargetUserID: profile.ID,
			ViewerID:     viewerID,
			CursorTs:     cursorTS,
			CursorID:     cursorID,
			PageLimit:    limit + 1,
		})
		if listErr != nil {
			return UserSummaryListResult{}, platform.Internal(fmt.Errorf("list followers for %s: %w", profile.ID, listErr))
		}
		hasMore = len(rows) > int(limit)
		if hasMore {
			rows = rows[:limit]
		}
		for _, r := range rows {
			items = append(items, UserSummaryDTO{
				ID:              r.ID,
				Username:        r.Username,
				DisplayName:     r.DisplayName,
				AvatarURL:       s.optionalMediaURL(r.AvatarStorageKey),
				Bio:             r.Bio,
				PrimaryLanguage: r.PrimaryLanguage,
				IsFollowing:     r.IsFollowing,
			})
		}
		if len(rows) > 0 {
			last := rows[len(rows)-1]
			lastTS = last.FollowedAt
			lastID = last.ID
		}
	} else {
		rows, listErr := s.queries.ListFollowingByUser(ctx, db.ListFollowingByUserParams{
			TargetUserID: profile.ID,
			ViewerID:     viewerID,
			CursorTs:     cursorTS,
			CursorID:     cursorID,
			PageLimit:    limit + 1,
		})
		if listErr != nil {
			return UserSummaryListResult{}, platform.Internal(fmt.Errorf("list following for %s: %w", profile.ID, listErr))
		}
		hasMore = len(rows) > int(limit)
		if hasMore {
			rows = rows[:limit]
		}
		for _, r := range rows {
			items = append(items, UserSummaryDTO{
				ID:              r.ID,
				Username:        r.Username,
				DisplayName:     r.DisplayName,
				AvatarURL:       s.optionalMediaURL(r.AvatarStorageKey),
				Bio:             r.Bio,
				PrimaryLanguage: r.PrimaryLanguage,
				IsFollowing:     r.IsFollowing,
			})
		}
		if len(rows) > 0 {
			last := rows[len(rows)-1]
			lastTS = last.FollowedAt
			lastID = last.ID
		}
	}

	var nextCursor string
	if hasMore && len(items) > 0 {
		nextCursor = platform.EncodeCursor(lastTS, lastID)
	}

	return UserSummaryListResult{
		Items:      items,
		Pagination: platform.PaginationDTO{NextCursor: nextCursor, HasMore: hasMore},
	}, nil
}

// LikePoem atomically likes a published, visible, unblocked poem.
func (s *Service) LikePoem(ctx context.Context, actorID, poemID uuid.UUID) (LikeStateDTO, *platform.ErrorResponse) {
	return s.togglePoemLike(ctx, actorID, poemID, true)
}

// UnlikePoem atomically unlikes a published, visible, unblocked poem.
func (s *Service) UnlikePoem(ctx context.Context, actorID, poemID uuid.UUID) (LikeStateDTO, *platform.ErrorResponse) {
	return s.togglePoemLike(ctx, actorID, poemID, false)
}

func (s *Service) togglePoemLike(ctx context.Context, actorID, poemID uuid.UUID, like bool) (LikeStateDTO, *platform.ErrorResponse) {
	if s.pool == nil || s.queries == nil {
		return LikeStateDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return LikeStateDTO{}, platform.Internal(fmt.Errorf("begin poem like tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	poem, err := qtx.GetPoemForSocialAction(ctx, db.GetPoemForSocialActionParams{
		ActorID: actorID,
		PoemID:  poemID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return LikeStateDTO{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}
	if err != nil {
		return LikeStateDTO{}, platform.Internal(fmt.Errorf("lock poem %s for like: %w", poemID, err))
	}
	if !isPoemPubliclyAccessible(poem.Status, poem.IsHidden, poem.AuthorStatus, poem.IsBlocked) {
		return LikeStateDTO{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}

	likesCount := poem.LikesCount
	inserted := false
	if like {
		if _, err := qtx.InsertPoemLike(ctx, db.InsertPoemLikeParams{
			UserID: actorID,
			PoemID: poem.ID,
		}); err == nil {
			inserted = true
			likesCount, err = qtx.IncrementPoemLikesCount(ctx, poem.ID)
			if err != nil {
				return LikeStateDTO{}, platform.Internal(fmt.Errorf("increment poem %s likes_count: %w", poem.ID, err))
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return LikeStateDTO{}, platform.Internal(fmt.Errorf("insert poem like: %w", err))
		}
	} else {
		if _, err := qtx.DeletePoemLike(ctx, db.DeletePoemLikeParams{
			UserID: actorID,
			PoemID: poem.ID,
		}); err == nil {
			likesCount, err = qtx.DecrementPoemLikesCount(ctx, poem.ID)
			if err != nil {
				return LikeStateDTO{}, platform.Internal(fmt.Errorf("decrement poem %s likes_count: %w", poem.ID, err))
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return LikeStateDTO{}, platform.Internal(fmt.Errorf("delete poem like: %w", err))
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return LikeStateDTO{}, platform.Internal(fmt.Errorf("commit poem like tx: %w", err))
	}

	if inserted {
		actorCopy := actorID
		poemIDCopy := poem.ID
		poemTitleCopy := poem.Title
		s.emitNotification(ctx, notifications.EmitInput{
			RecipientID: poem.AuthorID,
			ActorID:     &actorCopy,
			Type:        notifications.TypePoemLiked,
			TargetType:  notifications.TargetPoem,
			TargetID:    poem.ID,
			Metadata: notifications.NotificationMetadataDTO{
				PoemID:    &poemIDCopy,
				PoemTitle: &poemTitleCopy,
			},
		})
	}

	return LikeStateDTO{
		Liked:      like,
		LikesCount: likesCount,
	}, nil
}

// RepostPoem atomically reposts a published, visible, unblocked poem.
func (s *Service) RepostPoem(ctx context.Context, actorID, poemID uuid.UUID) (RepostStateDTO, *platform.ErrorResponse) {
	return s.togglePoemRepost(ctx, actorID, poemID, true)
}

// UnrepostPoem atomically removes a repost from a published, visible, unblocked poem.
func (s *Service) UnrepostPoem(ctx context.Context, actorID, poemID uuid.UUID) (RepostStateDTO, *platform.ErrorResponse) {
	return s.togglePoemRepost(ctx, actorID, poemID, false)
}

func (s *Service) togglePoemRepost(ctx context.Context, actorID, poemID uuid.UUID, repost bool) (RepostStateDTO, *platform.ErrorResponse) {
	if s.pool == nil || s.queries == nil {
		return RepostStateDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	var repostID uuid.UUID
	if repost {
		var err error
		repostID, err = uuid.NewV7()
		if err != nil {
			return RepostStateDTO{}, platform.Internal(fmt.Errorf("generate repost id: %w", err))
		}
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return RepostStateDTO{}, platform.Internal(fmt.Errorf("begin poem repost tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	poem, err := qtx.GetPoemForSocialAction(ctx, db.GetPoemForSocialActionParams{
		ActorID: actorID,
		PoemID:  poemID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return RepostStateDTO{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}
	if err != nil {
		return RepostStateDTO{}, platform.Internal(fmt.Errorf("lock poem %s for repost: %w", poemID, err))
	}
	if !isPoemPubliclyAccessible(poem.Status, poem.IsHidden, poem.AuthorStatus, poem.IsBlocked) {
		return RepostStateDTO{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}

	repostsCount := poem.RepostsCount
	inserted := false
	if repost {
		if _, err := qtx.InsertRepost(ctx, db.InsertRepostParams{
			ID:     repostID,
			UserID: actorID,
			PoemID: poem.ID,
		}); err == nil {
			inserted = true
			repostsCount, err = qtx.IncrementPoemRepostsCount(ctx, poem.ID)
			if err != nil {
				return RepostStateDTO{}, platform.Internal(fmt.Errorf("increment poem %s reposts_count: %w", poem.ID, err))
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return RepostStateDTO{}, platform.Internal(fmt.Errorf("insert repost: %w", err))
		}
	} else {
		if _, err := qtx.DeleteRepost(ctx, db.DeleteRepostParams{
			UserID: actorID,
			PoemID: poem.ID,
		}); err == nil {
			repostsCount, err = qtx.DecrementPoemRepostsCount(ctx, poem.ID)
			if err != nil {
				return RepostStateDTO{}, platform.Internal(fmt.Errorf("decrement poem %s reposts_count: %w", poem.ID, err))
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return RepostStateDTO{}, platform.Internal(fmt.Errorf("delete repost: %w", err))
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return RepostStateDTO{}, platform.Internal(fmt.Errorf("commit poem repost tx: %w", err))
	}

	if inserted {
		actorCopy := actorID
		poemIDCopy := poem.ID
		poemTitleCopy := poem.Title
		s.emitNotification(ctx, notifications.EmitInput{
			RecipientID: poem.AuthorID,
			ActorID:     &actorCopy,
			Type:        notifications.TypePoemReposted,
			TargetType:  notifications.TargetPoem,
			TargetID:    poem.ID,
			Metadata: notifications.NotificationMetadataDTO{
				PoemID:    &poemIDCopy,
				PoemTitle: &poemTitleCopy,
			},
		})
	}

	return RepostStateDTO{
		Reposted:     repost,
		RepostsCount: repostsCount,
	}, nil
}

// BlockUser atomically blocks targetUserID and severs mutual follows with exact counter updates.
func (s *Service) BlockUser(ctx context.Context, actorID, targetUserID uuid.UUID) (BlockStateDTO, *platform.ErrorResponse) {
	if actorID == targetUserID {
		return BlockStateDTO{}, platform.Forbidden(platform.CodeForbidden, "You cannot block yourself.")
	}
	if s.pool == nil || s.queries == nil {
		return BlockStateDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return BlockStateDTO{}, platform.Internal(fmt.Errorf("begin block tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	actor, _, errResp := lockTwoUsers(ctx, qtx, actorID, targetUserID)
	if errResp != nil {
		return BlockStateDTO{}, errResp
	}
	if actor.Status != "active" {
		return BlockStateDTO{}, platform.Forbidden(platform.CodeAccountSuspended, "Account is suspended.")
	}

	if _, err := qtx.InsertBlock(ctx, db.InsertBlockParams{
		BlockerID: actorID,
		BlockedID: targetUserID,
	}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return BlockStateDTO{}, platform.Internal(fmt.Errorf("insert block: %w", err))
	}

	// Sever outgoing follow (actor -> target).
	if _, err := qtx.DeleteFollow(ctx, db.DeleteFollowParams{
		FollowerID:  actorID,
		FollowingID: targetUserID,
	}); err == nil {
		if _, err := qtx.DecrementUserFollowingCount(ctx, actorID); err != nil {
			return BlockStateDTO{}, platform.Internal(fmt.Errorf("decrement actor following_count on block: %w", err))
		}
		if _, err := qtx.DecrementUserFollowersCount(ctx, targetUserID); err != nil {
			return BlockStateDTO{}, platform.Internal(fmt.Errorf("decrement target followers_count on block: %w", err))
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return BlockStateDTO{}, platform.Internal(fmt.Errorf("sever outgoing follow on block: %w", err))
	}

	// Sever incoming follow (target -> actor).
	if _, err := qtx.DeleteFollow(ctx, db.DeleteFollowParams{
		FollowerID:  targetUserID,
		FollowingID: actorID,
	}); err == nil {
		if _, err := qtx.DecrementUserFollowingCount(ctx, targetUserID); err != nil {
			return BlockStateDTO{}, platform.Internal(fmt.Errorf("decrement target following_count on block: %w", err))
		}
		if _, err := qtx.DecrementUserFollowersCount(ctx, actorID); err != nil {
			return BlockStateDTO{}, platform.Internal(fmt.Errorf("decrement actor followers_count on block: %w", err))
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return BlockStateDTO{}, platform.Internal(fmt.Errorf("sever incoming follow on block: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		return BlockStateDTO{}, platform.Internal(fmt.Errorf("commit block tx: %w", err))
	}

	return BlockStateDTO{Blocked: true}, nil
}

// UnblockUser idempotently removes a block created by actorID against targetUserID.
func (s *Service) UnblockUser(ctx context.Context, actorID, targetUserID uuid.UUID) (BlockStateDTO, *platform.ErrorResponse) {
	if s.queries == nil {
		return BlockStateDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	if _, err := s.queries.DeleteBlock(ctx, db.DeleteBlockParams{
		BlockerID: actorID,
		BlockedID: targetUserID,
	}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return BlockStateDTO{}, platform.Internal(fmt.Errorf("delete block: %w", err))
	}

	return BlockStateDTO{Blocked: false}, nil
}

// ListBlockedUsers returns a cursor-paginated list of users blocked by actorID.
func (s *Service) ListBlockedUsers(ctx context.Context, actorID uuid.UUID, in ListInput) (BlockedUserListResult, *platform.ErrorResponse) {
	limit, errResp := platform.ValidatePageLimit(in.Limit)
	if errResp != nil {
		return BlockedUserListResult{}, errResp
	}

	cursor, errResp := platform.DecodeCursor(in.Cursor)
	if errResp != nil {
		return BlockedUserListResult{}, errResp
	}

	if s.queries == nil {
		return BlockedUserListResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	var cursorTS *time.Time
	var cursorID uuid.NullUUID
	if cursor != nil {
		ts := cursor.Timestamp
		cursorTS = &ts
		cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
	}

	rows, err := s.queries.ListBlockedUsersByBlocker(ctx, db.ListBlockedUsersByBlockerParams{
		BlockerID: actorID,
		CursorTs:  cursorTS,
		CursorID:  cursorID,
		PageLimit: limit + 1,
	})
	if err != nil {
		return BlockedUserListResult{}, platform.Internal(fmt.Errorf("list blocked users for %s: %w", actorID, err))
	}

	hasMore := len(rows) > int(limit)
	if hasMore {
		rows = rows[:limit]
	}

	items := make([]BlockedUserDTO, 0, len(rows))
	for _, r := range rows {
		items = append(items, BlockedUserDTO{
			ID:          r.ID,
			Username:    r.Username,
			DisplayName: r.DisplayName,
			AvatarURL:   s.optionalMediaURL(r.AvatarStorageKey),
			BlockedAt:   r.BlockedAt,
		})
	}

	var nextCursor string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = platform.EncodeCursor(last.BlockedAt, last.ID)
	}

	return BlockedUserListResult{
		Items:      items,
		Pagination: platform.PaginationDTO{NextCursor: nextCursor, HasMore: hasMore},
	}, nil
}

// CreateReport validates target existence and public visibility and opens a safety report.
func (s *Service) CreateReport(ctx context.Context, actorID uuid.UUID, in CreateReportInput) (ReportDTO, *platform.ErrorResponse) {
	clean, fields := ValidateCreateReportInput(in)
	if len(fields) > 0 {
		return ReportDTO{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if clean.TargetType == "user" && clean.TargetID == actorID {
		return ReportDTO{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"targetId": {"You cannot report yourself."},
		})
	}
	if s.queries == nil {
		return ReportDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	var exists bool
	var err error
	switch clean.TargetType {
	case "user":
		exists, err = s.queries.CheckReportableUser(ctx, clean.TargetID)
	case "poem":
		exists, err = s.queries.CheckReportablePoem(ctx, clean.TargetID)
	case "comment":
		exists, err = s.queries.CheckReportableComment(ctx, clean.TargetID)
	}
	if err != nil {
		return ReportDTO{}, platform.Internal(fmt.Errorf("check reportable %s %s: %w", clean.TargetType, clean.TargetID, err))
	}
	if !exists {
		return ReportDTO{}, platform.NotFound(platform.CodeNotFound, "Report target not found.")
	}

	reportID, err := uuid.NewV7()
	if err != nil {
		return ReportDTO{}, platform.Internal(fmt.Errorf("generate report id: %w", err))
	}

	row, err := s.queries.CreateReport(ctx, db.CreateReportParams{
		ID:         reportID,
		ReporterID: uuid.NullUUID{UUID: actorID, Valid: true},
		TargetType: clean.TargetType,
		TargetID:   clean.TargetID,
		Reason:     clean.Reason,
		Details:    clean.Details,
	})
	if err != nil {
		return ReportDTO{}, platform.Internal(fmt.Errorf("create report: %w", err))
	}

	return ReportDTO{
		ID:         row.ID,
		TargetType: row.TargetType,
		TargetID:   row.TargetID,
		Reason:     row.Reason,
		Details:    row.Details,
		Status:     row.Status,
		CreatedAt:  row.CreatedAt,
	}, nil
}

func lockTwoUsers(ctx context.Context, qtx *db.Queries, actorID, targetID uuid.UUID) (db.LockUsersForUpdateByIDsRow, db.LockUsersForUpdateByIDsRow, *platform.ErrorResponse) {
	rows, err := qtx.LockUsersForUpdateByIDs(ctx, []uuid.UUID{actorID, targetID})
	if err != nil {
		return db.LockUsersForUpdateByIDsRow{}, db.LockUsersForUpdateByIDsRow{}, platform.Internal(fmt.Errorf("lock users for update: %w", err))
	}
	var actor, target db.LockUsersForUpdateByIDsRow
	var foundActor, foundTarget bool
	for _, r := range rows {
		switch r.ID {
		case actorID:
			actor = r
			foundActor = true
		case targetID:
			target = r
			foundTarget = true
		}
	}
	if !foundActor {
		return db.LockUsersForUpdateByIDsRow{}, db.LockUsersForUpdateByIDsRow{}, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
	}
	if !foundTarget {
		return db.LockUsersForUpdateByIDsRow{}, db.LockUsersForUpdateByIDsRow{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}
	return actor, target, nil
}

func isPoemPubliclyAccessible(status string, isHidden bool, authorStatus string, isBlocked bool) bool {
	return status == "published" && !isHidden && authorStatus == "active" && !isBlocked
}

func (s *Service) optionalMediaURL(storageKey string) *string {
	trimmed := strings.TrimLeft(strings.TrimSpace(storageKey), "/")
	if trimmed == "" || s.s3PublicBaseURL == "" {
		return nil
	}
	full := s.s3PublicBaseURL + "/" + trimmed
	return &full
}
