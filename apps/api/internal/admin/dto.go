// Package admin implements RBAC-protected moderation queues, content visibility controls,
// user suspension/unsuspension with session revocation, and immutable audit logs.
package admin

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

// Report status, user status, and immutable audit log action constants.
const (
	minReasonRunes = 1
	maxReasonRunes = 500
	maxExcerptRune = 240

	ReportStatusOpen      = "open"
	ReportStatusResolved  = "resolved"
	ReportStatusDismissed = "dismissed"

	UserStatusActive    = "active"
	UserStatusSuspended = "suspended"

	ActionHidePoem      = "hide_poem"
	ActionUnhidePoem    = "unhide_poem"
	ActionHideComment   = "hide_comment"
	ActionUnhideComment = "unhide_comment"
	ActionSuspendUser   = "suspend_user"
	ActionUnsuspendUser = "unsuspend_user"
	ActionResolveReport = "resolve_report"
	ActionDismissReport = "dismiss_report"
)

// UserRefDTO represents a compact non-PII user reference in moderation queues and audit logs.
type UserRefDTO struct {
	ID          uuid.UUID `json:"id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"displayName"`
	Role        string    `json:"role"`
	Status      string    `json:"status"`
}

// ReportPoemTargetDTO summarizes a reported poem (including hidden/non-published states).
type ReportPoemTargetDTO struct {
	ID             uuid.UUID   `json:"id"`
	Title          string      `json:"title"`
	ContentExcerpt string      `json:"contentExcerpt"`
	Language       string      `json:"language"`
	Status         string      `json:"status"`
	IsHidden       bool        `json:"isHidden"`
	Author         *UserRefDTO `json:"author"`
}

// ReportCommentTargetDTO summarizes a reported comment (including hidden/anonymized states).
type ReportCommentTargetDTO struct {
	ID              uuid.UUID   `json:"id"`
	PoemID          uuid.UUID   `json:"poemId"`
	Content         string      `json:"content"`
	IsHidden        bool        `json:"isHidden"`
	IsDeletedAuthor bool        `json:"isDeletedAuthor"`
	Author          *UserRefDTO `json:"author"`
}

// ReportUserTargetDTO summarizes a reported user account.
type ReportUserTargetDTO struct {
	ID          uuid.UUID `json:"id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"displayName"`
	Role        string    `json:"role"`
	Status      string    `json:"status"`
	PoemsCount  int32     `json:"poemsCount"`
}

// ReportTargetDTO wraps the typed moderation target preview (or exists=false if deleted).
type ReportTargetDTO struct {
	Exists  bool                    `json:"exists"`
	Poem    *ReportPoemTargetDTO    `json:"poem,omitempty"`
	Comment *ReportCommentTargetDTO `json:"comment,omitempty"`
	User    *ReportUserTargetDTO    `json:"user,omitempty"`
}

// ModerationReportDTO represents a moderation report with reporter, resolver, and live target preview.
type ModerationReportDTO struct {
	ID             uuid.UUID       `json:"id"`
	TargetType     string          `json:"targetType" enum:"poem,comment,user"`
	TargetID       uuid.UUID       `json:"targetId"`
	Reason         string          `json:"reason"`
	Details        string          `json:"details"`
	Status         string          `json:"status" enum:"open,resolved,dismissed"`
	ResolutionNote string          `json:"resolutionNote"`
	CreatedAt      time.Time       `json:"createdAt"`
	ResolvedAt     *time.Time      `json:"resolvedAt"`
	Reporter       *UserRefDTO     `json:"reporter"`
	ResolvedBy     *UserRefDTO     `json:"resolvedBy"`
	Target         ReportTargetDTO `json:"target"`
}

// PoemVisibilityDTO represents the result of hiding or unhiding a poem.
type PoemVisibilityDTO struct {
	PoemID           uuid.UUID `json:"poemId"`
	AuthorID         uuid.UUID `json:"authorId"`
	Status           string    `json:"status"`
	IsHidden         bool      `json:"isHidden"`
	AuthorPoemsCount int32     `json:"authorPoemsCount"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// CommentVisibilityDTO represents the result of hiding or unhiding a comment.
type CommentVisibilityDTO struct {
	CommentID uuid.UUID  `json:"commentId"`
	PoemID    uuid.UUID  `json:"poemId"`
	AuthorID  *uuid.UUID `json:"authorId"`
	IsHidden  bool       `json:"isHidden"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

// UserStatusDTO represents the result of suspending or unsuspending a user account.
type UserStatusDTO struct {
	UserID    uuid.UUID `json:"userId"`
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	Status    string    `json:"status" enum:"active,suspended"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// AuditLogDTO represents an immutable admin moderation audit log entry.
type AuditLogDTO struct {
	ID         uuid.UUID   `json:"id"`
	Admin      *UserRefDTO `json:"admin"`
	Action     string      `json:"action" enum:"hide_poem,unhide_poem,hide_comment,unhide_comment,suspend_user,unsuspend_user,resolve_report,dismiss_report"`
	TargetType string      `json:"targetType" enum:"poem,comment,user,report"`
	TargetID   uuid.UUID   `json:"targetId"`
	ReportID   *uuid.UUID  `json:"reportId"`
	Reason     string      `json:"reason"`
	CreatedAt  time.Time   `json:"createdAt"`
}

// ReportListResult bundles a cursor-paginated page of ModerationReportDTO items.
type ReportListResult struct {
	Items      []ModerationReportDTO
	Pagination platform.PaginationDTO
}

// AuditLogListResult bundles a cursor-paginated page of AuditLogDTO items.
type AuditLogListResult struct {
	Items      []AuditLogDTO
	Pagination platform.PaginationDTO
}

// ListReportsInput holds query parameters for GET /api/v1/admin/reports.
type ListReportsInput struct {
	Status string
	Limit  int
	Cursor string
}

// CleanListReportsInput holds validated query parameters for GET /api/v1/admin/reports.
type CleanListReportsInput struct {
	Status string
	Limit  int32
	Cursor *platform.Cursor
}

// ResolveReportInput holds body fields for POST /api/v1/admin/reports/{reportId}/resolve.
type ResolveReportInput struct {
	Resolution string
	Reason     string
}

// CleanResolveReportInput holds validated fields for resolving or dismissing a report.
type CleanResolveReportInput struct {
	Resolution string
	Reason     string
}

// SetVisibilityInput holds body fields for poem and comment visibility endpoints.
type SetVisibilityInput struct {
	IsHidden bool
	Reason   string
	ReportID *string
}

// CleanSetVisibilityInput holds validated fields for setting poem or comment visibility.
type CleanSetVisibilityInput struct {
	IsHidden bool
	Reason   string
	ReportID uuid.NullUUID
}

// SetUserStatusInput holds body fields for POST /api/v1/admin/users/{userId}/status.
type SetUserStatusInput struct {
	Status   string
	Reason   string
	ReportID *string
}

// CleanSetUserStatusInput holds validated fields for updating a user's status.
type CleanSetUserStatusInput struct {
	Status   string
	Reason   string
	ReportID uuid.NullUUID
}

// ListAuditLogsInput holds query parameters for GET /api/v1/admin/audit-logs.
type ListAuditLogsInput struct {
	Limit      int
	Cursor     string
	Action     string
	TargetType string
}

// CleanListAuditLogsInput holds validated query parameters for GET /api/v1/admin/audit-logs.
type CleanListAuditLogsInput struct {
	Limit      int32
	Cursor     *platform.Cursor
	Action     string
	TargetType string
}

// ValidateListReportsInput normalizes and validates report queue query parameters.
func ValidateListReportsInput(in ListReportsInput) (CleanListReportsInput, *platform.ErrorResponse) {
	status := strings.ToLower(strings.TrimSpace(in.Status))
	if status == "" {
		status = ReportStatusOpen
	}
	switch status {
	case ReportStatusOpen, ReportStatusResolved, ReportStatusDismissed:
	default:
		return CleanListReportsInput{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"status": {"Must be one of open, resolved, or dismissed."},
		})
	}

	limit, errResp := platform.ValidatePageLimit(in.Limit)
	if errResp != nil {
		return CleanListReportsInput{}, errResp
	}

	cursor, errResp := platform.DecodeCursor(in.Cursor)
	if errResp != nil {
		return CleanListReportsInput{}, errResp
	}

	return CleanListReportsInput{
		Status: status,
		Limit:  limit,
		Cursor: cursor,
	}, nil
}

// ValidateResolveReportInput validates report resolution choice and moderation reason.
func ValidateResolveReportInput(in ResolveReportInput) (CleanResolveReportInput, map[string][]string) {
	fields := make(map[string][]string)

	resolution := strings.ToLower(strings.TrimSpace(in.Resolution))
	switch resolution {
	case ReportStatusResolved, ReportStatusDismissed:
	default:
		fields["resolution"] = append(fields["resolution"], "Must be resolved or dismissed.")
	}

	reason := validateModerationReason(in.Reason, fields)
	if len(fields) > 0 {
		return CleanResolveReportInput{}, fields
	}

	return CleanResolveReportInput{
		Resolution: resolution,
		Reason:     reason,
	}, nil
}

// ValidateSetVisibilityInput validates moderation reason and optional reportId UUID.
func ValidateSetVisibilityInput(in SetVisibilityInput) (CleanSetVisibilityInput, map[string][]string) {
	fields := make(map[string][]string)

	reason := validateModerationReason(in.Reason, fields)
	reportID := validateOptionalUUID(in.ReportID, fields)
	if len(fields) > 0 {
		return CleanSetVisibilityInput{}, fields
	}

	return CleanSetVisibilityInput{
		IsHidden: in.IsHidden,
		Reason:   reason,
		ReportID: reportID,
	}, nil
}

// ValidateSetUserStatusInput validates target user status, moderation reason, and optional reportId UUID.
func ValidateSetUserStatusInput(in SetUserStatusInput) (CleanSetUserStatusInput, map[string][]string) {
	fields := make(map[string][]string)

	status := strings.ToLower(strings.TrimSpace(in.Status))
	switch status {
	case UserStatusActive, UserStatusSuspended:
	default:
		fields["status"] = append(fields["status"], "Must be active or suspended.")
	}

	reason := validateModerationReason(in.Reason, fields)
	reportID := validateOptionalUUID(in.ReportID, fields)
	if len(fields) > 0 {
		return CleanSetUserStatusInput{}, fields
	}

	return CleanSetUserStatusInput{
		Status:   status,
		Reason:   reason,
		ReportID: reportID,
	}, nil
}

// ValidateListAuditLogsInput normalizes and validates audit log filter and pagination parameters.
func ValidateListAuditLogsInput(in ListAuditLogsInput) (CleanListAuditLogsInput, *platform.ErrorResponse) {
	fields := make(map[string][]string)

	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action != "" && !isValidAuditAction(action) {
		fields["action"] = append(fields["action"], "Must be a valid admin audit action.")
	}

	targetType := strings.ToLower(strings.TrimSpace(in.TargetType))
	if targetType != "" {
		switch targetType {
		case "poem", "comment", "user", "report":
		default:
			fields["targetType"] = append(fields["targetType"], "Must be one of poem, comment, user, or report.")
		}
	}

	if len(fields) > 0 {
		return CleanListAuditLogsInput{}, platform.ValidationError("One or more fields are invalid.", fields)
	}

	limit, errResp := platform.ValidatePageLimit(in.Limit)
	if errResp != nil {
		return CleanListAuditLogsInput{}, errResp
	}

	cursor, errResp := platform.DecodeCursor(in.Cursor)
	if errResp != nil {
		return CleanListAuditLogsInput{}, errResp
	}

	return CleanListAuditLogsInput{
		Limit:      limit,
		Cursor:     cursor,
		Action:     action,
		TargetType: targetType,
	}, nil
}

// ExcerptContent returns a rune-safe content preview capped at maxRunes (240 by default).
func ExcerptContent(content string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	normalized := strings.TrimSpace(textnorm.NormalizeNFC(content))
	if utf8.RuneCountInString(normalized) <= maxRunes {
		return normalized
	}
	runes := []rune(normalized)
	if maxRunes == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

func validateModerationReason(raw string, fields map[string][]string) string {
	clean := strings.TrimSpace(textnorm.NormalizeNFC(raw))
	rc := utf8.RuneCountInString(clean)
	if rc < minReasonRunes || rc > maxReasonRunes {
		fields["reason"] = append(fields["reason"], "Must be between 1 and 500 characters.")
	}
	return clean
}

func validateOptionalUUID(raw *string, fields map[string][]string) uuid.NullUUID {
	if raw == nil {
		return uuid.NullUUID{}
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return uuid.NullUUID{}
	}
	parsed, err := uuid.Parse(trimmed)
	if err != nil || parsed == uuid.Nil {
		fields["reportId"] = append(fields["reportId"], "Must be a valid UUID.")
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: parsed, Valid: true}
}

func isValidAuditAction(action string) bool {
	switch action {
	case ActionHidePoem,
		ActionUnhidePoem,
		ActionHideComment,
		ActionUnhideComment,
		ActionSuspendUser,
		ActionUnsuspendUser,
		ActionResolveReport,
		ActionDismissReport:
		return true
	default:
		return false
	}
}
