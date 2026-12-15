package auth

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

const (
	// RefreshCookieName is the HttpOnly refresh cookie name.
	RefreshCookieName = "qafia_refresh"
	// RefreshCookiePath scopes the refresh cookie strictly to auth endpoints.
	RefreshCookiePath = "/api/v1/auth"
)

type requestMetaCtxKey struct{}
type refreshCookieCtxKey struct{}

// RegisterRequestBody defines the JSON payload for POST /api/v1/auth/register.
type RegisterRequestBody struct {
	Email             string   `json:"email" doc:"User email address"`
	Username          string   `json:"username" doc:"Unique lowercase handle (3-30 chars)"`
	DisplayName       string   `json:"displayName" doc:"Public display name (1-60 chars)"`
	Password          string   `json:"password" doc:"Account passphrase (8-128 bytes)"`
	PrimaryLanguage   string   `json:"primaryLanguage" doc:"Primary writing/reading language code"`
	SelectedLanguages []string `json:"selectedLanguages" doc:"1-5 active language codes"`
	AgeConfirmed      bool     `json:"ageConfirmed" doc:"User confirms minimum age requirement"`
	TermsAccepted     bool     `json:"termsAccepted" doc:"User accepts Terms of Service"`
}

// RegisterHTTPInput binds POST /api/v1/auth/register.
type RegisterHTTPInput struct {
	Body RegisterRequestBody
}

// LoginRequestBody defines the JSON payload for POST /api/v1/auth/login.
type LoginRequestBody struct {
	Email    string `json:"email" doc:"Account email address"`
	Password string `json:"password" doc:"Account password"`
}

// LoginHTTPInput binds POST /api/v1/auth/login.
type LoginHTTPInput struct {
	Body LoginRequestBody
}

// SessionOutput wraps SessionDTO and sets the qafia_refresh HttpOnly cookie.
type SessionOutput struct {
	SetCookie string `header:"Set-Cookie"`
	Body      struct {
		Data SessionDTO `json:"data"`
	}
}

// LogoutOutput clears the qafia_refresh cookie on 204 No Content.
type LogoutOutput struct {
	SetCookie string `header:"Set-Cookie"`
}

// MeOutput wraps the authenticated user's PrivateUserDTO.
type MeOutput struct {
	Body struct {
		Data PrivateUserDTO `json:"data"`
	}
}

// RegisterRoutes mounts /api/v1/auth endpoints onto v1.
func RegisterRoutes(v1 *huma.Group, svc *Service, limiter *platform.RateLimiter, cfg platform.Config) {
	authGroup := huma.NewGroup(v1, "/auth")
	authGroup.UseSimpleModifier(func(op *huma.Operation) {
		op.Tags = []string{"Auth"}
	})

	var authIPRateLimit func(huma.Context, func(huma.Context))
	var readUserRateLimit func(huma.Context, func(huma.Context))
	if limiter != nil {
		authIPRateLimit = limiter.HumaMiddleware(platform.RateLimitAuth, func(ctx huma.Context) string {
			return platform.ClientIPFromAddr(ctx.RemoteAddr())
		})
		readUserRateLimit = limiter.HumaMiddleware(platform.RateLimitRead, func(ctx huma.Context) string {
			if p, ok := PrincipalFromContext(ctx.Context()); ok {
				return p.UserID.String()
			}
			return platform.ClientIPFromAddr(ctx.RemoteAddr())
		})
	}

	csrfGuard := func(ctx huma.Context, next func(huma.Context)) {
		if errResp := ValidateCookieCSRFHeaders(ctx.Header(RequiredCSRFHeader), ctx.Header("Origin"), cfg.AllowedOrigins); errResp != nil {
			platform.WriteHumaErrorResponse(ctx, errResp)
			return
		}
		next(ctx)
	}

	attachMeta := func(ctx huma.Context, next func(huma.Context)) {
		meta := RequestMetadata{
			ClientIP:  platform.ClientIPFromAddr(ctx.RemoteAddr()),
			UserAgent: ctx.Header("User-Agent"),
		}
		next(huma.WithContext(ctx, context.WithValue(ctx.Context(), requestMetaCtxKey{}, meta)))
	}

	extractRefreshCookie := func(ctx huma.Context, next func(huma.Context)) {
		raw := parseRefreshCookie(ctx.Header("Cookie"))
		next(huma.WithContext(ctx, context.WithValue(ctx.Context(), refreshCookieCtxKey{}, raw)))
	}

	registerMiddlewares := huma.Middlewares{attachMeta}
	loginMiddlewares := huma.Middlewares{attachMeta}
	refreshMiddlewares := huma.Middlewares{attachMeta, csrfGuard, extractRefreshCookie}
	if authIPRateLimit != nil {
		registerMiddlewares = huma.Middlewares{authIPRateLimit, attachMeta}
		loginMiddlewares = huma.Middlewares{authIPRateLimit, attachMeta}
		refreshMiddlewares = huma.Middlewares{authIPRateLimit, attachMeta, csrfGuard, extractRefreshCookie}
	}

	logoutMiddlewares := huma.Middlewares{csrfGuard, extractRefreshCookie}
	meMiddlewares := huma.Middlewares{RequireAuth(svc)}
	if readUserRateLimit != nil {
		meMiddlewares = append(meMiddlewares, readUserRateLimit)
	}

	huma.Register(authGroup, huma.Operation{
		OperationID:   "auth-register",
		Method:        http.MethodPost,
		Path:          "/register",
		Summary:       "Register a new email/password account",
		DefaultStatus: http.StatusCreated,
		Middlewares:   registerMiddlewares,
	}, func(ctx context.Context, input *RegisterHTTPInput) (*SessionOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Authentication service unavailable.")
		}
		res, errResp := svc.Register(ctx, RegisterInput{
			Email:             input.Body.Email,
			Username:          input.Body.Username,
			DisplayName:       input.Body.DisplayName,
			Password:          input.Body.Password,
			PrimaryLanguage:   input.Body.PrimaryLanguage,
			SelectedLanguages: input.Body.SelectedLanguages,
			AgeConfirmed:      input.Body.AgeConfirmed,
			TermsAccepted:     input.Body.TermsAccepted,
		}, metadataFromContext(ctx))
		if errResp != nil {
			return nil, errResp
		}
		return buildSessionOutput(res, cfg.CookieSecure), nil
	})

	huma.Register(authGroup, huma.Operation{
		OperationID: "auth-login",
		Method:      http.MethodPost,
		Path:        "/login",
		Summary:     "Log in with email and password",
		Middlewares: loginMiddlewares,
	}, func(ctx context.Context, input *LoginHTTPInput) (*SessionOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Authentication service unavailable.")
		}
		res, errResp := svc.Login(ctx, LoginInput{
			Email:    input.Body.Email,
			Password: input.Body.Password,
		}, metadataFromContext(ctx))
		if errResp != nil {
			return nil, errResp
		}
		return buildSessionOutput(res, cfg.CookieSecure), nil
	})

	huma.Register(authGroup, huma.Operation{
		OperationID: "auth-refresh",
		Method:      http.MethodPost,
		Path:        "/refresh",
		Summary:     "Rotate refresh cookie and issue a new access JWT",
		Middlewares: refreshMiddlewares,
	}, func(ctx context.Context, _ *struct{}) (*SessionOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Authentication service unavailable.")
		}
		rawCookie, _ := ctx.Value(refreshCookieCtxKey{}).(string)
		res, clearCookie, errResp := svc.Refresh(ctx, rawCookie, metadataFromContext(ctx))
		if errResp != nil {
			if clearCookie {
				errResp = errResp.WithHeader("Set-Cookie", buildClearRefreshCookie(cfg.CookieSecure))
			}
			return nil, errResp
		}
		return buildSessionOutput(res, cfg.CookieSecure), nil
	})

	huma.Register(authGroup, huma.Operation{
		OperationID:   "auth-logout",
		Method:        http.MethodPost,
		Path:          "/logout",
		Summary:       "Revoke current refresh token family and clear cookie",
		DefaultStatus: http.StatusNoContent,
		Middlewares:   logoutMiddlewares,
	}, func(ctx context.Context, _ *struct{}) (*LogoutOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Authentication service unavailable.")
		}
		rawCookie, _ := ctx.Value(refreshCookieCtxKey{}).(string)
		if errResp := svc.Logout(ctx, rawCookie); errResp != nil {
			return nil, errResp
		}
		return &LogoutOutput{
			SetCookie: buildClearRefreshCookie(cfg.CookieSecure),
		}, nil
	})

	huma.Register(authGroup, huma.Operation{
		OperationID: "auth-me",
		Method:      http.MethodGet,
		Path:        "/me",
		Summary:     "Get authenticated user profile and preferences",
		Middlewares: meMiddlewares,
	}, func(ctx context.Context, _ *struct{}) (*MeOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Authentication service unavailable.")
		}
		principal, ok := PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		dto, errResp := svc.Me(ctx, principal.UserID)
		if errResp != nil {
			return nil, errResp
		}
		out := &MeOutput{}
		out.Body.Data = dto
		return out, nil
	})
}

func buildSessionOutput(res Result, cookieSecure bool) *SessionOutput {
	out := &SessionOutput{
		SetCookie: buildRefreshCookie(res.RefreshToken, cookieSecure),
	}
	out.Body.Data = res.Session
	return out
}

func buildRefreshCookie(rawToken string, secure bool) string {
	return (&http.Cookie{
		Name:     RefreshCookieName,
		Value:    rawToken,
		Path:     RefreshCookiePath,
		MaxAge:   int(RefreshTokenTTL.Seconds()),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}).String()
}

func buildClearRefreshCookie(secure bool) string {
	return (&http.Cookie{
		Name:     RefreshCookieName,
		Value:    "",
		Path:     RefreshCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}).String()
}

func parseRefreshCookie(cookieHeader string) string {
	if cookieHeader == "" {
		return ""
	}
	cookies, err := http.ParseCookie(cookieHeader)
	if err != nil {
		return ""
	}
	for _, c := range cookies {
		if c.Name == RefreshCookieName {
			return c.Value
		}
	}
	return ""
}

func metadataFromContext(ctx context.Context) RequestMetadata {
	if ctx == nil {
		return RequestMetadata{}
	}
	meta, _ := ctx.Value(requestMetaCtxKey{}).(RequestMetadata)
	return meta
}
