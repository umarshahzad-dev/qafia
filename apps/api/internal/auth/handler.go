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

// VerifyEmailRequestBody defines the JSON payload for POST /api/v1/auth/verify-email.
type VerifyEmailRequestBody struct {
	Token string `json:"token" doc:"24-hour email verification token"`
}

// VerifyEmailHTTPInput binds POST /api/v1/auth/verify-email.
type VerifyEmailHTTPInput struct {
	Body VerifyEmailRequestBody
}

// VerifyEmailOutput wraps VerifyEmailDTO.
type VerifyEmailOutput struct {
	Body struct {
		Data VerifyEmailDTO `json:"data"`
	}
}

// ResendVerificationOutput wraps ResendVerificationDTO.
type ResendVerificationOutput struct {
	Body struct {
		Data ResendVerificationDTO `json:"data"`
	}
}

// ForgotPasswordRequestBody defines the JSON payload for POST /api/v1/auth/forgot-password.
type ForgotPasswordRequestBody struct {
	Email string `json:"email" doc:"Account email address"`
}

// ForgotPasswordHTTPInput binds POST /api/v1/auth/forgot-password.
type ForgotPasswordHTTPInput struct {
	Body ForgotPasswordRequestBody
}

// ForgotPasswordOutput wraps MessageDTO.
type ForgotPasswordOutput struct {
	Body struct {
		Data MessageDTO `json:"data"`
	}
}

// ResetPasswordRequestBody defines the JSON payload for POST /api/v1/auth/reset-password.
type ResetPasswordRequestBody struct {
	Token       string `json:"token" doc:"30-minute password reset token"`
	NewPassword string `json:"newPassword" doc:"New passphrase (8-128 bytes)"`
}

// ResetPasswordHTTPInput binds POST /api/v1/auth/reset-password.
type ResetPasswordHTTPInput struct {
	Body ResetPasswordRequestBody
}

// ResetPasswordOutput wraps ResetPasswordDTO.
type ResetPasswordOutput struct {
	Body struct {
		Data ResetPasswordDTO `json:"data"`
	}
}

// ChangePasswordRequestBody defines the JSON payload for POST /api/v1/auth/change-password.
type ChangePasswordRequestBody struct {
	CurrentPassword string `json:"currentPassword" doc:"Current account password"`
	NewPassword     string `json:"newPassword" doc:"New passphrase (8-128 bytes)"`
}

// ChangePasswordHTTPInput binds POST /api/v1/auth/change-password.
type ChangePasswordHTTPInput struct {
	Body ChangePasswordRequestBody
}

// ChangePasswordOutput wraps SessionDTO without overwriting the refresh cookie.
type ChangePasswordOutput struct {
	Body struct {
		Data SessionDTO `json:"data"`
	}
}

// GoogleAuthRequestBody defines the JSON payload for POST /api/v1/auth/google.
type GoogleAuthRequestBody struct {
	IDToken           string   `json:"idToken" doc:"Google OIDC ID token"`
	Username          string   `json:"username,omitempty" doc:"Unique lowercase handle (3-30 chars, required for first-time signup)"`
	DisplayName       string   `json:"displayName,omitempty" doc:"Optional public display name (1-60 chars)"`
	PrimaryLanguage   string   `json:"primaryLanguage,omitempty" doc:"Primary writing/reading language code"`
	SelectedLanguages []string `json:"selectedLanguages,omitempty" doc:"1-5 active language codes"`
	AgeConfirmed      bool     `json:"ageConfirmed,omitempty" doc:"User confirms minimum age requirement"`
	TermsAccepted     bool     `json:"termsAccepted,omitempty" doc:"User accepts Terms of Service"`
}

// GoogleAuthHTTPInput binds POST /api/v1/auth/google.
type GoogleAuthHTTPInput struct {
	Body GoogleAuthRequestBody
}

// DeleteMeRequestBody defines the JSON step-up payload for DELETE /api/v1/users/me.
type DeleteMeRequestBody struct {
	Password      string `json:"password,omitempty" doc:"Current account password (for password accounts)"`
	GoogleIDToken string `json:"googleIdToken,omitempty" doc:"Fresh Google ID token (for Google-linked accounts)"`
}

// DeleteMeHTTPInput binds DELETE /api/v1/users/me.
type DeleteMeHTTPInput struct {
	Body DeleteMeRequestBody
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

	verifyEmailMiddlewares := huma.Middlewares{}
	forgotPasswordMiddlewares := huma.Middlewares{}
	resetPasswordMiddlewares := huma.Middlewares{}
	googleMiddlewares := huma.Middlewares{attachMeta}
	resendVerifyMiddlewares := huma.Middlewares{RequireAuth(svc)}
	changePasswordMiddlewares := huma.Middlewares{RequireAuth(svc)}
	deleteMeMiddlewares := huma.Middlewares{RequireAuth(svc)}
	if authIPRateLimit != nil {
		verifyEmailMiddlewares = append(verifyEmailMiddlewares, authIPRateLimit)
		forgotPasswordMiddlewares = append(forgotPasswordMiddlewares, authIPRateLimit)
		resetPasswordMiddlewares = append(resetPasswordMiddlewares, authIPRateLimit)
		googleMiddlewares = huma.Middlewares{authIPRateLimit, attachMeta}
		resendVerifyMiddlewares = append(resendVerifyMiddlewares, authIPRateLimit)
		changePasswordMiddlewares = append(changePasswordMiddlewares, authIPRateLimit)
		deleteMeMiddlewares = append(deleteMeMiddlewares, authIPRateLimit)
	}
	changePasswordMiddlewares = append(changePasswordMiddlewares, extractRefreshCookie)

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
		return buildSessionOutput(res, cfg.CookieSecure, cfg.CookieSameSite), nil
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
		return buildSessionOutput(res, cfg.CookieSecure, cfg.CookieSameSite), nil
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
				errResp = errResp.WithHeader("Set-Cookie", BuildClearRefreshCookie(cfg.CookieSecure, cfg.CookieSameSite))
			}
			return nil, errResp
		}
		return buildSessionOutput(res, cfg.CookieSecure, cfg.CookieSameSite), nil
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
			SetCookie: BuildClearRefreshCookie(cfg.CookieSecure, cfg.CookieSameSite),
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

	huma.Register(authGroup, huma.Operation{
		OperationID: "auth-verify-email",
		Method:      http.MethodPost,
		Path:        "/verify-email",
		Summary:     "Verify email address using a 24-hour single-use token",
		Middlewares: verifyEmailMiddlewares,
	}, func(ctx context.Context, input *VerifyEmailHTTPInput) (*VerifyEmailOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Authentication service unavailable.")
		}
		dto, errResp := svc.VerifyEmail(ctx, input.Body.Token)
		if errResp != nil {
			return nil, errResp
		}
		out := &VerifyEmailOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(authGroup, huma.Operation{
		OperationID: "auth-resend-verification",
		Method:      http.MethodPost,
		Path:        "/resend-verification",
		Summary:     "Re-issue a 24-hour email verification link",
		Middlewares: resendVerifyMiddlewares,
	}, func(ctx context.Context, _ *struct{}) (*ResendVerificationOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Authentication service unavailable.")
		}
		principal, ok := PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		dto, errResp := svc.ResendVerification(ctx, principal.UserID)
		if errResp != nil {
			return nil, errResp
		}
		out := &ResendVerificationOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(authGroup, huma.Operation{
		OperationID: "auth-forgot-password",
		Method:      http.MethodPost,
		Path:        "/forgot-password",
		Summary:     "Request a 30-minute password reset link",
		Middlewares: forgotPasswordMiddlewares,
	}, func(ctx context.Context, input *ForgotPasswordHTTPInput) (*ForgotPasswordOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Authentication service unavailable.")
		}
		dto, errResp := svc.ForgotPassword(ctx, input.Body.Email)
		if errResp != nil {
			return nil, errResp
		}
		out := &ForgotPasswordOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(authGroup, huma.Operation{
		OperationID: "auth-reset-password",
		Method:      http.MethodPost,
		Path:        "/reset-password",
		Summary:     "Reset password with a 30-minute token and revoke all sessions",
		Middlewares: resetPasswordMiddlewares,
	}, func(ctx context.Context, input *ResetPasswordHTTPInput) (*ResetPasswordOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Authentication service unavailable.")
		}
		dto, errResp := svc.ResetPassword(ctx, input.Body.Token, input.Body.NewPassword)
		if errResp != nil {
			return nil, errResp
		}
		out := &ResetPasswordOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(authGroup, huma.Operation{
		OperationID: "auth-change-password",
		Method:      http.MethodPost,
		Path:        "/change-password",
		Summary:     "Change account password and revoke other refresh sessions",
		Middlewares: changePasswordMiddlewares,
	}, func(ctx context.Context, input *ChangePasswordHTTPInput) (*ChangePasswordOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Authentication service unavailable.")
		}
		principal, ok := PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		rawCookie, _ := ctx.Value(refreshCookieCtxKey{}).(string)
		dto, errResp := svc.ChangePassword(ctx, principal.UserID, input.Body.CurrentPassword, input.Body.NewPassword, rawCookie)
		if errResp != nil {
			return nil, errResp
		}
		out := &ChangePasswordOutput{}
		out.Body.Data = dto
		return out, nil
	})

	huma.Register(authGroup, huma.Operation{
		OperationID: "auth-google",
		Method:      http.MethodPost,
		Path:        "/google",
		Summary:     "Authenticate or onboard with a Google ID token",
		Middlewares: googleMiddlewares,
	}, func(ctx context.Context, input *GoogleAuthHTTPInput) (*SessionOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Authentication service unavailable.")
		}
		res, errResp := svc.GoogleAuth(ctx, GoogleAuthInput{
			IDToken:           input.Body.IDToken,
			Username:          input.Body.Username,
			DisplayName:       input.Body.DisplayName,
			PrimaryLanguage:   input.Body.PrimaryLanguage,
			SelectedLanguages: input.Body.SelectedLanguages,
			AgeConfirmed:      input.Body.AgeConfirmed,
			TermsAccepted:     input.Body.TermsAccepted,
		}, metadataFromContext(ctx))
		if errResp != nil {
			return nil, errResp
		}
		return buildSessionOutput(res, cfg.CookieSecure, cfg.CookieSameSite), nil
	})

	huma.Register(v1, huma.Operation{
		OperationID:   "users-delete-me",
		Method:        http.MethodDelete,
		Path:          "/users/me",
		Tags:          []string{"Users"},
		Summary:       "Permanently delete authenticated account after step-up verification",
		DefaultStatus: http.StatusNoContent,
		Middlewares:   deleteMeMiddlewares,
	}, func(ctx context.Context, input *DeleteMeHTTPInput) (*LogoutOutput, error) {
		if svc == nil {
			return nil, platform.ServiceUnavailable("Authentication service unavailable.")
		}
		principal, ok := PrincipalFromContext(ctx)
		if !ok {
			return nil, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		if errResp := svc.DeleteMe(ctx, principal.UserID, DeleteMeInput{
			Password:      input.Body.Password,
			GoogleIDToken: input.Body.GoogleIDToken,
		}); errResp != nil {
			return nil, errResp
		}
		return &LogoutOutput{
			SetCookie: BuildClearRefreshCookie(cfg.CookieSecure, cfg.CookieSameSite),
		}, nil
	})
}

func resolveCookieSameSite(sameSite http.SameSite) http.SameSite {
	if sameSite == 0 {
		return http.SameSiteLaxMode
	}
	return sameSite
}

func buildSessionOutput(res Result, cookieSecure bool, sameSite http.SameSite) *SessionOutput {
	out := &SessionOutput{
		SetCookie: BuildRefreshCookie(res.RefreshToken, cookieSecure, sameSite),
	}
	out.Body.Data = res.Session
	return out
}

// BuildRefreshCookie formats the HttpOnly refresh token Set-Cookie header value.
func BuildRefreshCookie(rawToken string, secure bool, sameSite http.SameSite) string {
	return (&http.Cookie{
		Name:     RefreshCookieName,
		Value:    rawToken,
		Path:     RefreshCookiePath,
		MaxAge:   int(RefreshTokenTTL.Seconds()),
		HttpOnly: true,
		Secure:   secure,
		SameSite: resolveCookieSameSite(sameSite),
	}).String()
}

// BuildClearRefreshCookie formats the expired Set-Cookie header value used to clear refresh cookies.
func BuildClearRefreshCookie(secure bool, sameSite http.SameSite) string {
	return (&http.Cookie{
		Name:     RefreshCookieName,
		Value:    "",
		Path:     RefreshCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: resolveCookieSameSite(sameSite),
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
