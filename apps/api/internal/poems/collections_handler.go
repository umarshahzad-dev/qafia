package poems

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

// CreateCollectionRequestBody defines the JSON payload for POST /api/v1/collections.
type CreateCollectionRequestBody struct {
	Name        string `json:"name" doc:"Collection title (1-80 chars)"`
	Description string `json:"description,omitempty" doc:"Optional chapbook description (0-300 chars)"`
	IsPublic    *bool  `json:"isPublic,omitempty" doc:"Whether collection is visible on public profile (default true)"`
}

// CreateCollectionHTTPInput binds POST /api/v1/collections.
type CreateCollectionHTTPInput struct {
	Body CreateCollectionRequestBody
}

// CollectionOutput wraps a single CollectionDTO.
type CollectionOutput struct {
	Body struct {
		Data CollectionDTO `json:"data"`
	}
}

// CollectionIDPathInput binds routes taking {collectionId}.
type CollectionIDPathInput struct {
	CollectionID string `path:"collectionId" doc:"UUIDv7 collection ID"`
}

// ListUserCollectionsHTTPInput binds GET /api/v1/users/{username}/collections.
type ListUserCollectionsHTTPInput struct {
	Username string `path:"username" doc:"Target user's handle"`
	Limit    int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor   string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// CollectionListOutput wraps a cursor-paginated list of CollectionDTO items.
type CollectionListOutput struct {
	Body struct {
		Data       []CollectionDTO `json:"data"`
		Pagination PaginationDTO   `json:"pagination"`
	}
}

// GetCollectionHTTPInput binds GET /api/v1/collections/{collectionId}.
type GetCollectionHTTPInput struct {
	CollectionID string `path:"collectionId" doc:"UUIDv7 collection ID"`
	Limit        int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor       string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// CollectionDetailOutput wraps CollectionDetailDTO and poem pagination metadata.
type CollectionDetailOutput struct {
	Body struct {
		Data       CollectionDetailDTO `json:"data"`
		Pagination PaginationDTO       `json:"pagination"`
	}
}

// UpdateCollectionRequestBody defines the partial JSON payload for PATCH /api/v1/collections/{collectionId}.
type UpdateCollectionRequestBody struct {
	Name        *string `json:"name,omitempty" doc:"Updated collection title (1-80 chars)"`
	Description *string `json:"description,omitempty" doc:"Updated description (0-300 chars)"`
	IsPublic    *bool   `json:"isPublic,omitempty" doc:"Updated visibility"`
}

// UpdateCollectionHTTPInput binds PATCH /api/v1/collections/{collectionId}.
type UpdateCollectionHTTPInput struct {
	CollectionID string `path:"collectionId" doc:"UUIDv7 collection ID"`
	Body         UpdateCollectionRequestBody
}

// AddPoemToCollectionRequestBody defines the JSON payload for POST /api/v1/collections/{collectionId}/poems.
type AddPoemToCollectionRequestBody struct {
	PoemID string `json:"poemId" doc:"UUIDv7 poem ID to add"`
}

// AddPoemToCollectionHTTPInput binds POST /api/v1/collections/{collectionId}/poems.
type AddPoemToCollectionHTTPInput struct {
	CollectionID string `path:"collectionId" doc:"UUIDv7 collection ID"`
	Body         AddPoemToCollectionRequestBody
}

// RemovePoemFromCollectionHTTPInput binds DELETE /api/v1/collections/{collectionId}/poems/{poemId}.
type RemovePoemFromCollectionHTTPInput struct {
	CollectionID string `path:"collectionId" doc:"UUIDv7 collection ID"`
	PoemID       string `path:"poemId" doc:"UUIDv7 poem ID"`
}

// CollectionPoemStatusOutput wraps CollectionPoemStatusDTO.
type CollectionPoemStatusOutput struct {
	Body struct {
		Data CollectionPoemStatusDTO `json:"data"`
	}
}

func registerCollectionRoutes(
	v1 *huma.Group,
	svc *Service,
	authSvc *auth.Service,
	authOnly huma.Middlewares,
	verifiedOnly huma.Middlewares,
	optionalWithReadLimit huma.Middlewares,
) {
	_ = authSvc

	huma.Register(v1, huma.Operation{
		OperationID:   "collections-create",
		Method:        http.MethodPost,
		Path:          "/collections",
		Tags:          []string{"Collections"},
		Summary:       "Create a new chapbook collection",
		DefaultStatus: http.StatusCreated,
		Middlewares:   verifiedOnly,
	}, func(ctx context.Context, input *CreateCollectionHTTPInput) (*CollectionOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Collection service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		dto, errResp := svc.CreateCollection(ctx, principal, CreateCollectionInput{
			Name:        input.Body.Name,
			Description: input.Body.Description,
			IsPublic:    input.Body.IsPublic,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &CollectionOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "users-list-collections",
		Method:      http.MethodGet,
		Path:        "/users/{username}/collections",
		Tags:        []string{"Users", "Collections"},
		Summary:     "List a poet's collections",
		Middlewares: optionalWithReadLimit,
	}, func(ctx context.Context, input *ListUserCollectionsHTTPInput) (*CollectionListOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Collection service unavailable.")
		}
		var viewerID uuid.NullUUID
		if p, ok := auth.PrincipalFromContext(ctx); ok {
			viewerID = uuid.NullUUID{UUID: p.UserID, Valid: true}
		}
		res, errResp := svc.ListUserCollections(ctx, input.Username, viewerID, ListCollectionsInput{
			Limit:  input.Limit,
			Cursor: input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &CollectionListOutput{}
		out.Body.Data = res.Items
		out.Body.Pagination = res.Pagination
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "collections-get",
		Method:      http.MethodGet,
		Path:        "/collections/{collectionId}",
		Tags:        []string{"Collections"},
		Summary:     "Get a chapbook collection and its visible poems",
		Middlewares: optionalWithReadLimit,
	}, func(ctx context.Context, input *GetCollectionHTTPInput) (*CollectionDetailOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Collection service unavailable.")
		}
		collectionID, err := uuid.Parse(input.CollectionID)
		if err != nil || collectionID == uuid.Nil {
			return nil, platform.BadRequest("Invalid collection ID.")
		}
		var viewerID uuid.NullUUID
		if p, ok := auth.PrincipalFromContext(ctx); ok {
			viewerID = uuid.NullUUID{UUID: p.UserID, Valid: true}
		}
		res, errResp := svc.GetCollection(ctx, collectionID, viewerID, ListCollectionsInput{
			Limit:  input.Limit,
			Cursor: input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &CollectionDetailOutput{}
		out.Body.Data = res.Data
		out.Body.Pagination = res.Pagination
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "collections-update",
		Method:      http.MethodPatch,
		Path:        "/collections/{collectionId}",
		Tags:        []string{"Collections"},
		Summary:     "Update an owned collection's name, description, or visibility",
		Middlewares: authOnly,
	}, func(ctx context.Context, input *UpdateCollectionHTTPInput) (*CollectionOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Collection service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		collectionID, err := uuid.Parse(input.CollectionID)
		if err != nil || collectionID == uuid.Nil {
			return nil, platform.BadRequest("Invalid collection ID.")
		}
		dto, errResp := svc.UpdateCollection(ctx, principal.UserID, collectionID, UpdateCollectionInput{
			Name:        input.Body.Name,
			Description: input.Body.Description,
			IsPublic:    input.Body.IsPublic,
		})
		if errResp != nil {
			return nil, errResp
		}
		out := &CollectionOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID:   "collections-delete",
		Method:        http.MethodDelete,
		Path:          "/collections/{collectionId}",
		Tags:          []string{"Collections"},
		Summary:       "Delete an owned collection",
		DefaultStatus: http.StatusNoContent,
		Middlewares:   authOnly,
	}, func(ctx context.Context, input *CollectionIDPathInput) (*struct{}, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Collection service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		collectionID, err := uuid.Parse(input.CollectionID)
		if err != nil || collectionID == uuid.Nil {
			return nil, platform.BadRequest("Invalid collection ID.")
		}
		if errResp := svc.DeleteCollection(ctx, principal.UserID, collectionID); errResp != nil {
			return nil, errResp
		}
		return nil, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "collections-add-poem",
		Method:      http.MethodPost,
		Path:        "/collections/{collectionId}/poems",
		Tags:        []string{"Collections"},
		Summary:     "Add a published poem to an owned collection",
		Middlewares: authOnly,
	}, func(ctx context.Context, input *AddPoemToCollectionHTTPInput) (*CollectionPoemStatusOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Collection service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		collectionID, err := uuid.Parse(input.CollectionID)
		if err != nil || collectionID == uuid.Nil {
			return nil, platform.BadRequest("Invalid collection ID.")
		}
		poemID, err := uuid.Parse(strings.TrimSpace(input.Body.PoemID))
		if err != nil || poemID == uuid.Nil {
			return nil, platform.ValidationError("One or more fields are invalid.", map[string][]string{
				"poemId": {"Must be a valid poem ID."},
			})
		}
		dto, errResp := svc.AddPoemToCollection(ctx, principal.UserID, collectionID, poemID)
		if errResp != nil {
			return nil, errResp
		}
		out := &CollectionPoemStatusOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "collections-remove-poem",
		Method:      http.MethodDelete,
		Path:        "/collections/{collectionId}/poems/{poemId}",
		Tags:        []string{"Collections"},
		Summary:     "Remove a poem from an owned collection",
		Middlewares: authOnly,
	}, func(ctx context.Context, input *RemovePoemFromCollectionHTTPInput) (*CollectionPoemStatusOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Collection service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		collectionID, err := uuid.Parse(input.CollectionID)
		if err != nil || collectionID == uuid.Nil {
			return nil, platform.BadRequest("Invalid collection ID.")
		}
		poemID, err := uuid.Parse(input.PoemID)
		if err != nil || poemID == uuid.Nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		dto, errResp := svc.RemovePoemFromCollection(ctx, principal.UserID, collectionID, poemID)
		if errResp != nil {
			return nil, errResp
		}
		out := &CollectionPoemStatusOutput{}
		out.Body.Data = dto
		return out, nil
	})
}
