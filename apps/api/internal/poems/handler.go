package poems

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/prosody"
)

// DetectLanguageRequestBody defines the JSON payload for POST /api/v1/poems/detect-language.
type DetectLanguageRequestBody struct {
	Text string `json:"text" doc:"Poem or draft text to classify"`
}

// DetectLanguageHTTPInput binds POST /api/v1/poems/detect-language.
type DetectLanguageHTTPInput struct {
	Body DetectLanguageRequestBody
}

// DetectLanguageOutput wraps DetectLanguageDTO.
type DetectLanguageOutput struct {
	Body struct {
		Data DetectLanguageDTO `json:"data"`
	}
}

// PreviewProsodyRequestBody defines the JSON payload for POST /api/v1/poems/preview-prosody.
type PreviewProsodyRequestBody struct {
	Language string `json:"language,omitempty" doc:"Optional primary ISO 639-1 language code (en, ur, tr, bn, ar); auto-detected when omitted"`
	Content  string `json:"content" doc:"Draft poem content (up to 15000 chars)"`
}

// PreviewProsodyHTTPInput binds POST /api/v1/poems/preview-prosody.
type PreviewProsodyHTTPInput struct {
	Body PreviewProsodyRequestBody
}

// PreviewProsodyOutput wraps prosody.Result.
type PreviewProsodyOutput struct {
	Body struct {
		Data prosody.Result `json:"data"`
	}
}

// CreatePoemRequestBody defines the JSON payload for POST /api/v1/poems.
type CreatePoemRequestBody struct {
	Title              string   `json:"title" doc:"Poem title (1-120 chars)"`
	Content            string   `json:"content" doc:"Poem body preserving line breaks and stanzas (10-15000 chars)"`
	Language           string   `json:"language" doc:"Primary ISO 639-1 language code (en, ur, tr, bn, ar)"`
	SecondaryLanguages []string `json:"secondaryLanguages,omitempty" doc:"Up to 2 optional secondary language codes"`
	Hashtags           []string `json:"hashtags,omitempty" doc:"Up to 5 topic hashtags (1-30 chars each)"`
	Publish            bool     `json:"publish,omitempty" doc:"When true, publishes immediately (requires verified email)"`
}

// CreatePoemHTTPInput binds POST /api/v1/poems.
type CreatePoemHTTPInput struct {
	Body CreatePoemRequestBody
}

// PoemWithMetaOutput wraps PoemDTO and optional publish metadata.
type PoemWithMetaOutput struct {
	Body struct {
		Data PoemDTO         `json:"data"`
		Meta *PublishMetaDTO `json:"meta,omitempty"`
	}
}

// PoemOutput wraps PoemDTO.
type PoemOutput struct {
	Body struct {
		Data PoemDTO `json:"data"`
	}
}

// PoemIDPathInput binds routes taking {poemId}.
type PoemIDPathInput struct {
	PoemID string `path:"poemId" doc:"UUIDv7 poem ID"`
}

// UpdatePoemRequestBody defines the partial JSON payload for PATCH /api/v1/poems/{poemId}.
type UpdatePoemRequestBody struct {
	Title              *string   `json:"title,omitempty" doc:"Updated poem title (1-120 chars)"`
	Content            *string   `json:"content,omitempty" doc:"Updated poem content (10-15000 chars)"`
	Language           *string   `json:"language,omitempty" doc:"Updated primary language code"`
	SecondaryLanguages *[]string `json:"secondaryLanguages,omitempty" doc:"Updated secondary language codes (max 2)"`
	Hashtags           *[]string `json:"hashtags,omitempty" doc:"Replacement hashtags list (max 5)"`
}

// UpdatePoemHTTPInput binds PATCH /api/v1/poems/{poemId}.
type UpdatePoemHTTPInput struct {
	PoemID string `path:"poemId" doc:"UUIDv7 poem ID"`
	Body   UpdatePoemRequestBody
}

// ListMyPoemsHTTPInput binds GET /api/v1/poems/mine.
type ListMyPoemsHTTPInput struct {
	Status string `query:"status" doc:"Optional filter: draft, published, or archived"`
	Limit  int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// ListUserPoemsHTTPInput binds GET /api/v1/users/{username}/poems.
type ListUserPoemsHTTPInput struct {
	Username string `path:"username" doc:"Target user's handle"`
	Language string `query:"language" doc:"Optional ISO 639-1 language filter"`
	Limit    int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor   string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// PoemListOutput wraps a cursor-paginated list of PoemDTO items.
type PoemListOutput struct {
	Body struct {
		Data       []PoemDTO     `json:"data"`
		Pagination PaginationDTO `json:"pagination"`
	}
}

// RegisterRoutes mounts all poem lifecycle and user-poem listing routes onto v1.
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
	verifiedOnly := huma.Middlewares{auth.RequireVerifiedAuth(authSvc)}

	authWithReadLimit := huma.Middlewares{auth.RequireAuth(authSvc)}
	optionalWithReadLimit := huma.Middlewares{auth.OptionalAuth(authSvc)}
	if readRateLimit != nil {
		authWithReadLimit = append(authWithReadLimit, readRateLimit)
		optionalWithReadLimit = append(optionalWithReadLimit, readRateLimit)
	}

	huma.Register(v1, huma.Operation{
		OperationID: "poems-detect-language",
		Method:      http.MethodPost,
		Path:        "/poems/detect-language",
		Tags:        []string{"Poems"},
		Summary:     "Detect poem script and language deterministically",
		Middlewares: authWithReadLimit,
	}, func(_ context.Context, input *DetectLanguageHTTPInput) (*DetectLanguageOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Poem service unavailable.")
		}
		dto, errResp := svc.DetectLanguage(input.Body.Text)
		if errResp != nil {
			return nil, errResp
		}
		out := &DetectLanguageOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "poems-preview-prosody",
		Method:      http.MethodPost,
		Path:        "/poems/preview-prosody",
		Tags:        []string{"Poems"},
		Summary:     "Preview deterministic prosody analysis on draft text",
		Middlewares: authWithReadLimit,
	}, func(_ context.Context, input *PreviewProsodyHTTPInput) (*PreviewProsodyOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Poem service unavailable.")
		}
		res, errResp := svc.PreviewProsody(PreviewProsodyInput{
			Language: input.Body.Language,
			Content:  input.Body.Content,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &PreviewProsodyOutput{}
		out.Body.Data = res
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID:   "poems-create",
		Method:        http.MethodPost,
		Path:          "/poems",
		Tags:          []string{"Poems"},
		Summary:       "Create a draft poem or publish immediately",
		DefaultStatus: http.StatusCreated,
		Middlewares:   authOnly,
	}, func(ctx context.Context, input *CreatePoemHTTPInput) (*PoemWithMetaOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Poem service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		res, errResp := svc.CreatePoem(ctx, principal, CreatePoemInput{
			Title:              input.Body.Title,
			Content:            input.Body.Content,
			Language:           input.Body.Language,
			SecondaryLanguages: input.Body.SecondaryLanguages,
			Hashtags:           input.Body.Hashtags,
			Publish:            input.Body.Publish,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &PoemWithMetaOutput{}
		out.Body.Data = res.Poem
		out.Body.Meta = res.Meta
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "poems-list-mine",
		Method:      http.MethodGet,
		Path:        "/poems/mine",
		Tags:        []string{"Poems"},
		Summary:     "List authenticated author's own poems",
		Middlewares: authWithReadLimit,
	}, func(ctx context.Context, input *ListMyPoemsHTTPInput) (*PoemListOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Poem service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		res, errResp := svc.ListMyPoems(ctx, principal.UserID, ListMyPoemsInput{
			Status: input.Status,
			Limit:  input.Limit,
			Cursor: input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &PoemListOutput{}
		out.Body.Data = res.Items
		out.Body.Pagination = res.Pagination
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "poems-get",
		Method:      http.MethodGet,
		Path:        "/poems/{poemId}",
		Tags:        []string{"Poems"},
		Summary:     "Get poem details, prosody result, and cached AI analysis",
		Middlewares: optionalWithReadLimit,
	}, func(ctx context.Context, input *PoemIDPathInput) (*PoemOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Poem service unavailable.")
		}
		poemID, err := uuid.Parse(input.PoemID)
		if err != nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		var viewerID uuid.NullUUID
		if p, ok := auth.PrincipalFromContext(ctx); ok {
			viewerID = uuid.NullUUID{UUID: p.UserID, Valid: true}
		}
		dto, errResp := svc.GetPoem(ctx, poemID, viewerID)
		if errResp != nil {
			return nil, errResp
		}
		out := &PoemOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "poems-update",
		Method:      http.MethodPatch,
		Path:        "/poems/{poemId}",
		Tags:        []string{"Poems"},
		Summary:     "Update an owned poem, recompute prosody, and mark AI analysis stale",
		Middlewares: authOnly,
	}, func(ctx context.Context, input *UpdatePoemHTTPInput) (*PoemOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Poem service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		poemID, err := uuid.Parse(input.PoemID)
		if err != nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		dto, errResp := svc.UpdatePoem(ctx, principal.UserID, poemID, UpdatePoemInput{
			Title:              input.Body.Title,
			Content:            input.Body.Content,
			Language:           input.Body.Language,
			SecondaryLanguages: input.Body.SecondaryLanguages,
			Hashtags:           input.Body.Hashtags,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &PoemOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "poems-publish",
		Method:      http.MethodPost,
		Path:        "/poems/{poemId}/publish",
		Tags:        []string{"Poems"},
		Summary:     "Publish a draft or archived poem",
		Middlewares: verifiedOnly,
	}, func(ctx context.Context, input *PoemIDPathInput) (*PoemWithMetaOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Poem service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		poemID, err := uuid.Parse(input.PoemID)
		if err != nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		res, errResp := svc.PublishPoem(ctx, principal, poemID)
		if errResp != nil {
			return nil, errResp
		}
		out := &PoemWithMetaOutput{}
		out.Body.Data = res.Poem
		out.Body.Meta = res.Meta
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "poems-unpublish",
		Method:      http.MethodPost,
		Path:        "/poems/{poemId}/unpublish",
		Tags:        []string{"Poems"},
		Summary:     "Move a published poem back to draft",
		Middlewares: authOnly,
	}, func(ctx context.Context, input *PoemIDPathInput) (*PoemOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Poem service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		poemID, err := uuid.Parse(input.PoemID)
		if err != nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		dto, errResp := svc.UnpublishPoem(ctx, principal.UserID, poemID)
		if errResp != nil {
			return nil, errResp
		}
		out := &PoemOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "poems-archive",
		Method:      http.MethodPost,
		Path:        "/poems/{poemId}/archive",
		Tags:        []string{"Poems"},
		Summary:     "Archive a published poem",
		Middlewares: authOnly,
	}, func(ctx context.Context, input *PoemIDPathInput) (*PoemOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Poem service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		poemID, err := uuid.Parse(input.PoemID)
		if err != nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		dto, errResp := svc.ArchivePoem(ctx, principal.UserID, poemID)
		if errResp != nil {
			return nil, errResp
		}
		out := &PoemOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID:   "poems-delete",
		Method:        http.MethodDelete,
		Path:          "/poems/{poemId}",
		Tags:          []string{"Poems"},
		Summary:       "Permanently delete an owned poem",
		DefaultStatus: http.StatusNoContent,
		Middlewares:   authOnly,
	}, func(ctx context.Context, input *PoemIDPathInput) (*struct{}, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Poem service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		poemID, err := uuid.Parse(input.PoemID)
		if err != nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		if errResp := svc.DeletePoem(ctx, principal.UserID, poemID); errResp != nil {
			return nil, errResp
		}
		return nil, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "users-list-poems",
		Method:      http.MethodGet,
		Path:        "/users/{username}/poems",
		Tags:        []string{"Users", "Poems"},
		Summary:     "List a poet's published poems",
		Middlewares: optionalWithReadLimit,
	}, func(ctx context.Context, input *ListUserPoemsHTTPInput) (*PoemListOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Poem service unavailable.")
		}
		var viewerID uuid.NullUUID
		if p, ok := auth.PrincipalFromContext(ctx); ok {
			viewerID = uuid.NullUUID{UUID: p.UserID, Valid: true}
		}
		res, errResp := svc.ListUserPoems(ctx, input.Username, viewerID, ListUserPoemsInput{
			Language: input.Language,
			Limit:    input.Limit,
			Cursor:   input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &PoemListOutput{}
		out.Body.Data = res.Items
		out.Body.Pagination = res.Pagination
		return out, nil
	})

	registerCollectionRoutes(v1, svc, authSvc, authOnly, verifiedOnly, optionalWithReadLimit)
}
