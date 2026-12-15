package auth

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

const (
	// RequiredCSRFHeader is the custom header name required on cookie-authenticated endpoints.
	RequiredCSRFHeader = "X-Requested-With"
	// RequiredCSRFValue is the expected custom header value for browser requests.
	RequiredCSRFValue = "QafiaWeb"
)

type principalCtxKey struct{}

// Principal represents the authenticated, DB-verified caller attached to request context.
type Principal struct {
	UserID            uuid.UUID
	Role              string
	EmailVerified     bool
	TokenVersion      int32
	PrimaryLanguage   string
	SelectedLanguages []string
}

// WithPrincipal attaches principal to ctx.
func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalCtxKey{}, principal)
}

// PrincipalFromContext retrieves the authenticated Principal from ctx, if present.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	if ctx == nil {
		return Principal{}, false
	}
	p, ok := ctx.Value(principalCtxKey{}).(Principal)
	return p, ok
}

// OptionalAuth validates a Bearer JWT when Authorization is present and attaches Principal.
// Requests without an Authorization header proceed anonymously.
func OptionalAuth(svc *Service) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		authHeader := strings.TrimSpace(ctx.Header("Authorization"))
		if authHeader == "" {
			next(ctx)
			return
		}
		token, ok := extractBearerToken(authHeader)
		if !ok {
			platform.WriteHumaErrorResponse(ctx, platform.Unauthorized(platform.CodeUnauthenticated, "Invalid authorization header."))
			return
		}
		if svc == nil {
			platform.WriteHumaErrorResponse(ctx, platform.ServiceUnavailable("Authentication service unavailable."))
			return
		}
		principal, errResp := svc.AuthenticateAccessToken(ctx.Context(), token)
		if errResp != nil {
			platform.WriteHumaErrorResponse(ctx, errResp)
			return
		}
		next(huma.WithContext(ctx, WithPrincipal(ctx.Context(), principal)))
	}
}

// RequireAuth enforces a valid Bearer JWT backed by an active user matching token_version.
func RequireAuth(svc *Service) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		authHeader := strings.TrimSpace(ctx.Header("Authorization"))
		token, ok := extractBearerToken(authHeader)
		if !ok {
			platform.WriteHumaErrorResponse(ctx, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required."))
			return
		}
		if svc == nil {
			platform.WriteHumaErrorResponse(ctx, platform.ServiceUnavailable("Authentication service unavailable."))
			return
		}
		principal, errResp := svc.AuthenticateAccessToken(ctx.Context(), token)
		if errResp != nil {
			platform.WriteHumaErrorResponse(ctx, errResp)
			return
		}
		next(huma.WithContext(ctx, WithPrincipal(ctx.Context(), principal)))
	}
}

// RequireVerifiedAuth enforces RequireAuth plus EmailVerified == true.
func RequireVerifiedAuth(svc *Service) func(huma.Context, func(huma.Context)) {
	reqAuth := RequireAuth(svc)
	return func(ctx huma.Context, next func(huma.Context)) {
		reqAuth(ctx, func(authedCtx huma.Context) {
			principal, ok := PrincipalFromContext(authedCtx.Context())
			if !ok {
				platform.WriteHumaErrorResponse(authedCtx, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required."))
				return
			}
			if !principal.EmailVerified {
				platform.WriteHumaErrorResponse(authedCtx, platform.Forbidden(platform.CodeEmailNotVerified, "Please verify your email address before continuing."))
				return
			}
			next(authedCtx)
		})
	}
}

// RequireAdmin enforces RequireAuth plus Role == "admin".
func RequireAdmin(svc *Service) func(huma.Context, func(huma.Context)) {
	reqAuth := RequireAuth(svc)
	return func(ctx huma.Context, next func(huma.Context)) {
		reqAuth(ctx, func(authedCtx huma.Context) {
			principal, ok := PrincipalFromContext(authedCtx.Context())
			if !ok {
				platform.WriteHumaErrorResponse(authedCtx, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required."))
				return
			}
			if principal.Role != "admin" {
				platform.WriteHumaErrorResponse(authedCtx, platform.Forbidden(platform.CodeForbidden, "Administrator access required."))
				return
			}
			next(authedCtx)
		})
	}
}

// ValidateCookieCSRF enforces X-Requested-With: QafiaWeb and an Origin in allowedOrigins.
func ValidateCookieCSRF(r *http.Request, allowedOrigins []string) *platform.ErrorResponse {
	if r == nil {
		return platform.BadRequest("Invalid request.")
	}
	return ValidateCookieCSRFHeaders(r.Header.Get(RequiredCSRFHeader), r.Header.Get("Origin"), allowedOrigins)
}

// ValidateCookieCSRFHeaders validates raw CSRF and Origin header values against allowedOrigins.
func ValidateCookieCSRFHeaders(requestedWith, origin string, allowedOrigins []string) *platform.ErrorResponse {
	if strings.TrimSpace(requestedWith) != RequiredCSRFValue {
		return platform.BadRequest("Missing or invalid X-Requested-With header.")
	}
	normalizedOrigin, ok := normalizeOrigin(origin)
	if !ok {
		return platform.BadRequest("Missing or invalid Origin header.")
	}
	for _, allowed := range allowedOrigins {
		if normAllowed, valid := normalizeOrigin(allowed); valid && normAllowed == normalizedOrigin {
			return nil
		}
	}
	return platform.BadRequest("Origin is not allowed.")
}

func normalizeOrigin(raw string) (string, bool) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" || strings.EqualFold(trimmed, "null") {
		return "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host), true
}

func extractBearerToken(header string) (string, bool) {
	if header == "" {
		return "", false
	}
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	return token, true
}
