package admin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

const errConflictCode = "CONFLICT"

// Service implements RBAC-protected moderation queues, visibility controls,
// user status management, and immutable audit logging.
type Service struct {
	pool       *pgxpool.Pool
	queries    db.Querier
	sseRevoker func(ctx context.Context, userID uuid.UUID) error
	logger     *slog.Logger
	now        func() time.Time
}

// NewService constructs an admin Service.
func NewService(pool *pgxpool.Pool, queries db.Querier, logger *slog.Logger) *Service {
	if logger == nil {
		logger = platform.NewLogger(nil)
	}
	return &Service{
		pool:    pool,
		queries: queries,
		logger:  logger,
		now:     time.Now,
	}
}

// WithClock overrides the clock used by Service (for deterministic tests).
func (s *Service) WithClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// WithSSERevoker configures an optional post-commit callback to close active SSE streams on suspension.
func (s *Service) WithSSERevoker(revoker func(ctx context.Context, userID uuid.UUID) error) {
	s.sseRevoker = revoker
}

type adminReportRow struct {
	ID                    uuid.UUID
	ReporterID            uuid.NullUUID
	TargetType            string
	TargetID              uuid.UUID
	Reason                string
	Details               string
	Status                string
	ResolvedBy            uuid.NullUUID
	ResolutionNote        string
	CreatedAt             time.Time
	ResolvedAt            *time.Time
	ReporterUsername      string
	ReporterDisplayName   string
	ReporterRole          string
	ReporterStatus        string
	ResolvedByUsername    string
	ResolvedByDisplayName string
	ResolvedByRole        string
	ResolvedByStatus      string
}

// ListReports returns a cursor-paginated moderation report queue enriched with live target previews.
func (s *Service) ListReports(ctx context.Context, in ListReportsInput) (ReportListResult, *platform.ErrorResponse) {
	clean, errResp := ValidateListReportsInput(in)
	if errResp != nil {
		return ReportListResult{}, errResp
	}
	if s.queries == nil {
		return ReportListResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	var cursorTS *time.Time
	var cursorID uuid.NullUUID
	if clean.Cursor != nil {
		ts := clean.Cursor.Timestamp
		cursorTS = &ts
		cursorID = uuid.NullUUID{UUID: clean.Cursor.ID, Valid: true}
	}

	var rows []adminReportRow
	if clean.Status == ReportStatusOpen {
		openRows, err := s.queries.ListAdminReportsOpen(ctx, db.ListAdminReportsOpenParams{
			CursorTs:  cursorTS,
			CursorID:  cursorID,
			PageLimit: clean.Limit + 1,
		})
		if err != nil {
			return ReportListResult{}, platform.Internal(fmt.Errorf("list open admin reports: %w", err))
		}
		rows = make([]adminReportRow, 0, len(openRows))
		for _, r := range openRows {
			rows = append(rows, adminReportRow(r))
		}
	} else {
		closedRows, err := s.queries.ListAdminReportsClosed(ctx, db.ListAdminReportsClosedParams{
			Status:    clean.Status,
			CursorTs:  cursorTS,
			CursorID:  cursorID,
			PageLimit: clean.Limit + 1,
		})
		if err != nil {
			return ReportListResult{}, platform.Internal(fmt.Errorf("list closed admin reports (%s): %w", clean.Status, err))
		}
		rows = make([]adminReportRow, 0, len(closedRows))
		for _, r := range closedRows {
			rows = append(rows, adminReportRow(r))
		}
	}

	hasMore := len(rows) > int(clean.Limit)
	if hasMore {
		rows = rows[:clean.Limit]
	}

	items, errResp := s.hydrateReports(ctx, rows)
	if errResp != nil {
		return ReportListResult{}, errResp
	}

	var nextCursor string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		if clean.Status == ReportStatusOpen {
			nextCursor = platform.EncodeCursor(last.CreatedAt, last.ID)
		} else {
			ts := last.CreatedAt
			if last.ResolvedAt != nil {
				ts = *last.ResolvedAt
			}
			nextCursor = platform.EncodeCursor(ts, last.ID)
		}
	}

	return ReportListResult{
		Items:      items,
		Pagination: platform.PaginationDTO{NextCursor: nextCursor, HasMore: hasMore},
	}, nil
}

// ResolveReport resolves or dismisses an open report and writes an immutable audit log entry.
func (s *Service) ResolveReport(ctx context.Context, adminID, reportID uuid.UUID, in ResolveReportInput) (ModerationReportDTO, *platform.ErrorResponse) {
	clean, fields := ValidateResolveReportInput(in)
	if len(fields) > 0 {
		return ModerationReportDTO{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if s.pool == nil || s.queries == nil {
		return ModerationReportDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return ModerationReportDTO{}, platform.Internal(fmt.Errorf("begin resolve report tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	report, err := qtx.GetReportByIDForUpdate(ctx, reportID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ModerationReportDTO{}, platform.NotFound(platform.CodeNotFound, "Report not found.")
	}
	if err != nil {
		return ModerationReportDTO{}, platform.Internal(fmt.Errorf("lock report %s: %w", reportID, err))
	}
	if report.Status != ReportStatusOpen {
		return ModerationReportDTO{}, platform.Conflict(errConflictCode, "Report has already been closed.")
	}

	now := s.now().UTC()
	if _, err := qtx.ResolveReport(ctx, db.ResolveReportParams{
		ID:             reportID,
		Status:         clean.Resolution,
		ResolvedBy:     uuid.NullUUID{UUID: adminID, Valid: true},
		ResolutionNote: clean.Reason,
		ResolvedAt:     &now,
	}); err != nil {
		return ModerationReportDTO{}, platform.Internal(fmt.Errorf("resolve report %s: %w", reportID, err))
	}

	action := ActionResolveReport
	if clean.Resolution == ReportStatusDismissed {
		action = ActionDismissReport
	}
	if err := insertAuditLog(ctx, qtx, adminID, action, "report", reportID, uuid.NullUUID{UUID: reportID, Valid: true}, clean.Reason); err != nil {
		return ModerationReportDTO{}, platform.Internal(fmt.Errorf("audit resolve report %s: %w", reportID, err))
	}

	if err := tx.Commit(ctx); err != nil {
		return ModerationReportDTO{}, platform.Internal(fmt.Errorf("commit resolve report tx: %w", err))
	}

	row, err := s.queries.GetAdminReportByID(ctx, reportID)
	if err != nil {
		return ModerationReportDTO{}, platform.Internal(fmt.Errorf("reload report %s: %w", reportID, err))
	}
	items, errResp := s.hydrateReports(ctx, []adminReportRow{adminReportRow(row)})
	if errResp != nil {
		return ModerationReportDTO{}, errResp
	}
	if len(items) == 0 {
		return ModerationReportDTO{}, platform.NotFound(platform.CodeNotFound, "Report not found.")
	}
	return items[0], nil
}

// SetPoemVisibility hides or unhides a poem, atomically updating published author poems_count and writing an audit log.
func (s *Service) SetPoemVisibility(ctx context.Context, adminID, poemID uuid.UUID, in SetVisibilityInput) (PoemVisibilityDTO, *platform.ErrorResponse) {
	clean, fields := ValidateSetVisibilityInput(in)
	if len(fields) > 0 {
		return PoemVisibilityDTO{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if s.pool == nil || s.queries == nil {
		return PoemVisibilityDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return PoemVisibilityDTO{}, platform.Internal(fmt.Errorf("begin poem visibility tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	// Lock order: poems -> users.
	poem, err := qtx.GetPoemByIDForUpdate(ctx, poemID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PoemVisibilityDTO{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}
	if err != nil {
		return PoemVisibilityDTO{}, platform.Internal(fmt.Errorf("lock poem %s: %w", poemID, err))
	}

	if clean.ReportID.Valid {
		if errResp := ensureReportExists(ctx, qtx, clean.ReportID.UUID); errResp != nil {
			return PoemVisibilityDTO{}, errResp
		}
	}

	if poem.IsHidden == clean.IsHidden {
		if clean.IsHidden {
			return PoemVisibilityDTO{}, platform.Conflict(errConflictCode, "Poem is already hidden.")
		}
		return PoemVisibilityDTO{}, platform.Conflict(errConflictCode, "Poem is already visible.")
	}

	updatedPoem, err := qtx.SetPoemHidden(ctx, db.SetPoemHiddenParams{
		ID:       poemID,
		IsHidden: clean.IsHidden,
	})
	if err != nil {
		return PoemVisibilityDTO{}, platform.Internal(fmt.Errorf("set poem %s hidden=%t: %w", poemID, clean.IsHidden, err))
	}

	var authorPoemsCount int32
	if poem.Status == "published" {
		delta := int32(1)
		if clean.IsHidden {
			delta = -1
		}
		authorPoemsCount, err = qtx.AdjustUserPoemsCountForModeration(ctx, db.AdjustUserPoemsCountForModerationParams{
			Delta:  delta,
			UserID: poem.AuthorID,
		})
		if err != nil {
			return PoemVisibilityDTO{}, platform.Internal(fmt.Errorf("adjust poems_count for user %s: %w", poem.AuthorID, err))
		}
	} else {
		authorPoemsCount, err = qtx.GetUserPoemsCount(ctx, poem.AuthorID)
		if err != nil {
			return PoemVisibilityDTO{}, platform.Internal(fmt.Errorf("get poems_count for user %s: %w", poem.AuthorID, err))
		}
	}

	action := ActionUnhidePoem
	if clean.IsHidden {
		action = ActionHidePoem
	}
	if err := insertAuditLog(ctx, qtx, adminID, action, "poem", poemID, clean.ReportID, clean.Reason); err != nil {
		return PoemVisibilityDTO{}, platform.Internal(fmt.Errorf("audit poem visibility %s: %w", poemID, err))
	}

	if err := tx.Commit(ctx); err != nil {
		return PoemVisibilityDTO{}, platform.Internal(fmt.Errorf("commit poem visibility tx: %w", err))
	}

	return PoemVisibilityDTO{
		PoemID:           updatedPoem.ID,
		AuthorID:         updatedPoem.AuthorID,
		Status:           updatedPoem.Status,
		IsHidden:         updatedPoem.IsHidden,
		AuthorPoemsCount: authorPoemsCount,
		UpdatedAt:        updatedPoem.UpdatedAt,
	}, nil
}

// SetCommentVisibility hides or unhides a comment without modifying poems.comments_count or comments.replies_count.
func (s *Service) SetCommentVisibility(ctx context.Context, adminID, commentID uuid.UUID, in SetVisibilityInput) (CommentVisibilityDTO, *platform.ErrorResponse) {
	clean, fields := ValidateSetVisibilityInput(in)
	if len(fields) > 0 {
		return CommentVisibilityDTO{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if s.pool == nil || s.queries == nil {
		return CommentVisibilityDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return CommentVisibilityDTO{}, platform.Internal(fmt.Errorf("begin comment visibility tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	comment, err := qtx.GetCommentByIDForUpdate(ctx, commentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return CommentVisibilityDTO{}, platform.NotFound(platform.CodeNotFound, "Comment not found.")
	}
	if err != nil {
		return CommentVisibilityDTO{}, platform.Internal(fmt.Errorf("lock comment %s: %w", commentID, err))
	}

	if clean.ReportID.Valid {
		if errResp := ensureReportExists(ctx, qtx, clean.ReportID.UUID); errResp != nil {
			return CommentVisibilityDTO{}, errResp
		}
	}

	if comment.IsHidden == clean.IsHidden {
		if clean.IsHidden {
			return CommentVisibilityDTO{}, platform.Conflict(errConflictCode, "Comment is already hidden.")
		}
		return CommentVisibilityDTO{}, platform.Conflict(errConflictCode, "Comment is already visible.")
	}

	updated, err := qtx.SetCommentHidden(ctx, db.SetCommentHiddenParams{
		ID:       commentID,
		IsHidden: clean.IsHidden,
	})
	if err != nil {
		return CommentVisibilityDTO{}, platform.Internal(fmt.Errorf("set comment %s hidden=%t: %w", commentID, clean.IsHidden, err))
	}

	action := ActionUnhideComment
	if clean.IsHidden {
		action = ActionHideComment
	}
	if err := insertAuditLog(ctx, qtx, adminID, action, "comment", commentID, clean.ReportID, clean.Reason); err != nil {
		return CommentVisibilityDTO{}, platform.Internal(fmt.Errorf("audit comment visibility %s: %w", commentID, err))
	}

	if err := tx.Commit(ctx); err != nil {
		return CommentVisibilityDTO{}, platform.Internal(fmt.Errorf("commit comment visibility tx: %w", err))
	}

	return CommentVisibilityDTO{
		CommentID: updated.ID,
		PoemID:    updated.PoemID,
		AuthorID:  nullUUIDPtr(updated.AuthorID),
		IsHidden:  updated.IsHidden,
		UpdatedAt: updated.UpdatedAt,
	}, nil
}

// SetUserStatus suspends or unsuspends a non-admin user; suspending bumps token_version,
// revokes all active refresh tokens, and closes active SSE streams post-commit.
func (s *Service) SetUserStatus(ctx context.Context, adminID, targetUserID uuid.UUID, in SetUserStatusInput) (UserStatusDTO, *platform.ErrorResponse) {
	clean, fields := ValidateSetUserStatusInput(in)
	if len(fields) > 0 {
		return UserStatusDTO{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if targetUserID == adminID {
		return UserStatusDTO{}, platform.Forbidden(platform.CodeForbidden, "You cannot modify your own account status.")
	}
	if s.pool == nil || s.queries == nil {
		return UserStatusDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return UserStatusDTO{}, platform.Internal(fmt.Errorf("begin user status tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	// Lock order: users -> refresh_tokens.
	target, err := qtx.GetUserByIDForUpdate(ctx, targetUserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return UserStatusDTO{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}
	if err != nil {
		return UserStatusDTO{}, platform.Internal(fmt.Errorf("lock user %s: %w", targetUserID, err))
	}
	if target.Role == "admin" {
		return UserStatusDTO{}, platform.Forbidden(platform.CodeForbidden, "Cannot modify status of an administrator account.")
	}

	if clean.ReportID.Valid {
		if errResp := ensureReportExists(ctx, qtx, clean.ReportID.UUID); errResp != nil {
			return UserStatusDTO{}, errResp
		}
	}

	if target.Status == clean.Status {
		return UserStatusDTO{}, platform.Conflict(errConflictCode, fmt.Sprintf("User is already %s.", clean.Status))
	}

	updated, err := qtx.SetUserStatus(ctx, db.SetUserStatusParams{
		ID:     targetUserID,
		Status: clean.Status,
	})
	if err != nil {
		return UserStatusDTO{}, platform.Internal(fmt.Errorf("set user %s status=%s: %w", targetUserID, clean.Status, err))
	}

	if clean.Status == UserStatusSuspended {
		now := s.now().UTC()
		if err := qtx.RevokeAllUserRefreshTokens(ctx, db.RevokeAllUserRefreshTokensParams{
			UserID:    targetUserID,
			RevokedAt: &now,
		}); err != nil {
			return UserStatusDTO{}, platform.Internal(fmt.Errorf("revoke refresh tokens for user %s: %w", targetUserID, err))
		}
	}

	action := ActionUnsuspendUser
	if clean.Status == UserStatusSuspended {
		action = ActionSuspendUser
	}
	if err := insertAuditLog(ctx, qtx, adminID, action, "user", targetUserID, clean.ReportID, clean.Reason); err != nil {
		return UserStatusDTO{}, platform.Internal(fmt.Errorf("audit user status %s: %w", targetUserID, err))
	}

	if err := tx.Commit(ctx); err != nil {
		return UserStatusDTO{}, platform.Internal(fmt.Errorf("commit user status tx: %w", err))
	}

	if clean.Status == UserStatusSuspended && s.sseRevoker != nil {
		if revErr := s.sseRevoker(ctx, targetUserID); revErr != nil {
			s.logger.Warn("admin_suspend_sse_revoke_failed",
				"user_id", targetUserID.String(),
				"request_id", platform.RequestIDFromContext(ctx),
				"error", revErr,
			)
		}
	}

	return UserStatusDTO{
		UserID:    updated.ID,
		Username:  updated.Username,
		Role:      updated.Role,
		Status:    updated.Status,
		UpdatedAt: updated.UpdatedAt,
	}, nil
}

// ListAuditLogs returns a newest-first cursor-paginated list of immutable admin audit logs.
func (s *Service) ListAuditLogs(ctx context.Context, in ListAuditLogsInput) (AuditLogListResult, *platform.ErrorResponse) {
	clean, errResp := ValidateListAuditLogsInput(in)
	if errResp != nil {
		return AuditLogListResult{}, errResp
	}
	if s.queries == nil {
		return AuditLogListResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	var actionArg pgtype.Text
	if clean.Action != "" {
		actionArg = pgtype.Text{String: clean.Action, Valid: true}
	}
	var targetTypeArg pgtype.Text
	if clean.TargetType != "" {
		targetTypeArg = pgtype.Text{String: clean.TargetType, Valid: true}
	}

	var cursorTS *time.Time
	var cursorID uuid.NullUUID
	if clean.Cursor != nil {
		ts := clean.Cursor.Timestamp
		cursorTS = &ts
		cursorID = uuid.NullUUID{UUID: clean.Cursor.ID, Valid: true}
	}

	rows, err := s.queries.ListAdminAuditLogs(ctx, db.ListAdminAuditLogsParams{
		Action:     actionArg,
		TargetType: targetTypeArg,
		CursorTs:   cursorTS,
		CursorID:   cursorID,
		PageLimit:  clean.Limit + 1,
	})
	if err != nil {
		return AuditLogListResult{}, platform.Internal(fmt.Errorf("list admin audit logs: %w", err))
	}

	hasMore := len(rows) > int(clean.Limit)
	if hasMore {
		rows = rows[:clean.Limit]
	}

	items := make([]AuditLogDTO, 0, len(rows))
	for _, r := range rows {
		items = append(items, AuditLogDTO{
			ID:         r.ID,
			Admin:      buildUserRef(r.AdminID, r.AdminUsername, r.AdminDisplayName, r.AdminRole, r.AdminStatus),
			Action:     r.Action,
			TargetType: r.TargetType,
			TargetID:   r.TargetID,
			ReportID:   nullUUIDPtr(r.ReportID),
			Reason:     r.Reason,
			CreatedAt:  r.CreatedAt,
		})
	}

	var nextCursor string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = platform.EncodeCursor(last.CreatedAt, last.ID)
	}

	return AuditLogListResult{
		Items:      items,
		Pagination: platform.PaginationDTO{NextCursor: nextCursor, HasMore: hasMore},
	}, nil
}

func (s *Service) hydrateReports(ctx context.Context, rows []adminReportRow) ([]ModerationReportDTO, *platform.ErrorResponse) {
	if len(rows) == 0 {
		return []ModerationReportDTO{}, nil
	}

	poemIDs := make([]uuid.UUID, 0)
	commentIDs := make([]uuid.UUID, 0)
	userIDs := make([]uuid.UUID, 0)
	seenPoems := make(map[uuid.UUID]struct{})
	seenComments := make(map[uuid.UUID]struct{})
	seenUsers := make(map[uuid.UUID]struct{})

	for _, r := range rows {
		switch r.TargetType {
		case "poem":
			if _, ok := seenPoems[r.TargetID]; !ok {
				seenPoems[r.TargetID] = struct{}{}
				poemIDs = append(poemIDs, r.TargetID)
			}
		case "comment":
			if _, ok := seenComments[r.TargetID]; !ok {
				seenComments[r.TargetID] = struct{}{}
				commentIDs = append(commentIDs, r.TargetID)
			}
		case "user":
			if _, ok := seenUsers[r.TargetID]; !ok {
				seenUsers[r.TargetID] = struct{}{}
				userIDs = append(userIDs, r.TargetID)
			}
		}
	}

	poemTargets := make(map[uuid.UUID]ReportPoemTargetDTO, len(poemIDs))
	if len(poemIDs) > 0 {
		pRows, err := s.queries.ListAdminPoemTargetsByIDs(ctx, poemIDs)
		if err != nil {
			return nil, platform.Internal(fmt.Errorf("batch load poem report targets: %w", err))
		}
		for _, p := range pRows {
			poemTargets[p.ID] = ReportPoemTargetDTO{
				ID:             p.ID,
				Title:          p.Title,
				ContentExcerpt: ExcerptContent(p.Content, maxExcerptRune),
				Language:       p.Language,
				Status:         p.Status,
				IsHidden:       p.IsHidden,
				Author: &UserRefDTO{
					ID:          p.AuthorID,
					Username:    p.AuthorUsername,
					DisplayName: p.AuthorDisplayName,
					Role:        p.AuthorRole,
					Status:      p.AuthorStatus,
				},
			}
		}
	}

	commentTargets := make(map[uuid.UUID]ReportCommentTargetDTO, len(commentIDs))
	if len(commentIDs) > 0 {
		cRows, err := s.queries.ListAdminCommentTargetsByIDs(ctx, commentIDs)
		if err != nil {
			return nil, platform.Internal(fmt.Errorf("batch load comment report targets: %w", err))
		}
		for _, c := range cRows {
			commentTargets[c.ID] = ReportCommentTargetDTO{
				ID:              c.ID,
				PoemID:          c.PoemID,
				Content:         c.Content,
				IsHidden:        c.IsHidden,
				IsDeletedAuthor: c.IsDeletedAuthor,
				Author:          buildUserRef(c.AuthorID, c.AuthorUsername, c.AuthorDisplayName, c.AuthorRole, c.AuthorStatus),
			}
		}
	}

	userTargets := make(map[uuid.UUID]ReportUserTargetDTO, len(userIDs))
	if len(userIDs) > 0 {
		uRows, err := s.queries.ListAdminUserTargetsByIDs(ctx, userIDs)
		if err != nil {
			return nil, platform.Internal(fmt.Errorf("batch load user report targets: %w", err))
		}
		for _, u := range uRows {
			userTargets[u.ID] = ReportUserTargetDTO{
				ID:          u.ID,
				Username:    u.Username,
				DisplayName: u.DisplayName,
				Role:        u.Role,
				Status:      u.Status,
				PoemsCount:  u.PoemsCount,
			}
		}
	}

	items := make([]ModerationReportDTO, 0, len(rows))
	for _, r := range rows {
		var target ReportTargetDTO
		switch r.TargetType {
		case "poem":
			if p, ok := poemTargets[r.TargetID]; ok {
				pCopy := p
				target = ReportTargetDTO{Exists: true, Poem: &pCopy}
			}
		case "comment":
			if c, ok := commentTargets[r.TargetID]; ok {
				cCopy := c
				target = ReportTargetDTO{Exists: true, Comment: &cCopy}
			}
		case "user":
			if u, ok := userTargets[r.TargetID]; ok {
				uCopy := u
				target = ReportTargetDTO{Exists: true, User: &uCopy}
			}
		}

		items = append(items, ModerationReportDTO{
			ID:             r.ID,
			TargetType:     r.TargetType,
			TargetID:       r.TargetID,
			Reason:         r.Reason,
			Details:        r.Details,
			Status:         r.Status,
			ResolutionNote: r.ResolutionNote,
			CreatedAt:      r.CreatedAt,
			ResolvedAt:     r.ResolvedAt,
			Reporter:       buildUserRef(r.ReporterID, r.ReporterUsername, r.ReporterDisplayName, r.ReporterRole, r.ReporterStatus),
			ResolvedBy:     buildUserRef(r.ResolvedBy, r.ResolvedByUsername, r.ResolvedByDisplayName, r.ResolvedByRole, r.ResolvedByStatus),
			Target:         target,
		})
	}
	return items, nil
}

func ensureReportExists(ctx context.Context, qtx *db.Queries, reportID uuid.UUID) *platform.ErrorResponse {
	exists, err := qtx.ReportExistsByID(ctx, reportID)
	if err != nil {
		return platform.Internal(fmt.Errorf("check report %s existence: %w", reportID, err))
	}
	if !exists {
		return platform.NotFound(platform.CodeNotFound, "Report not found.")
	}
	return nil
}

func insertAuditLog(
	ctx context.Context,
	qtx *db.Queries,
	adminID uuid.UUID,
	action string,
	targetType string,
	targetID uuid.UUID,
	reportID uuid.NullUUID,
	reason string,
) error {
	logID, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("generate audit log id: %w", err)
	}
	if _, err := qtx.InsertAdminAuditLog(ctx, db.InsertAdminAuditLogParams{
		ID:         logID,
		AdminID:    uuid.NullUUID{UUID: adminID, Valid: true},
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		ReportID:   reportID,
		Reason:     reason,
	}); err != nil {
		return err
	}
	return nil
}

func buildUserRef(id uuid.NullUUID, username, displayName, role, status string) *UserRefDTO {
	if !id.Valid || username == "" {
		return nil
	}
	return &UserRefDTO{
		ID:          id.UUID,
		Username:    username,
		DisplayName: displayName,
		Role:        role,
		Status:      status,
	}
}

func nullUUIDPtr(id uuid.NullUUID) *uuid.UUID {
	if !id.Valid {
		return nil
	}
	v := id.UUID
	return &v
}
