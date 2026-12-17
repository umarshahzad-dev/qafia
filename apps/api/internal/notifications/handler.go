package notifications

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

// ListNotificationsHTTPInput binds GET /api/v1/notifications.
type ListNotificationsHTTPInput struct {
	Limit  int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// NotificationIDPathInput binds routes taking {notificationId}.
type NotificationIDPathInput struct {
	NotificationID string `path:"notificationId" doc:"UUIDv7 notification ID"`
}

// UpdateNotificationPreferencesHTTPInput binds PATCH /api/v1/notifications/preferences.
type UpdateNotificationPreferencesHTTPInput struct {
	Body UpdatePreferencesInput
}

// ListNotificationsOutput wraps a paginated notifications list and unread count.
type ListNotificationsOutput struct {
	Body struct {
		Data        []NotificationDTO      `json:"data"`
		UnreadCount int32                  `json:"unreadCount"`
		Pagination  platform.PaginationDTO `json:"pagination"`
	}
}

// MarkNotificationReadOutput wraps MarkNotificationReadDTO.
type MarkNotificationReadOutput struct {
	Body struct {
		Data MarkNotificationReadDTO `json:"data"`
	}
}

// MarkAllNotificationsReadOutput wraps MarkAllNotificationsReadDTO.
type MarkAllNotificationsReadOutput struct {
	Body struct {
		Data MarkAllNotificationsReadDTO `json:"data"`
	}
}

// NotificationPreferencesOutput wraps NotificationPreferencesDTO.
type NotificationPreferencesOutput struct {
	Body struct {
		Data NotificationPreferencesDTO `json:"data"`
	}
}

// SSETicketOutput wraps SSETicketDTO.
type SSETicketOutput struct {
	Body struct {
		Data SSETicketDTO `json:"data"`
	}
}

// RegisterRoutes mounts notification and SSE ticket routes on the Huma v1 API group.
func RegisterRoutes(v1 *huma.Group, svc *Service, authSvc *auth.Service, limiter *platform.RateLimiter) {
	var readRateLimit func(huma.Context, func(huma.Context))
	if limiter != nil {
		readRateLimit = limiter.HumaMiddleware(platform.RateLimitRead, func(ctx huma.Context) string {
			if p, ok := auth.PrincipalFromContext(ctx.Context()); ok {
				return p.UserID.String()
			}
			return platform.ClientIPFromAddr(ctx.RemoteAddr())
		})
	}

	authOnly := huma.Middlewares{auth.RequireAuth(authSvc)}
	authWithReadLimit := huma.Middlewares{auth.RequireAuth(authSvc)}
	if readRateLimit != nil {
		authWithReadLimit = append(authWithReadLimit, readRateLimit)
	}

	huma.Register(v1, huma.Operation{
		OperationID: "notifications-list",
		Method:      http.MethodGet,
		Path:        "/notifications",
		Tags:        []string{"Notifications"},
		Summary:     "List notifications for the authenticated user",
		Middlewares: authWithReadLimit,
	}, func(ctx context.Context, input *ListNotificationsHTTPInput) (*ListNotificationsOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Notifications service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		res, errResp := svc.List(ctx, principal.UserID, ListInput{
			Limit:  input.Limit,
			Cursor: input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &ListNotificationsOutput{}
		out.Body.Data = res.Items
		out.Body.UnreadCount = res.UnreadCount
		out.Body.Pagination = res.Pagination
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "notifications-mark-read",
		Method:      http.MethodPost,
		Path:        "/notifications/{notificationId}/read",
		Tags:        []string{"Notifications"},
		Summary:     "Mark a notification as read",
		Middlewares: authOnly,
	}, func(ctx context.Context, input *NotificationIDPathInput) (*MarkNotificationReadOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Notifications service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		notificationID, err := parseNonNilUUID(input.NotificationID)
		if err != nil {
			return nil, platform.BadRequest("Invalid notification ID.")
		}
		dto, errResp := svc.MarkRead(ctx, principal.UserID, notificationID)
		if errResp != nil {
			return nil, errResp
		}
		out := &MarkNotificationReadOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "notifications-mark-all-read",
		Method:      http.MethodPost,
		Path:        "/notifications/read-all",
		Tags:        []string{"Notifications"},
		Summary:     "Mark all unread notifications as read",
		Middlewares: authOnly,
	}, func(ctx context.Context, _ *struct{}) (*MarkAllNotificationsReadOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Notifications service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		dto, errResp := svc.MarkAllRead(ctx, principal.UserID)
		if errResp != nil {
			return nil, errResp
		}
		out := &MarkAllNotificationsReadOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "notifications-get-preferences",
		Method:      http.MethodGet,
		Path:        "/notifications/preferences",
		Tags:        []string{"Notifications"},
		Summary:     "Get notification preferences",
		Middlewares: authOnly,
	}, func(ctx context.Context, _ *struct{}) (*NotificationPreferencesOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Notifications service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		dto, errResp := svc.GetPreferences(ctx, principal.UserID)
		if errResp != nil {
			return nil, errResp
		}
		out := &NotificationPreferencesOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "notifications-update-preferences",
		Method:      http.MethodPatch,
		Path:        "/notifications/preferences",
		Tags:        []string{"Notifications"},
		Summary:     "Update notification preferences",
		Middlewares: authOnly,
	}, func(ctx context.Context, input *UpdateNotificationPreferencesHTTPInput) (*NotificationPreferencesOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Notifications service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		dto, errResp := svc.UpdatePreferences(ctx, principal.UserID, input.Body)
		if errResp != nil {
			return nil, errResp
		}
		out := &NotificationPreferencesOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID:   "events-create-ticket",
		Method:        http.MethodPost,
		Path:          "/events/ticket",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Events"},
		Summary:       "Issue a single-use SSE connection ticket",
		Middlewares:   authWithReadLimit,
	}, func(ctx context.Context, _ *struct{}) (*SSETicketOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Realtime service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		dto, errResp := svc.IssueSSETicket(ctx, principal.UserID)
		if errResp != nil {
			return nil, errResp
		}
		out := &SSETicketOutput{}
		out.Body.Data = dto
		return out, nil
	})
}

// RegisterRawRoutes mounts the raw chi SSE stream endpoint under /api/v1.
func RegisterRawRoutes(r chi.Router, broker *platform.SSEBroker) {
	if r == nil {
		return
	}
	if broker == nil {
		r.Get("/events/stream", func(w http.ResponseWriter, req *http.Request) {
			platform.WriteJSONError(w, req, http.StatusServiceUnavailable, platform.CodeServiceUnavailable, "Realtime service unavailable.")
		})
		return
	}
	r.Get("/events/stream", broker.StreamHandler())
}

func parseNonNilUUID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil || id == uuid.Nil {
		return uuid.Nil, errors.New("invalid uuid")
	}
	return id, nil
}
