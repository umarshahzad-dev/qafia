package social

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/notifications"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

// ListPoemComments returns cursor-paginated top-level comments on a published, visible, unblocked poem.
func (s *Service) ListPoemComments(ctx context.Context, poemID uuid.UUID, viewerID uuid.NullUUID, in ListInput) (CommentListResult, *platform.ErrorResponse) {
	limit, errResp := platform.ValidatePageLimit(in.Limit)
	if errResp != nil {
		return CommentListResult{}, errResp
	}

	cursor, errResp := platform.DecodeCursor(in.Cursor)
	if errResp != nil {
		return CommentListResult{}, errResp
	}

	if s.queries == nil {
		return CommentListResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	poem, err := s.queries.GetPoemForSocialRead(ctx, db.GetPoemForSocialReadParams{
		ViewerID: viewerID,
		PoemID:   poemID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CommentListResult{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}
	if err != nil {
		return CommentListResult{}, platform.Internal(fmt.Errorf("lookup poem %s for comments: %w", poemID, err))
	}
	if !isPoemPubliclyAccessible(poem.Status, poem.IsHidden, poem.AuthorStatus, poem.IsBlocked) {
		return CommentListResult{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}

	var cursorTS *time.Time
	var cursorID uuid.NullUUID
	if cursor != nil {
		ts := cursor.Timestamp
		cursorTS = &ts
		cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
	}

	rows, err := s.queries.ListTopLevelCommentsByPoem(ctx, db.ListTopLevelCommentsByPoemParams{
		ViewerID:  viewerID,
		PoemID:    poem.ID,
		CursorTs:  cursorTS,
		CursorID:  cursorID,
		PageLimit: limit + 1,
	})
	if err != nil {
		return CommentListResult{}, platform.Internal(fmt.Errorf("list comments for poem %s: %w", poem.ID, err))
	}

	hasMore := len(rows) > int(limit)
	if hasMore {
		rows = rows[:limit]
	}

	items := make([]CommentDTO, 0, len(rows))
	for _, r := range rows {
		items = append(items, s.topLevelRowToCommentDTO(r))
	}

	var nextCursor string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = platform.EncodeCursor(last.CreatedAt, last.ID)
	}

	return CommentListResult{
		Items:      items,
		Pagination: platform.PaginationDTO{NextCursor: nextCursor, HasMore: hasMore},
	}, nil
}

// ListCommentReplies returns cursor-paginated depth-2 replies for a visible top-level comment.
func (s *Service) ListCommentReplies(ctx context.Context, commentID uuid.UUID, viewerID uuid.NullUUID, in ListInput) (CommentListResult, *platform.ErrorResponse) {
	limit, errResp := platform.ValidatePageLimit(in.Limit)
	if errResp != nil {
		return CommentListResult{}, errResp
	}

	cursor, errResp := platform.DecodeCursor(in.Cursor)
	if errResp != nil {
		return CommentListResult{}, errResp
	}

	if s.queries == nil {
		return CommentListResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	parent, err := s.queries.GetParentCommentForRead(ctx, db.GetParentCommentForReadParams{
		ViewerID:  viewerID,
		CommentID: commentID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CommentListResult{}, platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}
	if err != nil {
		return CommentListResult{}, platform.Internal(fmt.Errorf("lookup parent comment %s: %w", commentID, err))
	}
	if !isParentCommentReadable(parent) {
		return CommentListResult{}, platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}

	var cursorTS *time.Time
	var cursorID uuid.NullUUID
	if cursor != nil {
		ts := cursor.Timestamp
		cursorTS = &ts
		cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
	}

	rows, err := s.queries.ListRepliesByParentComment(ctx, db.ListRepliesByParentCommentParams{
		ViewerID:  viewerID,
		ParentID:  uuid.NullUUID{UUID: parent.ID, Valid: true},
		CursorTs:  cursorTS,
		CursorID:  cursorID,
		PageLimit: limit + 1,
	})
	if err != nil {
		return CommentListResult{}, platform.Internal(fmt.Errorf("list replies for comment %s: %w", parent.ID, err))
	}

	hasMore := len(rows) > int(limit)
	if hasMore {
		rows = rows[:limit]
	}

	items := make([]CommentDTO, 0, len(rows))
	for _, r := range rows {
		items = append(items, s.replyRowToCommentDTO(r))
	}

	var nextCursor string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = platform.EncodeCursor(last.CreatedAt, last.ID)
	}

	return CommentListResult{
		Items:      items,
		Pagination: platform.PaginationDTO{NextCursor: nextCursor, HasMore: hasMore},
	}, nil
}

// CreateComment creates a top-level comment or depth-2 reply (flattening replies to depth-2 replies),
// atomically updating poems.comments_count and parent comments.replies_count.
func (s *Service) CreateComment(ctx context.Context, actorID, poemID uuid.UUID, in CreateCommentInput) (CommentDTO, *platform.ErrorResponse) {
	clean, fields := ValidateCreateCommentInput(in)
	if len(fields) > 0 {
		return CommentDTO{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if s.pool == nil || s.queries == nil {
		return CommentDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	commentID, err := uuid.NewV7()
	if err != nil {
		return CommentDTO{}, platform.Internal(fmt.Errorf("generate comment id: %w", err))
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return CommentDTO{}, platform.Internal(fmt.Errorf("begin create comment tx: %w", err))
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
		return CommentDTO{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}
	if err != nil {
		return CommentDTO{}, platform.Internal(fmt.Errorf("lock poem %s for create comment: %w", poemID, err))
	}
	if !isPoemPubliclyAccessible(poem.Status, poem.IsHidden, poem.AuthorStatus, poem.IsBlocked) {
		return CommentDTO{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}

	var resolvedParentID uuid.NullUUID
	var replyToUserID uuid.NullUUID
	var replyTargetAuthorID uuid.NullUUID

	if clean.ParentID.Valid {
		target, targetErr := qtx.GetCommentForReplyTargetForUpdate(ctx, db.GetCommentForReplyTargetForUpdateParams{
			ActorID:   actorID,
			CommentID: clean.ParentID.UUID,
		})
		if errors.Is(targetErr, pgx.ErrNoRows) {
			return CommentDTO{}, platform.NotFound(platform.CodeNotFound, "Parent comment not found.")
		}
		if targetErr != nil {
			return CommentDTO{}, platform.Internal(fmt.Errorf("lock reply target %s: %w", clean.ParentID.UUID, targetErr))
		}
		if !isReplyTargetAccessible(target, poem.ID) {
			return CommentDTO{}, platform.NotFound(platform.CodeNotFound, "Parent comment not found.")
		}
		replyTargetAuthorID = target.AuthorID

		if target.ParentID.Valid {
			root, rootErr := qtx.GetCommentForReplyTargetForUpdate(ctx, db.GetCommentForReplyTargetForUpdateParams{
				ActorID:   actorID,
				CommentID: target.ParentID.UUID,
			})
			if errors.Is(rootErr, pgx.ErrNoRows) {
				return CommentDTO{}, platform.NotFound(platform.CodeNotFound, "Parent comment not found.")
			}
			if rootErr != nil {
				return CommentDTO{}, platform.Internal(fmt.Errorf("lock root parent comment %s: %w", target.ParentID.UUID, rootErr))
			}
			if !isReplyTargetAccessible(root, poem.ID) || root.ParentID.Valid {
				return CommentDTO{}, platform.NotFound(platform.CodeNotFound, "Parent comment not found.")
			}
			resolvedParentID = uuid.NullUUID{UUID: root.ID, Valid: true}
			replyToUserID = target.AuthorID
		} else {
			resolvedParentID = uuid.NullUUID{UUID: target.ID, Valid: true}
		}
	}

	if _, err := qtx.CreateComment(ctx, db.CreateCommentParams{
		ID:            commentID,
		PoemID:        poem.ID,
		AuthorID:      uuid.NullUUID{UUID: actorID, Valid: true},
		ParentID:      resolvedParentID,
		ReplyToUserID: replyToUserID,
		Content:       clean.Content,
	}); err != nil {
		return CommentDTO{}, platform.Internal(fmt.Errorf("insert comment: %w", err))
	}

	if _, err := qtx.IncrementPoemCommentsCount(ctx, poem.ID); err != nil {
		return CommentDTO{}, platform.Internal(fmt.Errorf("increment poem %s comments_count: %w", poem.ID, err))
	}
	if resolvedParentID.Valid {
		if _, err := qtx.IncrementCommentRepliesCount(ctx, resolvedParentID.UUID); err != nil {
			return CommentDTO{}, platform.Internal(fmt.Errorf("increment comment %s replies_count: %w", resolvedParentID.UUID, err))
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return CommentDTO{}, platform.Internal(fmt.Errorf("commit create comment tx: %w", err))
	}

	actorCopy := actorID
	poemIDCopy := poem.ID
	poemTitleCopy := poem.Title
	meta := notifications.NotificationMetadataDTO{
		PoemID:    &poemIDCopy,
		PoemTitle: &poemTitleCopy,
	}
	if !clean.ParentID.Valid {
		s.emitNotification(ctx, notifications.EmitInput{
			RecipientID: poem.AuthorID,
			ActorID:     &actorCopy,
			Type:        notifications.TypeCommentCreated,
			TargetType:  notifications.TargetComment,
			TargetID:    commentID,
			Metadata:    meta,
		})
	} else {
		if replyTargetAuthorID.Valid {
			s.emitNotification(ctx, notifications.EmitInput{
				RecipientID: replyTargetAuthorID.UUID,
				ActorID:     &actorCopy,
				Type:        notifications.TypeCommentReplied,
				TargetType:  notifications.TargetComment,
				TargetID:    commentID,
				Metadata:    meta,
			})
		}
		if poem.AuthorID != actorID && (!replyTargetAuthorID.Valid || poem.AuthorID != replyTargetAuthorID.UUID) {
			s.emitNotification(ctx, notifications.EmitInput{
				RecipientID: poem.AuthorID,
				ActorID:     &actorCopy,
				Type:        notifications.TypeCommentCreated,
				TargetType:  notifications.TargetComment,
				TargetID:    commentID,
				Metadata:    meta,
			})
		}
	}

	return s.loadCommentDTO(ctx, commentID, uuid.NullUUID{UUID: actorID, Valid: true})
}

// EditComment updates the content of an owned, visible comment.
func (s *Service) EditComment(ctx context.Context, actorID, commentID uuid.UUID, rawContent string) (CommentDTO, *platform.ErrorResponse) {
	cleanContent, fields := ValidateCommentContent(rawContent)
	if len(fields) > 0 {
		return CommentDTO{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if s.pool == nil || s.queries == nil {
		return CommentDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	poemID, err := s.queries.GetCommentPoemID(ctx, commentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return CommentDTO{}, platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}
	if err != nil {
		return CommentDTO{}, platform.Internal(fmt.Errorf("lookup comment %s poem_id: %w", commentID, err))
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return CommentDTO{}, platform.Internal(fmt.Errorf("begin edit comment tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	if _, err := qtx.LockPoemForShare(ctx, poemID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CommentDTO{}, platform.NotFound(platform.CodeNotFound, "Comment not found.")
		}
		return CommentDTO{}, platform.Internal(fmt.Errorf("lock poem %s for comment edit: %w", poemID, err))
	}

	comment, err := qtx.GetCommentWithPoemForUpdate(ctx, db.GetCommentWithPoemForUpdateParams{
		ActorID:   actorID,
		CommentID: commentID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CommentDTO{}, platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}
	if err != nil {
		return CommentDTO{}, platform.Internal(fmt.Errorf("lock comment %s for edit: %w", commentID, err))
	}

	if !isCommentVisibleForMutation(comment, true) {
		return CommentDTO{}, platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}
	if !comment.AuthorID.Valid || comment.AuthorID.UUID != actorID {
		return CommentDTO{}, platform.Forbidden(platform.CodeForbidden, "You do not own this comment.")
	}

	if _, err := qtx.UpdateCommentContent(ctx, db.UpdateCommentContentParams{
		ID:      comment.ID,
		Content: cleanContent,
	}); err != nil {
		return CommentDTO{}, platform.Internal(fmt.Errorf("update comment %s: %w", comment.ID, err))
	}

	if err := tx.Commit(ctx); err != nil {
		return CommentDTO{}, platform.Internal(fmt.Errorf("commit edit comment tx: %w", err))
	}

	return s.loadCommentDTO(ctx, comment.ID, uuid.NullUUID{UUID: actorID, Valid: true})
}

// DeleteComment hard-deletes a leaf comment/reply (updating counters atomically) or anonymizes
// a top-level comment that still has replies.
func (s *Service) DeleteComment(ctx context.Context, actorID, commentID uuid.UUID) *platform.ErrorResponse {
	if s.pool == nil || s.queries == nil {
		return platform.ServiceUnavailable("Database unavailable.")
	}

	poemID, err := s.queries.GetCommentPoemID(ctx, commentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}
	if err != nil {
		return platform.Internal(fmt.Errorf("lookup comment %s poem_id: %w", commentID, err))
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return platform.Internal(fmt.Errorf("begin delete comment tx: %w", err))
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
		return platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}
	if err != nil {
		return platform.Internal(fmt.Errorf("lock poem %s for comment delete: %w", poemID, err))
	}
	if !isPoemPubliclyAccessible(poem.Status, poem.IsHidden, poem.AuthorStatus, poem.IsBlocked) {
		return platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}

	comment, err := qtx.GetCommentWithPoemForUpdate(ctx, db.GetCommentWithPoemForUpdateParams{
		ActorID:   actorID,
		CommentID: commentID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}
	if err != nil {
		return platform.Internal(fmt.Errorf("lock comment %s for delete: %w", commentID, err))
	}

	if !isCommentVisibleForMutation(comment, false) {
		return platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}

	isCommentOwner := comment.AuthorID.Valid && comment.AuthorID.UUID == actorID
	isPoemAuthor := comment.PoemAuthorID == actorID
	if !isCommentOwner && !isPoemAuthor {
		return platform.Forbidden(platform.CodeForbidden, "You are not allowed to delete this comment.")
	}

	if !comment.ParentID.Valid && comment.RepliesCount > 0 {
		if !comment.IsDeletedAuthor {
			if err := qtx.AnonymizeComment(ctx, comment.ID); err != nil {
				return platform.Internal(fmt.Errorf("anonymize comment %s: %w", comment.ID, err))
			}
			if err := qtx.DeleteCommentLikesByCommentID(ctx, comment.ID); err != nil {
				return platform.Internal(fmt.Errorf("clear likes for anonymized comment %s: %w", comment.ID, err))
			}
		}
	} else {
		if err := qtx.DeleteCommentByID(ctx, comment.ID); err != nil {
			return platform.Internal(fmt.Errorf("delete comment %s: %w", comment.ID, err))
		}
		if comment.ParentID.Valid {
			if _, err := qtx.DecrementCommentRepliesCount(ctx, comment.ParentID.UUID); err != nil {
				return platform.Internal(fmt.Errorf("decrement parent comment %s replies_count: %w", comment.ParentID.UUID, err))
			}
		}
		if _, err := qtx.DecrementPoemCommentsCount(ctx, comment.PoemID); err != nil {
			return platform.Internal(fmt.Errorf("decrement poem %s comments_count: %w", comment.PoemID, err))
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return platform.Internal(fmt.Errorf("commit delete comment tx: %w", err))
	}
	return nil
}

// LikeComment atomically likes a visible, non-anonymized comment.
func (s *Service) LikeComment(ctx context.Context, actorID, commentID uuid.UUID) (LikeStateDTO, *platform.ErrorResponse) {
	return s.toggleCommentLike(ctx, actorID, commentID, true)
}

// UnlikeComment atomically unlikes a visible, non-anonymized comment.
func (s *Service) UnlikeComment(ctx context.Context, actorID, commentID uuid.UUID) (LikeStateDTO, *platform.ErrorResponse) {
	return s.toggleCommentLike(ctx, actorID, commentID, false)
}

func (s *Service) toggleCommentLike(ctx context.Context, actorID, commentID uuid.UUID, like bool) (LikeStateDTO, *platform.ErrorResponse) {
	if s.pool == nil || s.queries == nil {
		return LikeStateDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	poemID, err := s.queries.GetCommentPoemID(ctx, commentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return LikeStateDTO{}, platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}
	if err != nil {
		return LikeStateDTO{}, platform.Internal(fmt.Errorf("lookup comment %s poem_id: %w", commentID, err))
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return LikeStateDTO{}, platform.Internal(fmt.Errorf("begin comment like tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	if _, err := qtx.LockPoemForShare(ctx, poemID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return LikeStateDTO{}, platform.NotFound(platform.CodeNotFound, "Comment not found.")
		}
		return LikeStateDTO{}, platform.Internal(fmt.Errorf("lock poem %s for comment like: %w", poemID, err))
	}

	comment, err := qtx.GetCommentWithPoemForUpdate(ctx, db.GetCommentWithPoemForUpdateParams{
		ActorID:   actorID,
		CommentID: commentID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return LikeStateDTO{}, platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}
	if err != nil {
		return LikeStateDTO{}, platform.Internal(fmt.Errorf("lock comment %s for like: %w", commentID, err))
	}

	if !isCommentVisibleForMutation(comment, true) {
		return LikeStateDTO{}, platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}

	likesCount := comment.LikesCount
	inserted := false
	if like {
		if _, err := qtx.InsertCommentLike(ctx, db.InsertCommentLikeParams{
			UserID:    actorID,
			CommentID: comment.ID,
		}); err == nil {
			inserted = true
			likesCount, err = qtx.IncrementCommentLikesCount(ctx, comment.ID)
			if err != nil {
				return LikeStateDTO{}, platform.Internal(fmt.Errorf("increment comment %s likes_count: %w", comment.ID, err))
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return LikeStateDTO{}, platform.Internal(fmt.Errorf("insert comment like: %w", err))
		}
	} else {
		if _, err := qtx.DeleteCommentLike(ctx, db.DeleteCommentLikeParams{
			UserID:    actorID,
			CommentID: comment.ID,
		}); err == nil {
			likesCount, err = qtx.DecrementCommentLikesCount(ctx, comment.ID)
			if err != nil {
				return LikeStateDTO{}, platform.Internal(fmt.Errorf("decrement comment %s likes_count: %w", comment.ID, err))
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return LikeStateDTO{}, platform.Internal(fmt.Errorf("delete comment like: %w", err))
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return LikeStateDTO{}, platform.Internal(fmt.Errorf("commit comment like tx: %w", err))
	}

	if inserted && comment.AuthorID.Valid {
		actorCopy := actorID
		poemIDCopy := comment.PoemID
		poemTitleCopy := comment.PoemTitle
		s.emitNotification(ctx, notifications.EmitInput{
			RecipientID: comment.AuthorID.UUID,
			ActorID:     &actorCopy,
			Type:        notifications.TypeCommentLiked,
			TargetType:  notifications.TargetComment,
			TargetID:    comment.ID,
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

func (s *Service) loadCommentDTO(ctx context.Context, commentID uuid.UUID, viewerID uuid.NullUUID) (CommentDTO, *platform.ErrorResponse) {
	row, err := s.queries.GetCommentDetailByID(ctx, db.GetCommentDetailByIDParams{
		ViewerID:  viewerID,
		CommentID: commentID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CommentDTO{}, platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}
	if err != nil {
		return CommentDTO{}, platform.Internal(fmt.Errorf("reload comment %s: %w", commentID, err))
	}
	return s.detailRowToCommentDTO(row), nil
}

func (s *Service) detailRowToCommentDTO(r db.GetCommentDetailByIDRow) CommentDTO {
	var author *CommentUserDTO
	if !r.IsDeletedAuthor && r.AuthorID.Valid {
		author = &CommentUserDTO{
			ID:          r.AuthorID.UUID,
			Username:    r.AuthorUsername,
			DisplayName: r.AuthorDisplayName,
			AvatarURL:   s.optionalMediaURL(r.AuthorAvatarStorageKey),
		}
	}
	var parentID *uuid.UUID
	if r.ParentID.Valid {
		id := r.ParentID.UUID
		parentID = &id
	}
	var replyToUser *CommentUserDTO
	if r.ReplyToUserVisible && r.ReplyToUserID.Valid {
		replyToUser = &CommentUserDTO{
			ID:          r.ReplyToUserID.UUID,
			Username:    r.ReplyToUsername,
			DisplayName: r.ReplyToDisplayName,
			AvatarURL:   s.optionalMediaURL(r.ReplyToAvatarStorageKey),
		}
	}
	return CommentDTO{
		ID:              r.ID,
		PoemID:          r.PoemID,
		Author:          author,
		ParentID:        parentID,
		ReplyToUser:     replyToUser,
		Content:         r.Content,
		IsDeletedAuthor: r.IsDeletedAuthor,
		LikesCount:      r.LikesCount,
		RepliesCount:    r.RepliesCount,
		IsLiked:         r.IsLiked,
		CreatedAt:       r.CreatedAt,
		UpdatedAt:       r.UpdatedAt,
	}
}

func (s *Service) topLevelRowToCommentDTO(r db.ListTopLevelCommentsByPoemRow) CommentDTO {
	var author *CommentUserDTO
	if !r.IsDeletedAuthor && r.AuthorID.Valid {
		author = &CommentUserDTO{
			ID:          r.AuthorID.UUID,
			Username:    r.AuthorUsername,
			DisplayName: r.AuthorDisplayName,
			AvatarURL:   s.optionalMediaURL(r.AuthorAvatarStorageKey),
		}
	}
	return CommentDTO{
		ID:              r.ID,
		PoemID:          r.PoemID,
		Author:          author,
		ParentID:        nil,
		ReplyToUser:     nil,
		Content:         r.Content,
		IsDeletedAuthor: r.IsDeletedAuthor,
		LikesCount:      r.LikesCount,
		RepliesCount:    r.RepliesCount,
		IsLiked:         r.IsLiked,
		CreatedAt:       r.CreatedAt,
		UpdatedAt:       r.UpdatedAt,
	}
}

func (s *Service) replyRowToCommentDTO(r db.ListRepliesByParentCommentRow) CommentDTO {
	var author *CommentUserDTO
	if !r.IsDeletedAuthor && r.AuthorID.Valid {
		author = &CommentUserDTO{
			ID:          r.AuthorID.UUID,
			Username:    r.AuthorUsername,
			DisplayName: r.AuthorDisplayName,
			AvatarURL:   s.optionalMediaURL(r.AuthorAvatarStorageKey),
		}
	}
	var parentID *uuid.UUID
	if r.ParentID.Valid {
		id := r.ParentID.UUID
		parentID = &id
	}
	var replyToUser *CommentUserDTO
	if r.ReplyToUserVisible && r.ReplyToUserID.Valid {
		replyToUser = &CommentUserDTO{
			ID:          r.ReplyToUserID.UUID,
			Username:    r.ReplyToUsername,
			DisplayName: r.ReplyToDisplayName,
			AvatarURL:   s.optionalMediaURL(r.ReplyToAvatarStorageKey),
		}
	}
	return CommentDTO{
		ID:              r.ID,
		PoemID:          r.PoemID,
		Author:          author,
		ParentID:        parentID,
		ReplyToUser:     replyToUser,
		Content:         r.Content,
		IsDeletedAuthor: r.IsDeletedAuthor,
		LikesCount:      r.LikesCount,
		RepliesCount:    r.RepliesCount,
		IsLiked:         r.IsLiked,
		CreatedAt:       r.CreatedAt,
		UpdatedAt:       r.UpdatedAt,
	}
}

func isParentCommentReadable(p db.GetParentCommentForReadRow) bool {
	if p.ParentID.Valid || p.IsHidden {
		return false
	}
	if !isPoemPubliclyAccessible(p.PoemStatus, p.PoemIsHidden, p.PoemAuthorStatus, p.IsPoemAuthorBlocked) {
		return false
	}
	if p.IsDeletedAuthor {
		return true
	}
	return p.AuthorID.Valid && p.CommentAuthorStatus == "active" && !p.IsCommentAuthorBlocked
}

func isReplyTargetAccessible(c db.GetCommentForReplyTargetForUpdateRow, poemID uuid.UUID) bool {
	if c.PoemID != poemID || c.IsHidden {
		return false
	}
	if c.IsDeletedAuthor {
		return true
	}
	return c.AuthorID.Valid && c.AuthorStatus == "active" && !c.IsAuthorBlocked
}

func isCommentVisibleForMutation(c db.GetCommentWithPoemForUpdateRow, disallowAnonymized bool) bool {
	if c.IsHidden {
		return false
	}
	if !isPoemPubliclyAccessible(c.PoemStatus, c.PoemIsHidden, c.PoemAuthorStatus, c.IsPoemAuthorBlocked) {
		return false
	}
	if c.IsDeletedAuthor {
		return !disallowAnonymized
	}
	return c.AuthorID.Valid && c.CommentAuthorStatus == "active" && !c.IsCommentAuthorBlocked
}
