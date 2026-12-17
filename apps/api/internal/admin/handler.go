package admin

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

// ListReportsHTTPInput binds GET /api/v1/admin/reports.
type ListReportsHTTPInput struct {
	Status string `query:"status" default:"open" doc:"Filter by report status: open, resolved, or dismissed"`
	Limit  int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// ResolveReportRequestBody defines the JSON payload for POST /api/v1/admin/reports/{reportId}/resolve.
type ResolveReportRequestBody struct {
	Resolution string `json:"resolution" enum:"resolved,dismissed" doc:"Resolution outcome: resolved or dismissed"`
	Reason     string `json:"reason" doc:"Moderation note (1-500 characters)"`
}

// ResolveReportHTTPInput binds POST /api/v1/admin/reports/{reportId}/resolve.
type ResolveReportHTTPInput struct {
	ReportID string `path:"reportId" doc:"UUIDv7 report ID"`
	Body     ResolveReportRequestBody
}

// SetVisibilityRequestBody defines the JSON payload for poem/comment visibility moderation.
type SetVisibilityRequestBody struct {
	IsHidden bool    `json:"isHidden" doc:"Target visibility state (true to hide, false to unhide)"`
	Reason   string  `json:"reason" doc:"Moderation reason (1-500 characters)"`
	ReportID *string `json:"reportId,omitempty" doc:"Optional linked report UUIDv7"`
}

// SetPoemVisibilityHTTPInput binds POST /api/v1/admin/poems/{poemId}/visibility.
type SetPoemVisibilityHTTPInput struct {
	PoemID string `path:"poemId" doc:"UUIDv7 poem ID"`
	Body   SetVisibilityRequestBody
}

// SetCommentVisibilityHTTPInput binds POST /api/v1/admin/comments/{commentId}/visibility.
type SetCommentVisibilityHTTPInput struct {
	CommentID string `path:"commentId" doc:"UUIDv7 comment ID"`
	Body      SetVisibilityRequestBody
}

// SetUserStatusRequestBody defines the JSON payload for POST /api/v1/admin/users/{userId}/status.
type SetUserStatusRequestBody struct {
	Status   string  `json:"status" enum:"active,suspended" doc:"Target account status: active or suspended"`
	Reason   string  `json:"reason" doc:"Moderation reason (1-500 characters)"`
	ReportID *string `json:"reportId,omitempty" doc:"Optional linked report UUIDv7"`
}

// SetUserStatusHTTPInput binds POST /api/v1/admin/users/{userId}/status.
type SetUserStatusHTTPInput struct {
	UserID string `path:"userId" doc:"UUIDv7 user ID"`
	Body   SetUserStatusRequestBody
}

// ListAuditLogsHTTPInput binds GET /api/v1/admin/audit-logs.
type ListAuditLogsHTTPInput struct {
	Limit      int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor     string `query:"cursor" doc:"Opaque base64url pagination cursor"`
	Action     string `query:"action" doc:"Optional filter by admin action"`
	TargetType string `query:"targetType" doc:"Optional filter by targetType (poem, comment, user, report)"`
}

// ReportListOutput wraps a cursor-paginated list of ModerationReportDTO items.
type ReportListOutput struct {
	Body struct {
		Data       []ModerationReportDTO  `json:"data"`
		Pagination platform.PaginationDTO `json:"pagination"`
	}
}

// ReportOutput wraps a single ModerationReportDTO.
type ReportOutput struct {
	Body struct {
		Data ModerationReportDTO `json:"data"`
	}
}

// PoemVisibilityOutput wraps PoemVisibilityDTO.
type PoemVisibilityOutput struct {
	Body struct {
		Data PoemVisibilityDTO `json:"data"`
	}
}

// CommentVisibilityOutput wraps CommentVisibilityDTO.
type CommentVisibilityOutput struct {
	Body struct {
		Data CommentVisibilityDTO `json:"data"`
	}
}

// UserStatusOutput wraps UserStatusDTO.
type UserStatusOutput struct {
	Body struct {
		Data UserStatusDTO `json:"data"`
	}
}

// AuditLogListOutput wraps a cursor-paginated list of AuditLogDTO items.
type AuditLogListOutput struct {
	Body struct {
		Data       []AuditLogDTO          `json:"data"`
		Pagination platform.PaginationDTO `json:"pagination"`
	}
}

// RegisterRoutes mounts all 6 RBAC-protected admin moderation and audit-log endpoints onto v1.
func RegisterRoutes(v1 *huma.Group, svc *Service, authSvc *auth.Service, limiter *platform.RateLimiter) {
	adminRead := huma.Middlewares{auth.RequireAdmin(authSvc)}
	adminWrite := huma.Middlewares{auth.RequireAdmin(authSvc)}
	if limiter != nil {
		subjectFn := func(ctx huma.Context) string {
			if p, ok := auth.PrincipalFromContext(ctx.Context()); ok {
				return p.UserID.String()
			}
			return platform.ClientIPFromAddr(ctx.RemoteAddr())
		}
		adminRead = append(adminRead, limiter.HumaMiddleware(platform.RateLimitRead, subjectFn))
		adminWrite = append(adminWrite, limiter.HumaMiddleware(platform.RateLimitSocialWrite, subjectFn))
	}

	huma.Register(v1, huma.Operation{
		OperationID: "admin-list-reports",
		Method:      http.MethodGet,
		Path:        "/admin/reports",
		Tags:        []string{"Admin"},
		Summary:     "List moderation reports by status",
		Middlewares: adminRead,
	}, func(ctx context.Context, input *ListReportsHTTPInput) (*ReportListOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Admin service unavailable.")
		}
		res, errResp := svc.ListReports(ctx, ListReportsInput{
			Status: input.Status,
			Limit:  input.Limit,
			Cursor: input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &ReportListOutput{}
		out.Body.Data = res.Items
		out.Body.Pagination = res.Pagination
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "admin-resolve-report",
		Method:      http.MethodPost,
		Path:        "/admin/reports/{reportId}/resolve",
		Tags:        []string{"Admin"},
		Summary:     "Resolve or dismiss an open moderation report",
		Middlewares: adminWrite,
	}, func(ctx context.Context, input *ResolveReportHTTPInput) (*ReportOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Admin service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		reportID, err := parseNonNilUUID(input.ReportID)
		if err != nil {
			return nil, platform.BadRequest("Invalid report ID.")
		}
		dto, errResp := svc.ResolveReport(ctx, principal.UserID, reportID, ResolveReportInput{
			Resolution: input.Body.Resolution,
			Reason:     input.Body.Reason,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &ReportOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "admin-set-poem-visibility",
		Method:      http.MethodPost,
		Path:        "/admin/poems/{poemId}/visibility",
		Tags:        []string{"Admin"},
		Summary:     "Hide or unhide a poem with audit logging",
		Middlewares: adminWrite,
	}, func(ctx context.Context, input *SetPoemVisibilityHTTPInput) (*PoemVisibilityOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Admin service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		poemID, err := parseNonNilUUID(input.PoemID)
		if err != nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		dto, errResp := svc.SetPoemVisibility(ctx, principal.UserID, poemID, SetVisibilityInput{
			IsHidden: input.Body.IsHidden,
			Reason:   input.Body.Reason,
			ReportID: input.Body.ReportID,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &PoemVisibilityOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "admin-set-comment-visibility",
		Method:      http.MethodPost,
		Path:        "/admin/comments/{commentId}/visibility",
		Tags:        []string{"Admin"},
		Summary:     "Hide or unhide a comment with audit logging",
		Middlewares: adminWrite,
	}, func(ctx context.Context, input *SetCommentVisibilityHTTPInput) (*CommentVisibilityOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Admin service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		commentID, err := parseNonNilUUID(input.CommentID)
		if err != nil {
			return nil, platform.BadRequest("Invalid comment ID.")
		}
		dto, errResp := svc.SetCommentVisibility(ctx, principal.UserID, commentID, SetVisibilityInput{
			IsHidden: input.Body.IsHidden,
			Reason:   input.Body.Reason,
			ReportID: input.Body.ReportID,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &CommentVisibilityOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "admin-set-user-status",
		Method:      http.MethodPost,
		Path:        "/admin/users/{userId}/status",
		Tags:        []string{"Admin"},
		Summary:     "Suspend or unsuspend a user account with session revocation",
		Middlewares: adminWrite,
	}, func(ctx context.Context, input *SetUserStatusHTTPInput) (*UserStatusOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Admin service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		targetUserID, err := parseNonNilUUID(input.UserID)
		if err != nil {
			return nil, platform.BadRequest("Invalid user ID.")
		}
		dto, errResp := svc.SetUserStatus(ctx, principal.UserID, targetUserID, SetUserStatusInput{
			Status:   input.Body.Status,
			Reason:   input.Body.Reason,
			ReportID: input.Body.ReportID,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &UserStatusOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "admin-list-audit-logs",
		Method:      http.MethodGet,
		Path:        "/admin/audit-logs",
		Tags:        []string{"Admin"},
		Summary:     "List immutable admin moderation audit logs",
		Middlewares: adminRead,
	}, func(ctx context.Context, input *ListAuditLogsHTTPInput) (*AuditLogListOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Admin service unavailable.")
		}
		res, errResp := svc.ListAuditLogs(ctx, ListAuditLogsInput{
			Limit:      input.Limit,
			Cursor:     input.Cursor,
			Action:     input.Action,
			TargetType: input.TargetType,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &AuditLogListOutput{}
		out.Body.Data = res.Items
		out.Body.Pagination = res.Pagination
		return out, nil
	})
}

func parseNonNilUUID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, platform.BadRequest("Invalid UUID.")
	}
	return id, nil
}
