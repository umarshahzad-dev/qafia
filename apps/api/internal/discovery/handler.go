package discovery

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/poems"
)

// ForYouHTTPInput binds GET /api/v1/feeds/for-you.
type ForYouHTTPInput struct {
	Language string `query:"language" doc:"Optional ISO 639-1 language filter"`
	Limit    int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor   string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// FollowingHTTPInput binds GET /api/v1/feeds/following.
type FollowingHTTPInput struct {
	Limit  int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// ExploreHTTPInput binds GET /api/v1/explore.
type ExploreHTTPInput struct {
	Language string `query:"language" doc:"Optional ISO 639-1 language filter"`
	Hashtag  string `query:"hashtag" doc:"Optional hashtag filter (leading # allowed)"`
	Sort     string `query:"sort" default:"popular" doc:"Sort mode: popular or recent"`
	Limit    int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor   string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// TrendingHTTPInput binds GET /api/v1/trending.
type TrendingHTTPInput struct {
	Language string `query:"language" doc:"Optional ISO 639-1 language code (defaults to viewer primaryLanguage or en)"`
}

// DiscoverWritersHTTPInput binds GET /api/v1/discover/writers.
type DiscoverWritersHTTPInput struct {
	Language string `query:"language" doc:"Optional ISO 639-1 language filter"`
	Limit    int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor   string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// SearchHTTPInput binds GET /api/v1/search.
type SearchHTTPInput struct {
	Q        string `query:"q" required:"true" doc:"Search query (1-100 characters)"`
	Type     string `query:"type" default:"all" doc:"Search scope: all, poems, or users"`
	Language string `query:"language" doc:"Optional ISO 639-1 language filter"`
	Limit    int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor   string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// PoemFeedOutput wraps a cursor-paginated list of PoemDTO items.
type PoemFeedOutput struct {
	Body struct {
		Data       []poems.PoemDTO        `json:"data"`
		Pagination platform.PaginationDTO `json:"pagination"`
	}
}

// FollowingFeedOutput wraps a cursor-paginated list of FollowingFeedItemDTO items.
type FollowingFeedOutput struct {
	Body struct {
		Data       []FollowingFeedItemDTO `json:"data"`
		Pagination platform.PaginationDTO `json:"pagination"`
	}
}

// TrendingOutput wraps TrendingDTO.
type TrendingOutput struct {
	Body struct {
		Data TrendingDTO `json:"data"`
	}
}

// WritersOutput wraps a cursor-paginated list of WriterSummaryDTO items.
type WritersOutput struct {
	Body struct {
		Data       []WriterSummaryDTO     `json:"data"`
		Pagination platform.PaginationDTO `json:"pagination"`
	}
}

// SearchOutput wraps SearchResultDTO and cursor pagination metadata.
type SearchOutput struct {
	Body struct {
		Data       SearchResultDTO        `json:"data"`
		Pagination platform.PaginationDTO `json:"pagination"`
	}
}

// RegisterRoutes mounts all discovery, feed, trending, writer, and search routes onto v1.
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

	optionalWithReadLimit := huma.Middlewares{auth.OptionalAuth(authSvc)}
	authWithReadLimit := huma.Middlewares{auth.RequireAuth(authSvc)}
	if readRateLimit != nil {
		optionalWithReadLimit = append(optionalWithReadLimit, readRateLimit)
		authWithReadLimit = append(authWithReadLimit, readRateLimit)
	}

	huma.Register(v1, huma.Operation{
		OperationID: "feeds-for-you",
		Method:      http.MethodGet,
		Path:        "/feeds/for-you",
		Tags:        []string{"Discovery"},
		Summary:     "Get ranked For You poetry feed",
		Middlewares: optionalWithReadLimit,
	}, func(ctx context.Context, input *ForYouHTTPInput) (*PoemFeedOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Discovery service unavailable.")
		}
		var viewer *auth.Principal
		if p, ok := auth.PrincipalFromContext(ctx); ok {
			viewer = &p
		}
		res, errResp := svc.GetForYouFeed(ctx, viewer, ForYouInput{
			Language: input.Language,
			Limit:    input.Limit,
			Cursor:   input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		var out PoemFeedOutput
		out.Body.Data = res.Items
		out.Body.Pagination = res.Pagination
		return &out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "feeds-following",
		Method:      http.MethodGet,
		Path:        "/feeds/following",
		Tags:        []string{"Discovery"},
		Summary:     "Get reverse-chronological Following feed",
		Middlewares: authWithReadLimit,
	}, func(ctx context.Context, input *FollowingHTTPInput) (*FollowingFeedOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Discovery service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		res, errResp := svc.GetFollowingFeed(ctx, principal, FollowingInput{
			Limit:  input.Limit,
			Cursor: input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		var out FollowingFeedOutput
		out.Body.Data = res.Items
		out.Body.Pagination = res.Pagination
		return &out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "discovery-explore",
		Method:      http.MethodGet,
		Path:        "/explore",
		Tags:        []string{"Discovery"},
		Summary:     "Explore poems by language community and hashtag",
		Middlewares: optionalWithReadLimit,
	}, func(ctx context.Context, input *ExploreHTTPInput) (*PoemFeedOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Discovery service unavailable.")
		}
		var viewer *auth.Principal
		if p, ok := auth.PrincipalFromContext(ctx); ok {
			viewer = &p
		}
		res, errResp := svc.Explore(ctx, viewer, ExploreInput{
			Language: input.Language,
			Hashtag:  input.Hashtag,
			Sort:     input.Sort,
			Limit:    input.Limit,
			Cursor:   input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		var out PoemFeedOutput
		out.Body.Data = res.Items
		out.Body.Pagination = res.Pagination
		return &out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "discovery-trending",
		Method:      http.MethodGet,
		Path:        "/trending",
		Tags:        []string{"Discovery"},
		Summary:     "Get 24h trending hashtags and poems",
		Middlewares: optionalWithReadLimit,
	}, func(ctx context.Context, input *TrendingHTTPInput) (*TrendingOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Discovery service unavailable.")
		}
		var viewer *auth.Principal
		if p, ok := auth.PrincipalFromContext(ctx); ok {
			viewer = &p
		}
		res, errResp := svc.GetTrending(ctx, viewer, TrendingInput{
			Language: input.Language,
		})
		if errResp != nil {
			return nil, errResp
		}
		var out TrendingOutput
		out.Body.Data = res
		return &out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "discovery-writers",
		Method:      http.MethodGet,
		Path:        "/discover/writers",
		Tags:        []string{"Discovery"},
		Summary:     "Discover active and emerging writers",
		Middlewares: optionalWithReadLimit,
	}, func(ctx context.Context, input *DiscoverWritersHTTPInput) (*WritersOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Discovery service unavailable.")
		}
		var viewer *auth.Principal
		if p, ok := auth.PrincipalFromContext(ctx); ok {
			viewer = &p
		}
		res, errResp := svc.DiscoverWriters(ctx, viewer, DiscoverWritersInput{
			Language: input.Language,
			Limit:    input.Limit,
			Cursor:   input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		var out WritersOutput
		out.Body.Data = res.Items
		out.Body.Pagination = res.Pagination
		return &out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "discovery-search",
		Method:      http.MethodGet,
		Path:        "/search",
		Tags:        []string{"Discovery"},
		Summary:     "Search poems and writers across 5 languages",
		Middlewares: optionalWithReadLimit,
	}, func(ctx context.Context, input *SearchHTTPInput) (*SearchOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Discovery service unavailable.")
		}
		var viewer *auth.Principal
		if p, ok := auth.PrincipalFromContext(ctx); ok {
			viewer = &p
		}
		res, errResp := svc.Search(ctx, viewer, SearchInput{
			Q:        input.Q,
			Type:     input.Type,
			Language: input.Language,
			Limit:    input.Limit,
			Cursor:   input.Cursor,
		})
		if errResp != nil {
			return nil, errResp
		}
		var out SearchOutput
		out.Body.Data = res.Data
		out.Body.Pagination = res.Pagination
		return &out, nil
	})
}
