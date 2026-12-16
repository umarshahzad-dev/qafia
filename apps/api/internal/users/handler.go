package users

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

// GetPublicProfileHTTPInput binds GET /api/v1/users/{username}.
type GetPublicProfileHTTPInput struct {
	Username string `path:"username" doc:"Target user's handle"`
}

// PublicProfileOutput wraps PublicProfileDTO.
type PublicProfileOutput struct {
	Body struct {
		Data PublicProfileDTO `json:"data"`
	}
}

// UpdateProfileRequestBody defines the partial JSON payload for PATCH /api/v1/users/me.
type UpdateProfileRequestBody struct {
	DisplayName *string   `json:"displayName,omitempty" doc:"Public display name (1-60 chars)"`
	Bio         *string   `json:"bio,omitempty" doc:"Short poet bio (0-300 chars)"`
	Location    *string   `json:"location,omitempty" doc:"City or region (0-100 chars)"`
	Influences  *[]string `json:"influences,omitempty" doc:"Up to 10 literary influences (1-50 chars each)"`
	Theme       *string   `json:"theme,omitempty" doc:"UI theme preference (light, dark, system)"`
}

// UpdateProfileHTTPInput binds PATCH /api/v1/users/me.
type UpdateProfileHTTPInput struct {
	Body UpdateProfileRequestBody
}

// PrivateUserOutput wraps auth.PrivateUserDTO.
type PrivateUserOutput struct {
	Body struct {
		Data auth.PrivateUserDTO `json:"data"`
	}
}

// UpdateUsernameRequestBody defines the JSON payload for PATCH /api/v1/users/me/username.
type UpdateUsernameRequestBody struct {
	Username string `json:"username" doc:"Unique lowercase handle (3-30 chars)"`
}

// UpdateUsernameHTTPInput binds PATCH /api/v1/users/me/username.
type UpdateUsernameHTTPInput struct {
	Body UpdateUsernameRequestBody
}

// UpdateLanguagesRequestBody defines the JSON payload for PUT /api/v1/users/me/languages.
type UpdateLanguagesRequestBody struct {
	InterfaceLanguage *string  `json:"interfaceLanguage,omitempty" doc:"Optional UI language code"`
	PrimaryLanguage   string   `json:"primaryLanguage" doc:"Primary writing/reading language code"`
	SelectedLanguages []string `json:"selectedLanguages" doc:"1-5 active language codes"`
}

// UpdateLanguagesHTTPInput binds PUT /api/v1/users/me/languages.
type UpdateLanguagesHTTPInput struct {
	Body UpdateLanguagesRequestBody
}

// PresignMediaRequestBody defines the JSON payload for POST /api/v1/media/presign.
type PresignMediaRequestBody struct {
	Purpose     string `json:"purpose" doc:"Upload purpose (avatar or cover)"`
	ContentType string `json:"contentType" doc:"Declared MIME type (image/jpeg, image/png, image/webp)"`
	SizeBytes   int64  `json:"sizeBytes" doc:"File size in bytes"`
}

// PresignMediaHTTPInput binds POST /api/v1/media/presign.
type PresignMediaHTTPInput struct {
	Body PresignMediaRequestBody
}

// PresignMediaOutput wraps PresignMediaDTO.
type PresignMediaOutput struct {
	Body struct {
		Data PresignMediaDTO `json:"data"`
	}
}

// ConfirmMediaHTTPInput binds POST /api/v1/media/{mediaId}/confirm.
type ConfirmMediaHTTPInput struct {
	MediaID string `path:"mediaId" doc:"UUIDv7 media asset ID"`
}

// ConfirmedMediaOutput wraps ConfirmedMediaDTO.
type ConfirmedMediaOutput struct {
	Body struct {
		Data ConfirmedMediaDTO `json:"data"`
	}
}

// RegisterRoutes mounts /api/v1/users and /api/v1/media endpoints onto v1.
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

	publicProfileMiddlewares := huma.Middlewares{auth.OptionalAuth(authSvc)}
	if readRateLimit != nil {
		publicProfileMiddlewares = append(publicProfileMiddlewares, readRateLimit)
	}
	authOnlyMiddlewares := huma.Middlewares{auth.RequireAuth(authSvc)}
	presignMiddlewares := huma.Middlewares{auth.RequireAuth(authSvc)}
	if readRateLimit != nil {
		presignMiddlewares = append(presignMiddlewares, readRateLimit)
	}

	huma.Register(v1, huma.Operation{
		OperationID: "users-get-profile",
		Method:      http.MethodGet,
		Path:        "/users/{username}",
		Tags:        []string{"Users"},
		Summary:     "Get public poet profile by username",
		Middlewares: publicProfileMiddlewares,
	}, func(ctx context.Context, input *GetPublicProfileHTTPInput) (*PublicProfileOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("User service unavailable.")
		}
		var viewerID uuid.NullUUID
		if p, ok := auth.PrincipalFromContext(ctx); ok {
			viewerID = uuid.NullUUID{UUID: p.UserID, Valid: true}
		}
		dto, errResp := svc.GetPublicProfile(ctx, input.Username, viewerID)
		if errResp != nil {
			return nil, errResp
		}
		out := &PublicProfileOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "users-update-profile",
		Method:      http.MethodPatch,
		Path:        "/users/me",
		Tags:        []string{"Users"},
		Summary:     "Partially update authenticated user profile",
		Middlewares: authOnlyMiddlewares,
	}, func(ctx context.Context, input *UpdateProfileHTTPInput) (*PrivateUserOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("User service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		dto, errResp := svc.UpdateProfile(ctx, principal.UserID, UpdateProfileInput{
			DisplayName: input.Body.DisplayName,
			Bio:         input.Body.Bio,
			Location:    input.Body.Location,
			Influences:  input.Body.Influences,
			Theme:       input.Body.Theme,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &PrivateUserOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "users-update-username",
		Method:      http.MethodPatch,
		Path:        "/users/me/username",
		Tags:        []string{"Users"},
		Summary:     "Update authenticated user's unique handle",
		Middlewares: authOnlyMiddlewares,
	}, func(ctx context.Context, input *UpdateUsernameHTTPInput) (*PrivateUserOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("User service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		dto, errResp := svc.UpdateUsername(ctx, principal.UserID, input.Body.Username)
		if errResp != nil {
			return nil, errResp
		}
		out := &PrivateUserOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "users-update-languages",
		Method:      http.MethodPut,
		Path:        "/users/me/languages",
		Tags:        []string{"Users"},
		Summary:     "Update authenticated user's language preferences",
		Middlewares: authOnlyMiddlewares,
	}, func(ctx context.Context, input *UpdateLanguagesHTTPInput) (*PrivateUserOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("User service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		var ifaceLang string
		if input.Body.InterfaceLanguage != nil {
			ifaceLang = *input.Body.InterfaceLanguage
		}
		dto, errResp := svc.UpdateLanguages(ctx, principal.UserID, UpdateLanguagesInput{
			InterfaceLanguage: ifaceLang,
			PrimaryLanguage:   input.Body.PrimaryLanguage,
			SelectedLanguages: input.Body.SelectedLanguages,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &PrivateUserOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID:   "media-presign",
		Method:        http.MethodPost,
		Path:          "/media/presign",
		Tags:          []string{"Media"},
		Summary:       "Create a presigned S3 upload URL for avatar or cover media",
		DefaultStatus: http.StatusCreated,
		Middlewares:   presignMiddlewares,
	}, func(ctx context.Context, input *PresignMediaHTTPInput) (*PresignMediaOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Media service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		dto, errResp := svc.PresignMedia(ctx, principal.UserID, PresignMediaInput{
			Purpose:     input.Body.Purpose,
			ContentType: input.Body.ContentType,
			SizeBytes:   input.Body.SizeBytes,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &PresignMediaOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "media-confirm",
		Method:      http.MethodPost,
		Path:        "/media/{mediaId}/confirm",
		Tags:        []string{"Media"},
		Summary:     "Verify uploaded media magic bytes and activate profile media",
		Middlewares: authOnlyMiddlewares,
	}, func(ctx context.Context, input *ConfirmMediaHTTPInput) (*ConfirmedMediaOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Media service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		mediaID, err := uuid.Parse(input.MediaID)
		if err != nil {
			return nil, platform.BadRequest("Invalid media ID.")
		}
		dto, errResp := svc.ConfirmMedia(ctx, principal.UserID, mediaID)
		if errResp != nil {
			return nil, errResp
		}
		out := &ConfirmedMediaOutput{}
		out.Body.Data = dto
		return out, nil
	})
}
