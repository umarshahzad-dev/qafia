package ai

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

// PoemIDPathInput binds routes taking {poemId}.
type PoemIDPathInput struct {
	PoemID string `path:"poemId" doc:"UUIDv7 poem ID"`
}

// PoemAnalysisOutput wraps PoemAnalysisResponseDTO and dynamically sets HTTP 200 (cached) or 202 (queued).
type PoemAnalysisOutput struct {
	Status int
	Body   struct {
		Data PoemAnalysisResponseDTO `json:"data"`
	}
}

// GenerateDraftHTTPInput binds POST /api/v1/ai/generate.
type GenerateDraftHTTPInput struct {
	Body GenerateRequest
}

// JobOutput wraps JobDTO.
type JobOutput struct {
	Body struct {
		Data JobDTO `json:"data"`
	}
}

// JobIDPathInput binds GET /api/v1/ai/jobs/{jobId}.
type JobIDPathInput struct {
	JobID string `path:"jobId" doc:"UUIDv7 AI job ID"`
}

// ListAIJobsHTTPInput binds GET /api/v1/ai/jobs.
type ListAIJobsHTTPInput struct {
	Limit  int    `query:"limit" default:"20" doc:"Page size (1-50, default 20)"`
	Cursor string `query:"cursor" doc:"Opaque base64url pagination cursor"`
}

// ListAIJobsOutput wraps paginated JobDTO items alongside the user's daily quota summary.
type ListAIJobsOutput struct {
	Body struct {
		Data       []JobDTO               `json:"data"`
		Quota      QuotaSummaryDTO        `json:"quota"`
		Pagination platform.PaginationDTO `json:"pagination"`
	}
}

// RegisterRoutes mounts all async AI endpoints onto the Huma v1 API group.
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

	verifiedOnly := huma.Middlewares{auth.RequireVerifiedAuth(authSvc)}
	authWithReadLimit := huma.Middlewares{auth.RequireAuth(authSvc)}
	if readRateLimit != nil {
		authWithReadLimit = append(authWithReadLimit, readRateLimit)
	}

	huma.Register(v1, huma.Operation{
		OperationID: "poems-request-ai-analysis",
		Method:      http.MethodPost,
		Path:        "/poems/{poemId}/ai-analysis",
		Tags:        []string{"AI"},
		Summary:     "Return cached literary analysis or queue async Gemini analysis",
		Middlewares: verifiedOnly,
		Responses: map[string]*huma.Response{
			"200": {
				Description: "Cached literary analysis returned immediately (0 quota consumed)",
			},
			"202": {
				Description: "Async Gemini literary analysis job queued",
				Content: map[string]*huma.MediaType{
					"application/json": {
						Schema: &huma.Schema{
							Ref: "#/components/schemas/PoemAnalysisOutputBody",
						},
					},
				},
			},
		},
	}, func(ctx context.Context, input *PoemIDPathInput) (*PoemAnalysisOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("AI service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		poemID, err := parseNonNilUUID(input.PoemID)
		if err != nil {
			return nil, platform.BadRequest("Invalid poem ID.")
		}
		res, errResp := svc.RequestPoemAnalysis(ctx, principal.UserID, poemID)
		if errResp != nil {
			return nil, errResp
		}
		out := &PoemAnalysisOutput{
			Status: http.StatusAccepted,
		}
		if res.Cached {
			out.Status = http.StatusOK
		}
		out.Body.Data = res
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID:   "ai-generate-draft",
		Method:        http.MethodPost,
		Path:          "/ai/generate",
		Tags:          []string{"AI"},
		Summary:       "Queue async Gemini poetry draft generation",
		DefaultStatus: http.StatusAccepted,
		Middlewares:   verifiedOnly,
	}, func(ctx context.Context, input *GenerateDraftHTTPInput) (*JobOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("AI service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		dto, errResp := svc.RequestDraftGeneration(ctx, principal.UserID, input.Body)
		if errResp != nil {
			return nil, errResp
		}
		out := &JobOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "ai-get-job",
		Method:      http.MethodGet,
		Path:        "/ai/jobs/{jobId}",
		Tags:        []string{"AI"},
		Summary:     "Poll status and validated result of an owned AI job",
		Middlewares: authWithReadLimit,
	}, func(ctx context.Context, input *JobIDPathInput) (*JobOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("AI service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		jobID, err := parseNonNilUUID(input.JobID)
		if err != nil {
			return nil, platform.BadRequest("Invalid AI job ID.")
		}
		dto, errResp := svc.GetJob(ctx, principal.UserID, jobID)
		if errResp != nil {
			return nil, errResp
		}
		out := &JobOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(v1, huma.Operation{
		OperationID: "ai-list-jobs",
		Method:      http.MethodGet,
		Path:        "/ai/jobs",
		Tags:        []string{"AI"},
		Summary:     "List recent AI jobs and daily quota summary for the authenticated user",
		Middlewares: authWithReadLimit,
	}, func(ctx context.Context, input *ListAIJobsHTTPInput) (*ListAIJobsOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("AI service unavailable.")
		}
		principal, ok := auth.PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		res, errResp := svc.ListJobs(ctx, principal.UserID, input.Limit, input.Cursor)
		if errResp != nil {
			return nil, errResp
		}
		out := &ListAIJobsOutput{}
		out.Body.Data = res.Items
		out.Body.Quota = res.Quota
		out.Body.Pagination = res.Pagination
		return out, nil
	})
}

func parseNonNilUUID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil || id == uuid.Nil {
		return uuid.Nil, http.ErrNotSupported
	}
	return id, nil
}
