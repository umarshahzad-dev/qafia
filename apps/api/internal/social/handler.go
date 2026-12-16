package social

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

// UserIDPathInput binds routes taking {userId}.
type UserIDPathInput struct {
	UserID string `path:"userId" doc:"UUIDv7 user ID"`
}

// PoemIDPathInput binds routes taking {poemId}.
type PoemIDPathInput struct {
	PoemID string `path:"poemId" doc:"UUIDv7 poem ID"`
}

// CommentIDPathInput binds routes taking {commentId}.
type CommentIDPathInput struct {
	CommentID string `path:"commentId" doc:"UUIDv7 comment ID"`
}

// ListFollowGraphHTTPInput binds GET /api/v1/users/{username}/followers and /following.
type ListFollowGraphHTTPInput struct {
	Username string `path:"username" doc:"Target user's handle"`
	Limit    int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor   string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// ListBlockedUsersHTTPInput binds GET /api/v1/users/me/blocks.
type ListBlockedUsersHTTPInput struct {
	Limit  int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// ListPoemCommentsHTTPInput binds GET /api/v1/poems/{poemId}/comments.
type ListPoemCommentsHTTPInput struct {
	PoemID string `path:"poemId" doc:"UUIDv7 poem ID"`
	Limit  int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// ListCommentRepliesHTTPInput binds GET /api/v1/comments/{commentId}/replies.
type ListCommentRepliesHTTPInput struct {
	CommentID string `path:"commentId" doc:"UUIDv7 parent comment ID"`
	Limit     int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor    string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// CreateCommentRequestBody defines the JSON payload for POST /api/v1/poems/{poemId}/comments.
type CreateCommentRequestBody struct {
	Content  string  `json:"content" doc:"Comment text (1-1000 chars)"`
	ParentID *string `json:"parentId,omitempty" doc:"Optional parent comment or reply UUIDv7"`
}

// CreateCommentHTTPInput binds POST /api/v1/poems/{poemId}/comments.
type CreateCommentHTTPInput struct {
	PoemID string `path:"poemId" doc:"UUIDv7 poem ID"`
	Body   CreateCommentRequestBody
}

// UpdateCommentRequestBody defines the JSON payload for PATCH /api/v1/comments/{commentId}.
type UpdateCommentRequestBody struct {
	Content string `json:"content" doc:"Updated comment text (1-1000 chars)"`
}

// UpdateCommentHTTPInput binds PATCH /api/v1/comments/{commentId}.
type UpdateCommentHTTPInput struct {
	CommentID string `path:"commentId" doc:"UUIDv7 comment ID"`
	Body      UpdateCommentRequestBody
}

// CreateReportRequestBody defines the JSON payload for POST /api/v1/reports.
type CreateReportRequestBody struct {
	TargetType string `json:"targetType" enum:"poem,comment,user" doc:"Target entity kind"`
	TargetID   string `json:"targetId" doc:"UUIDv7 target ID"`
	Reason     string `json:"reason" enum:"spam,harassment,hate_speech,copyright,impersonation,other" doc:"Moderation report reason"`
	Details    string `json:"details,omitempty" doc:"Optional extra context (0-500 chars)"`
}

// CreateReportHTTPInput binds POST /api/v1/reports.
type CreateReportHTTPInput struct {
	Body CreateReportRequestBody
}

// FollowStateOutput wraps FollowStateDTO.
type FollowStateOutput struct {
	Body struct {
		Data FollowStateDTO `json:"data"`
	}
}

// LikeStateOutput wraps LikeStateDTO.
type LikeStateOutput struct {
	Body struct {
		Data LikeStateDTO `json:"data"`
	}
}

// RepostStateOutput wraps RepostStateDTO.
type RepostStateOutput struct {
	Body struct {
		Data RepostStateDTO `json:"data"`
	}
}

// BlockStateOutput wraps BlockStateDTO.
type BlockStateOutput struct {
	Body struct {
		Data BlockStateDTO `json:"data"`
	}
}

// UserSummaryListOutput wraps a cursor-paginated list of UserSummaryDTO items.
type UserSummaryListOutput struct {
	Body struct {
		Data       []UserSummaryDTO       `json:"data"`
		Pagination platform.PaginationDTO `json:"pagination"`
	}
}

// BlockedUserListOutput wraps a cursor-paginated list of BlockedUserDTO items.
type BlockedUserListOutput struct {
	Body struct {
		Data       []BlockedUserDTO       `json:"data"`
		Pagination platform.PaginationDTO `json:"pagination"`
	}
}

// CommentOutput wraps a single CommentDTO.
type CommentOutput struct {
	Body struct {
		Data CommentDTO `json:"data"`
	}
}

// CommentListOutput wraps a cursor-paginated list of CommentDTO items.
type CommentListOutput struct {
	Body struct {
		Data       []CommentDTO           `json:"data"`
		Pagination platform.PaginationDTO `json:"pagination"`
	}
}

// ReportOutput wraps a single ReportDTO.
type ReportOutput struct {
	Body struct {
		Data ReportDTO `json:"data"`
	}
}

// RegisterRoutes mounts all 19 social graph, engagement, comment, block, and report routes onto v1.
func RegisterRoutes(v1 *huma.Group, svc *Service, authSvc *auth.Service, limiter *platform.RateLimiter) {
	var readRateLimit func(huma.Context, func(huma.Context))
	var socialWriteLimit func(huma.Context, func(huma.Context))
	if limiter != nil {
		readRateLimit = limiter.HumaMiddleware(platform.RateLimitRead, func(ctx huma.Context) string {
			if p, ok := auth.PrincipalFromContext(ctx.Context()); ok {
				return p.UserID.String()
			}
			return platform.ClientIPFromAddr(ctx.RemoteAddr())
		})
		socialWriteLimit = limiter.HumaMiddleware(platform.RateLimitSocialWrite, func(ctx huma.Context) string {
			if p, ok := auth.PrincipalFromContext(ctx.Context()); ok {
				return p.UserID.String()
			}
			return platform.ClientIPFromAddr(ctx.RemoteAddr())
		})
	}

	authWithReadLimit := huma.Middlewares{auth.RequireAuth(authSvc)}
	optionalWithReadLimit := huma.Middlewares{auth.OptionalAuth(authSvc)}
	authWithWriteLimit := huma.Middlewares{auth.RequireAuth(authSvc)}
	verifiedWithWriteLimit := huma.Middlewares{auth.RequireVerifiedAuth(authSvc)}

	if readRateLimit != nil {
		authWithReadLimit = append(authWithReadLimit, readRateLimit)
		optionalWithReadLimit = append(optionalWithReadLimit, readRateLimit)
	}
	if socialWriteLimit != nil {
		authWithWriteLimit = append(authWithWriteLimit, socialWriteLimit)
		verifiedWithWriteLimit = append(verifiedWithWriteLimit, socialWriteLimit)
	}

	huma.Register(v1, huma.Operation{
		OperationID: "users-follow",
		Method:      http.MethodPost,
		Path:        "/users/{userId}/follow",
		Tags:        []string{"Social"},
		Summary:     "Follow a poet",
		Middlewares: verifiedWithWriteLimit,
	}, func(ctx context.Context, input *UserIDPathInput) (*FollowStateOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		targetID, err := parseNonNilUUID(input.UserID)
		if err != nil {
			return nil, platform.BadRequest("Invalid user ID.")
		}
		dto, errResp := svc.FollowUser(ctx, principal.UserID, targetID)
		if errResp != nil {
			return nil, errResp
		}
		out := &FollowStateOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "users-unfollow",
		Method:      http.MethodDelete,
		Path:        "/users/{userId}/follow",
		Tags:        []string{"Social"},
		Summary:     "Unfollow a poet",
		Middlewares: authWithWriteLimit,
	}, func(ctx context.Context, input *UserIDPathInput) (*FollowStateOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		targetID, err := parseNonNilUUID(input.UserID)
		if err != nil {
			return nil, platform.BadRequest("Invalid user ID.")
		}
		dto, errResp := svc.UnfollowUser(ctx, principal.UserID, targetID)
		if errResp != nil {
			return nil, errResp
		}
		out := &FollowStateOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "users-list-followers",
		Method:      http.MethodGet,
		Path:        "/users/{username}/followers",
		Tags:        []string{"Users", "Social"},
		Summary:     "List a poet's followers",
		Middlewares: optionalWithReadLimit,
	}, func(ctx context.Context, input *ListFollowGraphHTTPInput) (*UserSummaryListOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		res, errResp := svc.ListFollowers(ctx, input.Username, optionalViewerID(ctx), ListInput{
			Limit:  input.Limit,
			Cursor: input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &UserSummaryListOutput{}
		out.Body.Data = res.Items
		out.Body.Pagination = res.Pagination
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "users-list-following",
		Method:      http.MethodGet,
		Path:        "/users/{username}/following",
		Tags:        []string{"Users", "Social"},
		Summary:     "List poets followed by a user",
		Middlewares: optionalWithReadLimit,
	}, func(ctx context.Context, input *ListFollowGraphHTTPInput) (*UserSummaryListOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		res, errResp := svc.ListFollowing(ctx, input.Username, optionalViewerID(ctx), ListInput{
			Limit:  input.Limit,
			Cursor: input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &UserSummaryListOutput{}
		out.Body.Data = res.Items
		out.Body.Pagination = res.Pagination
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "poems-like",
		Method:      http.MethodPost,
		Path:        "/poems/{poemId}/like",
		Tags:        []string{"Poems", "Social"},
		Summary:     "Like a published poem",
		Middlewares: verifiedWithWriteLimit,
	}, func(ctx context.Context, input *PoemIDPathInput) (*LikeStateOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		poemID, err := parseNonNilUUID(input.PoemID)
		if err != nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		dto, errResp := svc.LikePoem(ctx, principal.UserID, poemID)
		if errResp != nil {
			return nil, errResp
		}
		out := &LikeStateOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "poems-unlike",
		Method:      http.MethodDelete,
		Path:        "/poems/{poemId}/like",
		Tags:        []string{"Poems", "Social"},
		Summary:     "Remove a poem like",
		Middlewares: authWithWriteLimit,
	}, func(ctx context.Context, input *PoemIDPathInput) (*LikeStateOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		poemID, err := parseNonNilUUID(input.PoemID)
		if err != nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		dto, errResp := svc.UnlikePoem(ctx, principal.UserID, poemID)
		if errResp != nil {
			return nil, errResp
		}
		out := &LikeStateOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "poems-repost",
		Method:      http.MethodPost,
		Path:        "/poems/{poemId}/repost",
		Tags:        []string{"Poems", "Social"},
		Summary:     "Repost a published poem",
		Middlewares: verifiedWithWriteLimit,
	}, func(ctx context.Context, input *PoemIDPathInput) (*RepostStateOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		poemID, err := parseNonNilUUID(input.PoemID)
		if err != nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		dto, errResp := svc.RepostPoem(ctx, principal.UserID, poemID)
		if errResp != nil {
			return nil, errResp
		}
		out := &RepostStateOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "poems-unrepost",
		Method:      http.MethodDelete,
		Path:        "/poems/{poemId}/repost",
		Tags:        []string{"Poems", "Social"},
		Summary:     "Remove a poem repost",
		Middlewares: authWithWriteLimit,
	}, func(ctx context.Context, input *PoemIDPathInput) (*RepostStateOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		poemID, err := parseNonNilUUID(input.PoemID)
		if err != nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		dto, errResp := svc.UnrepostPoem(ctx, principal.UserID, poemID)
		if errResp != nil {
			return nil, errResp
		}
		out := &RepostStateOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "poems-list-comments",
		Method:      http.MethodGet,
		Path:        "/poems/{poemId}/comments",
		Tags:        []string{"Comments"},
		Summary:     "List top-level comments on a poem",
		Middlewares: optionalWithReadLimit,
	}, func(ctx context.Context, input *ListPoemCommentsHTTPInput) (*CommentListOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		poemID, err := parseNonNilUUID(input.PoemID)
		if err != nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		res, errResp := svc.ListPoemComments(ctx, poemID, optionalViewerID(ctx), ListInput{
			Limit:  input.Limit,
			Cursor: input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &CommentListOutput{}
		out.Body.Data = res.Items
		out.Body.Pagination = res.Pagination
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID:   "poems-create-comment",
		Method:        http.MethodPost,
		Path:          "/poems/{poemId}/comments",
		Tags:          []string{"Comments"},
		Summary:       "Create a comment or depth-2 reply on a poem",
		DefaultStatus: http.StatusCreated,
		Middlewares:   verifiedWithWriteLimit,
	}, func(ctx context.Context, input *CreateCommentHTTPInput) (*CommentOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		poemID, err := parseNonNilUUID(input.PoemID)
		if err != nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		dto, errResp := svc.CreateComment(ctx, principal.UserID, poemID, CreateCommentInput{
			Content:  input.Body.Content,
			ParentID: input.Body.ParentID,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &CommentOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "comments-list-replies",
		Method:      http.MethodGet,
		Path:        "/comments/{commentId}/replies",
		Tags:        []string{"Comments"},
		Summary:     "List depth-2 replies for a top-level comment",
		Middlewares: optionalWithReadLimit,
	}, func(ctx context.Context, input *ListCommentRepliesHTTPInput) (*CommentListOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		commentID, err := parseNonNilUUID(input.CommentID)
		if err != nil {
			return nil, platform.BadRequest("Invalid comment ID.")
		}
		res, errResp := svc.ListCommentReplies(ctx, commentID, optionalViewerID(ctx), ListInput{
			Limit:  input.Limit,
			Cursor: input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &CommentListOutput{}
		out.Body.Data = res.Items
		out.Body.Pagination = res.Pagination
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "comments-update",
		Method:      http.MethodPatch,
		Path:        "/comments/{commentId}",
		Tags:        []string{"Comments"},
		Summary:     "Edit an owned comment",
		Middlewares: authWithWriteLimit,
	}, func(ctx context.Context, input *UpdateCommentHTTPInput) (*CommentOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		commentID, err := parseNonNilUUID(input.CommentID)
		if err != nil {
			return nil, platform.BadRequest("Invalid comment ID.")
		}
		dto, errResp := svc.EditComment(ctx, principal.UserID, commentID, input.Body.Content)
		if errResp != nil {
			return nil, errResp
		}
		out := &CommentOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID:   "comments-delete",
		Method:        http.MethodDelete,
		Path:          "/comments/{commentId}",
		Tags:          []string{"Comments"},
		Summary:       "Delete or anonymize a comment",
		DefaultStatus: http.StatusNoContent,
		Middlewares:   authWithWriteLimit,
	}, func(ctx context.Context, input *CommentIDPathInput) (*struct{}, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		commentID, err := parseNonNilUUID(input.CommentID)
		if err != nil {
			return nil, platform.BadRequest("Invalid comment ID.")
		}
		if errResp := svc.DeleteComment(ctx, principal.UserID, commentID); errResp != nil {
			return nil, errResp
		}
		return nil, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "comments-like",
		Method:      http.MethodPost,
		Path:        "/comments/{commentId}/like",
		Tags:        []string{"Comments"},
		Summary:     "Like a comment",
		Middlewares: verifiedWithWriteLimit,
	}, func(ctx context.Context, input *CommentIDPathInput) (*LikeStateOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		commentID, err := parseNonNilUUID(input.CommentID)
		if err != nil {
			return nil, platform.BadRequest("Invalid comment ID.")
		}
		dto, errResp := svc.LikeComment(ctx, principal.UserID, commentID)
		if errResp != nil {
			return nil, errResp
		}
		out := &LikeStateOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "comments-unlike",
		Method:      http.MethodDelete,
		Path:        "/comments/{commentId}/like",
		Tags:        []string{"Comments"},
		Summary:     "Remove a comment like",
		Middlewares: authWithWriteLimit,
	}, func(ctx context.Context, input *CommentIDPathInput) (*LikeStateOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		commentID, err := parseNonNilUUID(input.CommentID)
		if err != nil {
			return nil, platform.BadRequest("Invalid comment ID.")
		}
		dto, errResp := svc.UnlikeComment(ctx, principal.UserID, commentID)
		if errResp != nil {
			return nil, errResp
		}
		out := &LikeStateOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "users-block",
		Method:      http.MethodPost,
		Path:        "/users/{userId}/block",
		Tags:        []string{"Safety"},
		Summary:     "Block a user and sever mutual follows",
		Middlewares: authWithWriteLimit,
	}, func(ctx context.Context, input *UserIDPathInput) (*BlockStateOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		targetID, err := parseNonNilUUID(input.UserID)
		if err != nil {
			return nil, platform.BadRequest("Invalid user ID.")
		}
		dto, errResp := svc.BlockUser(ctx, principal.UserID, targetID)
		if errResp != nil {
			return nil, errResp
		}
		out := &BlockStateOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "users-unblock",
		Method:      http.MethodDelete,
		Path:        "/users/{userId}/block",
		Tags:        []string{"Safety"},
		Summary:     "Unblock a user",
		Middlewares: authWithWriteLimit,
	}, func(ctx context.Context, input *UserIDPathInput) (*BlockStateOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		targetID, err := parseNonNilUUID(input.UserID)
		if err != nil {
			return nil, platform.BadRequest("Invalid user ID.")
		}
		dto, errResp := svc.UnblockUser(ctx, principal.UserID, targetID)
		if errResp != nil {
			return nil, errResp
		}
		out := &BlockStateOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "users-list-blocks",
		Method:      http.MethodGet,
		Path:        "/users/me/blocks",
		Tags:        []string{"Safety"},
		Summary:     "List blocked users",
		Middlewares: authWithReadLimit,
	}, func(ctx context.Context, input *ListBlockedUsersHTTPInput) (*BlockedUserListOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		res, errResp := svc.ListBlockedUsers(ctx, principal.UserID, ListInput{
			Limit:  input.Limit,
			Cursor: input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &BlockedUserListOutput{}
		out.Body.Data = res.Items
		out.Body.Pagination = res.Pagination
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID:   "reports-create",
		Method:        http.MethodPost,
		Path:          "/reports",
		Tags:          []string{"Safety"},
		Summary:       "Submit a safety report for a user, poem, or comment",
		DefaultStatus: http.StatusCreated,
		Middlewares:   verifiedWithWriteLimit,
	}, func(ctx context.Context, input *CreateReportHTTPInput) (*ReportOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Social service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		dto, errResp := svc.CreateReport(ctx, principal.UserID, CreateReportInput{
			TargetType: input.Body.TargetType,
			TargetID:   input.Body.TargetID,
			Reason:     input.Body.Reason,
			Details:    input.Body.Details,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &ReportOutput{}
		out.Body.Data = dto
		return out, nil
	})
}

func optionalViewerID(ctx context.Context) uuid.NullUUID {
	if p, ok := auth.PrincipalFromContext(ctx); ok {
		return uuid.NullUUID{UUID: p.UserID, Valid: true}
	}
	return uuid.NullUUID{}
}

func parseNonNilUUID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, platform.BadRequest("Invalid UUID.")
	}
	return id, nil
}
