package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

const (
	accessTokenExpiresInSeconds = 900
	emailVerifyTokenTTL         = 24 * time.Hour
	passwordResetTokenTTL       = 30 * time.Minute
	googleDeleteMaxTokenAge     = 10 * time.Minute
	googleDeleteMaxClockSkew    = 1 * time.Minute
	authPurposeEmailVerify      = "email_verify"
	authPurposePasswordReset    = "password_reset"
	mediaDeleteEnqueueBatchSize = 200
)

var usernameRegex = regexp.MustCompile(`^[a-z0-9_]{3,30}$`)

// RequestMetadata holds transport context for session auditing.
type RequestMetadata struct {
	ClientIP  string
	UserAgent string
}

// RegisterInput captures registration parameters prior to persistence.
type RegisterInput struct {
	Email             string
	Username          string
	DisplayName       string
	Password          string
	PrimaryLanguage   string
	SelectedLanguages []string
	AgeConfirmed      bool
	TermsAccepted     bool
}

// LoginInput captures email/password credentials for login.
type LoginInput struct {
	Email    string
	Password string
}

// GoogleAuthInput captures Google OAuth sign-in and first-time onboarding parameters.
type GoogleAuthInput struct {
	IDToken           string
	Username          string
	DisplayName       string
	PrimaryLanguage   string
	SelectedLanguages []string
	AgeConfirmed      bool
	TermsAccepted     bool
}

// DeleteMeInput captures step-up credentials for self-service account deletion.
type DeleteMeInput struct {
	Password      string
	GoogleIDToken string
}

// VerifyEmailDTO represents the response payload for POST /auth/verify-email.
type VerifyEmailDTO struct {
	Verified bool `json:"verified"`
}

// ResendVerificationDTO represents the response payload for POST /auth/resend-verification.
type ResendVerificationDTO struct {
	Sent            bool `json:"sent"`
	AlreadyVerified bool `json:"alreadyVerified"`
}

// MessageDTO represents a generic message response payload.
type MessageDTO struct {
	Message string `json:"message"`
}

// ResetPasswordDTO represents the response payload for POST /auth/reset-password.
type ResetPasswordDTO struct {
	Reset bool `json:"reset"`
}

// PrivateUserDTO represents the authenticated user's private profile returned by /auth/* endpoints.
type PrivateUserDTO struct {
	ID                uuid.UUID `json:"id"`
	Username          string    `json:"username"`
	DisplayName       string    `json:"displayName"`
	Email             string    `json:"email"`
	EmailVerified     bool      `json:"emailVerified"`
	Role              string    `json:"role"`
	Bio               string    `json:"bio"`
	Location          string    `json:"location"`
	Influences        []string  `json:"influences"`
	AvatarURL         *string   `json:"avatarUrl"`
	CoverURL          *string   `json:"coverUrl"`
	Theme             string    `json:"theme"`
	InterfaceLanguage string    `json:"interfaceLanguage"`
	PrimaryLanguage   string    `json:"primaryLanguage"`
	SelectedLanguages []string  `json:"selectedLanguages"`
	FollowersCount    int32     `json:"followersCount"`
	FollowingCount    int32     `json:"followingCount"`
	PoemsCount        int32     `json:"poemsCount"`
	CreatedAt         time.Time `json:"createdAt"`
}

// SessionDTO represents the JSON response payload for register, login, refresh, and change-password.
type SessionDTO struct {
	AccessToken string         `json:"accessToken"`
	ExpiresIn   int            `json:"expiresIn"`
	User        PrivateUserDTO `json:"user"`
}

// Result bundles the public session DTO and the opaque refresh token for the HttpOnly cookie.
type Result struct {
	Session      SessionDTO
	RefreshToken string
}

// Service implements core authentication, session rotation, OAuth, recovery, and account deletion.
type Service struct {
	pool            *pgxpool.Pool
	queries         db.Querier
	jwtSecret       string
	enqueuer        platform.TaskEnqueuer
	googleVerifier  GoogleTokenVerifier
	googleClientID  string
	s3PublicBaseURL string
	sseRevoker      func(ctx context.Context, userID uuid.UUID) error
	logger          *slog.Logger
	now             func() time.Time
}

// NewService constructs an auth Service.
func NewService(
	pool *pgxpool.Pool,
	queries db.Querier,
	jwtSecret string,
	enqueuer platform.TaskEnqueuer,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = platform.NewLogger(nil)
	}
	return &Service{
		pool:      pool,
		queries:   queries,
		jwtSecret: jwtSecret,
		enqueuer:  enqueuer,
		logger:    logger,
		now:       time.Now,
	}
}

// WithClock overrides the clock used by Service (for deterministic tests).
func (s *Service) WithClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// WithGoogleOAuth configures Google ID token verification for OAuth login and step-up deletion.
func (s *Service) WithGoogleOAuth(verifier GoogleTokenVerifier, clientID string) {
	s.googleVerifier = verifier
	s.googleClientID = strings.TrimSpace(clientID)
}

// WithMediaPublicBaseURL configures the public base URL used to resolve avatarUrl/coverUrl on PrivateUserDTO.
func (s *Service) WithMediaPublicBaseURL(baseURL string) {
	s.s3PublicBaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
}

// WithSSERevoker configures an optional post-commit callback to terminate active SSE streams on account deletion.
func (s *Service) WithSSERevoker(revoker func(ctx context.Context, userID uuid.UUID) error) {
	s.sseRevoker = revoker
}

// ValidateRegisterInput normalizes and validates registration fields, returning a 422 error map on failure.
func ValidateRegisterInput(in RegisterInput) (RegisterInput, map[string][]string) {
	fields := make(map[string][]string)

	email := strings.ToLower(strings.TrimSpace(in.Email))
	if !isValidEmail(email) {
		fields["email"] = append(fields["email"], "Must be a valid email address (max 254 characters).")
	}

	username := strings.ToLower(strings.TrimSpace(in.Username))
	if !usernameRegex.MatchString(username) {
		fields["username"] = append(fields["username"], "Must be 3-30 lowercase alphanumeric characters or underscores.")
	}

	displayName := strings.TrimSpace(in.DisplayName)
	displayRunes := utf8.RuneCountInString(displayName)
	if displayRunes < 1 || displayRunes > 60 {
		fields["displayName"] = append(fields["displayName"], "Must be between 1 and 60 characters.")
	}

	if len(in.Password) < 8 || len(in.Password) > 128 {
		fields["password"] = append(fields["password"], "Must be between 8 and 128 bytes.")
	}

	primary, selected := validateLanguageSelection(in.PrimaryLanguage, in.SelectedLanguages, fields)

	if !in.AgeConfirmed {
		fields["ageConfirmed"] = append(fields["ageConfirmed"], "You must confirm that you meet the minimum age requirement.")
	}
	if !in.TermsAccepted {
		fields["termsAccepted"] = append(fields["termsAccepted"], "You must accept the terms of service.")
	}

	if len(fields) > 0 {
		return RegisterInput{}, fields
	}

	return RegisterInput{
		Email:             email,
		Username:          username,
		DisplayName:       displayName,
		Password:          in.Password,
		PrimaryLanguage:   primary,
		SelectedLanguages: selected,
		AgeConfirmed:      in.AgeConfirmed,
		TermsAccepted:     in.TermsAccepted,
	}, nil
}

func validateLanguageSelection(primaryLanguage string, selectedLanguages []string, fields map[string][]string) (string, []string) {
	selected := make([]string, 0, len(selectedLanguages))
	seenLangs := make(map[string]struct{}, len(selectedLanguages))
	selectedValid := len(selectedLanguages) >= 1 && len(selectedLanguages) <= 5
	for _, rawCode := range selectedLanguages {
		code := strings.ToLower(strings.TrimSpace(rawCode))
		if code == "" {
			selectedValid = false
			continue
		}
		if _, dup := seenLangs[code]; dup {
			selectedValid = false
			continue
		}
		seenLangs[code] = struct{}{}
		selected = append(selected, code)
	}
	if !selectedValid {
		fields["selectedLanguages"] = append(fields["selectedLanguages"], "Must contain 1 to 5 unique language codes.")
	}

	primary := strings.ToLower(strings.TrimSpace(primaryLanguage))
	if primary == "" {
		fields["primaryLanguage"] = append(fields["primaryLanguage"], "Primary language is required.")
	} else if _, ok := seenLangs[primary]; !ok {
		fields["primaryLanguage"] = append(fields["primaryLanguage"], "Primary language must be included in selectedLanguages.")
	}

	return primary, selected
}

// Register validates input, creates the user + notification_preferences + initial refresh token, and issues a session.
func (s *Service) Register(ctx context.Context, raw RegisterInput, meta RequestMetadata) (Result, *platform.ErrorResponse) {
	clean, fields := ValidateRegisterInput(raw)
	if len(fields) > 0 {
		return Result{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if s.pool == nil || s.queries == nil {
		return Result{}, platform.ServiceUnavailable("Database unavailable.")
	}

	activeCount, err := s.queries.CountActiveLanguagesByCodes(ctx, clean.SelectedLanguages)
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("count active languages: %w", err))
	}
	if int(activeCount) != len(clean.SelectedLanguages) {
		return Result{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"selectedLanguages": {"Contains an unsupported or inactive language code."},
		})
	}

	passwordHash, err := HashPassword(clean.Password)
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("hash password: %w", err))
	}

	userID, err := uuid.NewV7()
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("generate user id: %w", err))
	}
	familyID, err := uuid.NewV7()
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("generate family id: %w", err))
	}
	tokenID, err := uuid.NewV7()
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("generate refresh token id: %w", err))
	}

	rawRefresh, refreshHash, err := GenerateRefreshToken()
	if err != nil {
		return Result{}, platform.Internal(err)
	}
	verifyTokenID, err := uuid.NewV7()
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("generate verify token id: %w", err))
	}
	rawVerifyToken, verifyHash, err := GenerateOpaqueToken()
	if err != nil {
		return Result{}, platform.Internal(err)
	}

	now := s.now()
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("begin register tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	user, err := qtx.CreateUser(ctx, db.CreateUserParams{
		ID:                userID,
		Email:             clean.Email,
		Username:          clean.Username,
		DisplayName:       clean.DisplayName,
		PasswordHash:      pgtype.Text{String: passwordHash, Valid: true},
		AgeConfirmedAt:    now,
		TermsAcceptedAt:   now,
		PrimaryLanguage:   clean.PrimaryLanguage,
		SelectedLanguages: clean.SelectedLanguages,
	})
	if err != nil {
		return Result{}, mapCreateUserError(err)
	}

	if err := qtx.CreateDefaultNotificationPreferences(ctx, user.ID); err != nil {
		return Result{}, platform.Internal(fmt.Errorf("create notification preferences: %w", err))
	}

	if _, err := qtx.CreateRefreshToken(ctx, db.CreateRefreshTokenParams{
		ID:        tokenID,
		UserID:    user.ID,
		FamilyID:  familyID,
		TokenHash: refreshHash,
		ExpiresAt: now.Add(RefreshTokenTTL),
		UserAgent: sanitizeUserAgent(meta.UserAgent),
		IpAddress: parseClientIPAddr(meta.ClientIP),
	}); err != nil {
		return Result{}, platform.Internal(fmt.Errorf("create refresh token: %w", err))
	}

	if _, err := qtx.CreateAuthToken(ctx, db.CreateAuthTokenParams{
		ID:        verifyTokenID,
		UserID:    user.ID,
		Purpose:   authPurposeEmailVerify,
		TokenHash: verifyHash,
		ExpiresAt: now.Add(emailVerifyTokenTTL),
	}); err != nil {
		return Result{}, platform.Internal(fmt.Errorf("create email verification token: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		return Result{}, platform.Internal(fmt.Errorf("commit register tx: %w", err))
	}

	accessToken, err := SignAccessToken(s.jwtSecret, user.ID, user.Role, user.TokenVersion, now)
	if err != nil {
		return Result{}, platform.Internal(err)
	}

	if s.enqueuer != nil {
		if enqErr := s.enqueuer.EnqueueVerificationEmail(ctx, user.ID, user.Email, rawVerifyToken); enqErr != nil {
			s.logger.Warn("verification_email_enqueue_failed",
				"user_id", user.ID.String(),
				"request_id", platform.RequestIDFromContext(ctx),
				"error", enqErr,
			)
		}
	}

	return Result{
		Session: SessionDTO{
			AccessToken: accessToken,
			ExpiresIn:   accessTokenExpiresInSeconds,
			User:        toPrivateUserDTO(user),
		},
		RefreshToken: rawRefresh,
	}, nil
}

// Login verifies email/password credentials (using constant-time dummy verification for unknown/Google-only users)
// and issues an access JWT + refresh cookie session.
func (s *Service) Login(ctx context.Context, in LoginInput, meta RequestMetadata) (Result, *platform.ErrorResponse) {
	if s.queries == nil {
		return Result{}, platform.ServiceUnavailable("Database unavailable.")
	}

	email := strings.ToLower(strings.TrimSpace(in.Email))
	if email == "" || in.Password == "" {
		VerifyDummyPassword(in.Password)
		return Result{}, platform.Unauthorized(platform.CodeInvalidCredentials, "Invalid email or password.")
	}

	user, err := s.queries.GetUserByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) || !user.PasswordHash.Valid || user.PasswordHash.String == "" {
		VerifyDummyPassword(in.Password)
		return Result{}, platform.Unauthorized(platform.CodeInvalidCredentials, "Invalid email or password.")
	}
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("lookup user by email: %w", err))
	}

	ok, verifyErr := VerifyPassword(in.Password, user.PasswordHash.String)
	if verifyErr != nil || !ok {
		return Result{}, platform.Unauthorized(platform.CodeInvalidCredentials, "Invalid email or password.")
	}

	if user.Status == "suspended" {
		return Result{}, platform.Forbidden(platform.CodeAccountSuspended, "This account has been suspended.")
	}

	return s.issueSessionForUser(ctx, user, meta, s.now())
}

func (s *Service) issueSessionForUser(ctx context.Context, user db.User, meta RequestMetadata, now time.Time) (Result, *platform.ErrorResponse) {
	familyID, err := uuid.NewV7()
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("generate family id: %w", err))
	}
	tokenID, err := uuid.NewV7()
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("generate refresh token id: %w", err))
	}
	rawRefresh, refreshHash, err := GenerateRefreshToken()
	if err != nil {
		return Result{}, platform.Internal(err)
	}

	if _, err := s.queries.CreateRefreshToken(ctx, db.CreateRefreshTokenParams{
		ID:        tokenID,
		UserID:    user.ID,
		FamilyID:  familyID,
		TokenHash: refreshHash,
		ExpiresAt: now.Add(RefreshTokenTTL),
		UserAgent: sanitizeUserAgent(meta.UserAgent),
		IpAddress: parseClientIPAddr(meta.ClientIP),
	}); err != nil {
		return Result{}, platform.Internal(fmt.Errorf("create refresh token: %w", err))
	}

	accessToken, err := SignAccessToken(s.jwtSecret, user.ID, user.Role, user.TokenVersion, now)
	if err != nil {
		return Result{}, platform.Internal(err)
	}

	dto, errResp := s.buildPrivateUserDTO(ctx, user)
	if errResp != nil {
		return Result{}, errResp
	}

	return Result{
		Session: SessionDTO{
			AccessToken: accessToken,
			ExpiresIn:   accessTokenExpiresInSeconds,
			User:        dto,
		},
		RefreshToken: rawRefresh,
	}, nil
}

// Refresh rotates a valid refresh token inside its family or revokes the entire family upon reuse/suspension.
// The returned boolean indicates whether the caller should clear the qafia_refresh cookie.
func (s *Service) Refresh(ctx context.Context, rawToken string, meta RequestMetadata) (Result, bool, *platform.ErrorResponse) {
	if strings.TrimSpace(rawToken) == "" {
		return Result{}, false, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
	}
	if s.pool == nil {
		return Result{}, false, platform.ServiceUnavailable("Database unavailable.")
	}

	now := s.now()
	tokenHash := HashToken(rawToken)

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return Result{}, false, platform.Internal(fmt.Errorf("begin refresh tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	tokMeta, err := qtx.GetRefreshTokenByHash(ctx, tokenHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return Result{}, true, platform.Unauthorized(platform.CodeUnauthenticated, "Invalid refresh session.")
	}
	if err != nil {
		return Result{}, false, platform.Internal(fmt.Errorf("lookup refresh token: %w", err))
	}

	user, err := qtx.GetUserByIDForShare(ctx, tokMeta.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Result{}, true, platform.Unauthorized(platform.CodeUnauthenticated, "Invalid refresh session.")
	}
	if err != nil {
		return Result{}, false, platform.Internal(fmt.Errorf("lock refresh user: %w", err))
	}

	tok, err := qtx.GetRefreshTokenByHashForUpdate(ctx, tokenHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return Result{}, true, platform.Unauthorized(platform.CodeUnauthenticated, "Invalid refresh session.")
	}
	if err != nil {
		return Result{}, false, platform.Internal(fmt.Errorf("lock refresh token: %w", err))
	}

	if tok.UsedAt != nil || tok.RevokedAt != nil {
		if revErr := qtx.RevokeRefreshTokenFamily(ctx, tok.FamilyID); revErr != nil {
			return Result{}, false, platform.Internal(fmt.Errorf("revoke refresh family: %w", revErr))
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return Result{}, false, platform.Internal(fmt.Errorf("commit refresh family revocation: %w", commitErr))
		}
		return Result{}, true, platform.Unauthorized(platform.CodeTokenReuseDetected, "Refresh token reuse detected. Session revoked.")
	}

	if !tok.ExpiresAt.After(now) {
		return Result{}, true, platform.Unauthorized(platform.CodeUnauthenticated, "Refresh token has expired.")
	}

	if user.Status == "suspended" {
		if revErr := qtx.RevokeRefreshTokenFamily(ctx, tok.FamilyID); revErr != nil {
			return Result{}, false, platform.Internal(fmt.Errorf("revoke suspended user family: %w", revErr))
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return Result{}, false, platform.Internal(fmt.Errorf("commit suspended family revocation: %w", commitErr))
		}
		return Result{}, true, platform.Forbidden(platform.CodeAccountSuspended, "This account has been suspended.")
	}

	if err := qtx.MarkRefreshTokenUsed(ctx, tok.ID); err != nil {
		return Result{}, false, platform.Internal(fmt.Errorf("mark refresh token used: %w", err))
	}

	newTokenID, err := uuid.NewV7()
	if err != nil {
		return Result{}, false, platform.Internal(fmt.Errorf("generate rotated token id: %w", err))
	}
	newRawRefresh, newRefreshHash, err := GenerateRefreshToken()
	if err != nil {
		return Result{}, false, platform.Internal(err)
	}

	if _, err := qtx.CreateRefreshToken(ctx, db.CreateRefreshTokenParams{
		ID:        newTokenID,
		UserID:    user.ID,
		FamilyID:  tok.FamilyID,
		TokenHash: newRefreshHash,
		ExpiresAt: now.Add(RefreshTokenTTL),
		UserAgent: sanitizeUserAgent(meta.UserAgent),
		IpAddress: parseClientIPAddr(meta.ClientIP),
	}); err != nil {
		return Result{}, false, platform.Internal(fmt.Errorf("insert rotated refresh token: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		return Result{}, false, platform.Internal(fmt.Errorf("commit refresh rotation: %w", err))
	}

	accessToken, err := SignAccessToken(s.jwtSecret, user.ID, user.Role, user.TokenVersion, now)
	if err != nil {
		return Result{}, false, platform.Internal(err)
	}

	dto, errResp := s.buildPrivateUserDTO(ctx, user)
	if errResp != nil {
		return Result{}, false, errResp
	}

	return Result{
		Session: SessionDTO{
			AccessToken: accessToken,
			ExpiresIn:   accessTokenExpiresInSeconds,
			User:        dto,
		},
		RefreshToken: newRawRefresh,
	}, false, nil
}

// Logout revokes the token family associated with rawToken (if present and known).
func (s *Service) Logout(ctx context.Context, rawToken string) *platform.ErrorResponse {
	if strings.TrimSpace(rawToken) == "" || s.pool == nil {
		return nil
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return platform.Internal(fmt.Errorf("begin logout tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	tok, err := qtx.GetRefreshTokenByHashForUpdate(ctx, HashToken(rawToken))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return platform.Internal(fmt.Errorf("lock logout refresh token: %w", err))
	}
	if err := qtx.RevokeRefreshTokenFamily(ctx, tok.FamilyID); err != nil {
		return platform.Internal(fmt.Errorf("revoke logout refresh family: %w", err))
	}
	if err := tx.Commit(ctx); err != nil {
		return platform.Internal(fmt.Errorf("commit logout tx: %w", err))
	}
	return nil
}

// AuthenticateAccessToken validates an HS256 JWT and verifies active status and token_version against Postgres.
func (s *Service) AuthenticateAccessToken(ctx context.Context, bearerToken string) (Principal, *platform.ErrorResponse) {
	parsed, err := ParseAccessToken(s.jwtSecret, bearerToken, s.now())
	if err != nil {
		return Principal{}, platform.Unauthorized(platform.CodeUnauthenticated, "Invalid or expired access token.")
	}
	if s.queries == nil {
		return Principal{}, platform.ServiceUnavailable("Database unavailable.")
	}

	user, err := s.queries.GetUserByID(ctx, parsed.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, platform.Unauthorized(platform.CodeUnauthenticated, "Invalid or expired access token.")
	}
	if err != nil {
		return Principal{}, platform.Internal(fmt.Errorf("lookup authenticated user: %w", err))
	}
	if user.Status == "suspended" {
		return Principal{}, platform.Forbidden(platform.CodeAccountSuspended, "This account has been suspended.")
	}
	if user.TokenVersion != parsed.TokenVersion {
		return Principal{}, platform.Unauthorized(platform.CodeUnauthenticated, "Access token has been invalidated.")
	}

	return Principal{
		UserID:            user.ID,
		Role:              user.Role,
		EmailVerified:     user.EmailVerified,
		TokenVersion:      user.TokenVersion,
		PrimaryLanguage:   user.PrimaryLanguage,
		SelectedLanguages: slices.Clone(user.SelectedLanguages),
	}, nil
}

// Me returns the PrivateUserDTO for the authenticated user ID.
func (s *Service) Me(ctx context.Context, userID uuid.UUID) (PrivateUserDTO, *platform.ErrorResponse) {
	if s.queries == nil {
		return PrivateUserDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}
	user, err := s.queries.GetUserByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PrivateUserDTO{}, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
	}
	if err != nil {
		return PrivateUserDTO{}, platform.Internal(fmt.Errorf("get current user: %w", err))
	}
	if user.Status == "suspended" {
		return PrivateUserDTO{}, platform.Forbidden(platform.CodeAccountSuspended, "This account has been suspended.")
	}
	return s.buildPrivateUserDTO(ctx, user)
}

// VerifyEmail atomically consumes a 24h email verification token and marks the user email_verified=true.
func (s *Service) VerifyEmail(ctx context.Context, rawToken string) (VerifyEmailDTO, *platform.ErrorResponse) {
	trimmed := strings.TrimSpace(rawToken)
	if trimmed == "" {
		return VerifyEmailDTO{}, platform.BadRequest("Verification token is invalid or has expired.")
	}
	if s.pool == nil {
		return VerifyEmailDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	now := s.now()
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return VerifyEmailDTO{}, platform.Internal(fmt.Errorf("begin verify email tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	tok, err := qtx.GetAuthTokenByHashForUpdate(ctx, HashToken(trimmed))
	if errors.Is(err, pgx.ErrNoRows) || tok.Purpose != authPurposeEmailVerify || tok.ConsumedAt != nil || !tok.ExpiresAt.After(now) {
		return VerifyEmailDTO{}, platform.BadRequest("Verification token is invalid or has expired.")
	}
	if err != nil {
		return VerifyEmailDTO{}, platform.Internal(fmt.Errorf("lock verification token: %w", err))
	}

	if err := qtx.ConsumeActiveAuthTokensByUserPurpose(ctx, db.ConsumeActiveAuthTokensByUserPurposeParams{
		UserID:     tok.UserID,
		Purpose:    authPurposeEmailVerify,
		ConsumedAt: &now,
	}); err != nil {
		return VerifyEmailDTO{}, platform.Internal(fmt.Errorf("consume verification tokens: %w", err))
	}

	if err := qtx.MarkUserEmailVerified(ctx, tok.UserID); err != nil {
		return VerifyEmailDTO{}, platform.Internal(fmt.Errorf("mark user email verified: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		return VerifyEmailDTO{}, platform.Internal(fmt.Errorf("commit verify email tx: %w", err))
	}

	return VerifyEmailDTO{Verified: true}, nil
}

// ResendVerification invalidates prior active verification tokens, issues a fresh 24h token, and enqueues delivery.
func (s *Service) ResendVerification(ctx context.Context, userID uuid.UUID) (ResendVerificationDTO, *platform.ErrorResponse) {
	if s.pool == nil || s.queries == nil {
		return ResendVerificationDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	user, err := s.queries.GetUserByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ResendVerificationDTO{}, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
	}
	if err != nil {
		return ResendVerificationDTO{}, platform.Internal(fmt.Errorf("lookup user for resend verification: %w", err))
	}
	if user.Status == "suspended" {
		return ResendVerificationDTO{}, platform.Forbidden(platform.CodeAccountSuspended, "This account has been suspended.")
	}
	if user.EmailVerified {
		return ResendVerificationDTO{Sent: false, AlreadyVerified: true}, nil
	}
	if s.enqueuer == nil {
		return ResendVerificationDTO{}, platform.ServiceUnavailable("Email delivery service unavailable.")
	}

	tokenID, err := uuid.NewV7()
	if err != nil {
		return ResendVerificationDTO{}, platform.Internal(fmt.Errorf("generate verification token id: %w", err))
	}
	rawToken, tokenHash, err := GenerateOpaqueToken()
	if err != nil {
		return ResendVerificationDTO{}, platform.Internal(err)
	}

	now := s.now()
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return ResendVerificationDTO{}, platform.Internal(fmt.Errorf("begin resend verification tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	if err := qtx.ConsumeActiveAuthTokensByUserPurpose(ctx, db.ConsumeActiveAuthTokensByUserPurposeParams{
		UserID:     user.ID,
		Purpose:    authPurposeEmailVerify,
		ConsumedAt: &now,
	}); err != nil {
		return ResendVerificationDTO{}, platform.Internal(fmt.Errorf("invalidate prior verification tokens: %w", err))
	}

	if _, err := qtx.CreateAuthToken(ctx, db.CreateAuthTokenParams{
		ID:        tokenID,
		UserID:    user.ID,
		Purpose:   authPurposeEmailVerify,
		TokenHash: tokenHash,
		ExpiresAt: now.Add(emailVerifyTokenTTL),
	}); err != nil {
		return ResendVerificationDTO{}, platform.Internal(fmt.Errorf("create verification token: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		return ResendVerificationDTO{}, platform.Internal(fmt.Errorf("commit resend verification tx: %w", err))
	}

	if enqErr := s.enqueuer.EnqueueVerificationEmail(ctx, user.ID, user.Email, rawToken); enqErr != nil {
		s.logger.Warn("resend_verification_enqueue_failed",
			"user_id", user.ID.String(),
			"request_id", platform.RequestIDFromContext(ctx),
			"error", enqErr,
		)
		return ResendVerificationDTO{}, platform.ServiceUnavailable("Email delivery service unavailable.")
	}

	return ResendVerificationDTO{Sent: true, AlreadyVerified: false}, nil
}

// ForgotPassword issues a 30-minute password reset email for active accounts without leaking account existence.
func (s *Service) ForgotPassword(ctx context.Context, rawEmail string) (MessageDTO, *platform.ErrorResponse) {
	const genericMsg = "If an account exists for that email, a password reset link has been sent."

	email := strings.ToLower(strings.TrimSpace(rawEmail))
	if !isValidEmail(email) {
		return MessageDTO{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"email": {"Must be a valid email address (max 254 characters)."},
		})
	}
	if s.pool == nil || s.queries == nil {
		return MessageDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	user, err := s.queries.GetUserByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return MessageDTO{Message: genericMsg}, nil
	}
	if err != nil {
		return MessageDTO{}, platform.Internal(fmt.Errorf("lookup user for forgot password: %w", err))
	}
	if user.Status != "active" {
		return MessageDTO{Message: genericMsg}, nil
	}

	tokenID, err := uuid.NewV7()
	if err != nil {
		return MessageDTO{}, platform.Internal(fmt.Errorf("generate reset token id: %w", err))
	}
	rawToken, tokenHash, err := GenerateOpaqueToken()
	if err != nil {
		return MessageDTO{}, platform.Internal(err)
	}

	now := s.now()
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return MessageDTO{}, platform.Internal(fmt.Errorf("begin forgot password tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	if err := qtx.ConsumeActiveAuthTokensByUserPurpose(ctx, db.ConsumeActiveAuthTokensByUserPurposeParams{
		UserID:     user.ID,
		Purpose:    authPurposePasswordReset,
		ConsumedAt: &now,
	}); err != nil {
		return MessageDTO{}, platform.Internal(fmt.Errorf("invalidate prior reset tokens: %w", err))
	}

	if _, err := qtx.CreateAuthToken(ctx, db.CreateAuthTokenParams{
		ID:        tokenID,
		UserID:    user.ID,
		Purpose:   authPurposePasswordReset,
		TokenHash: tokenHash,
		ExpiresAt: now.Add(passwordResetTokenTTL),
	}); err != nil {
		return MessageDTO{}, platform.Internal(fmt.Errorf("create password reset token: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		return MessageDTO{}, platform.Internal(fmt.Errorf("commit forgot password tx: %w", err))
	}

	if s.enqueuer != nil {
		if enqErr := s.enqueuer.EnqueuePasswordResetEmail(ctx, user.ID, user.Email, rawToken); enqErr != nil {
			s.logger.Warn("password_reset_enqueue_failed",
				"user_id", user.ID.String(),
				"request_id", platform.RequestIDFromContext(ctx),
				"error", enqErr,
			)
		}
	}

	return MessageDTO{Message: genericMsg}, nil
}

// ResetPassword consumes a 30m reset token, sets a new Argon2id password, bumps token_version, and revokes all sessions.
func (s *Service) ResetPassword(ctx context.Context, rawToken, newPassword string) (ResetPasswordDTO, *platform.ErrorResponse) {
	trimmedToken := strings.TrimSpace(rawToken)
	if trimmedToken == "" {
		return ResetPasswordDTO{}, platform.BadRequest("Password reset token is invalid or has expired.")
	}
	if len(newPassword) < 8 || len(newPassword) > 128 {
		return ResetPasswordDTO{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"newPassword": {"Must be between 8 and 128 bytes."},
		})
	}
	if s.pool == nil {
		return ResetPasswordDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	passwordHash, err := HashPassword(newPassword)
	if err != nil {
		return ResetPasswordDTO{}, platform.Internal(fmt.Errorf("hash reset password: %w", err))
	}

	now := s.now()
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return ResetPasswordDTO{}, platform.Internal(fmt.Errorf("begin reset password tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	tok, err := qtx.GetAuthTokenByHashForUpdate(ctx, HashToken(trimmedToken))
	if errors.Is(err, pgx.ErrNoRows) || tok.Purpose != authPurposePasswordReset || tok.ConsumedAt != nil || !tok.ExpiresAt.After(now) {
		return ResetPasswordDTO{}, platform.BadRequest("Password reset token is invalid or has expired.")
	}
	if err != nil {
		return ResetPasswordDTO{}, platform.Internal(fmt.Errorf("lock reset token: %w", err))
	}

	user, err := qtx.GetUserByID(ctx, tok.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ResetPasswordDTO{}, platform.BadRequest("Password reset token is invalid or has expired.")
	}
	if err != nil {
		return ResetPasswordDTO{}, platform.Internal(fmt.Errorf("lookup reset password user: %w", err))
	}
	if user.Status == "suspended" {
		return ResetPasswordDTO{}, platform.Forbidden(platform.CodeAccountSuspended, "This account has been suspended.")
	}

	if err := qtx.ConsumeActiveAuthTokensByUserPurpose(ctx, db.ConsumeActiveAuthTokensByUserPurposeParams{
		UserID:     user.ID,
		Purpose:    authPurposePasswordReset,
		ConsumedAt: &now,
	}); err != nil {
		return ResetPasswordDTO{}, platform.Internal(fmt.Errorf("consume reset tokens: %w", err))
	}

	if _, err := qtx.UpdateUserPasswordAndBumpTokenVersion(ctx, db.UpdateUserPasswordAndBumpTokenVersionParams{
		ID:           user.ID,
		PasswordHash: pgtype.Text{String: passwordHash, Valid: true},
	}); err != nil {
		return ResetPasswordDTO{}, platform.Internal(fmt.Errorf("update password: %w", err))
	}

	if err := qtx.RevokeAllUserRefreshTokens(ctx, db.RevokeAllUserRefreshTokensParams{
		UserID:    user.ID,
		RevokedAt: &now,
	}); err != nil {
		return ResetPasswordDTO{}, platform.Internal(fmt.Errorf("revoke all refresh tokens: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		return ResetPasswordDTO{}, platform.Internal(fmt.Errorf("commit reset password tx: %w", err))
	}

	return ResetPasswordDTO{Reset: true}, nil
}

// ChangePassword verifies currentPassword, updates Argon2id hash, bumps token_version,
// revokes other refresh families (preserving caller's valid refresh family if present), and returns a fresh SessionDTO.
func (s *Service) ChangePassword(
	ctx context.Context,
	userID uuid.UUID,
	currentPassword, newPassword, rawRefreshCookie string,
) (SessionDTO, *platform.ErrorResponse) {
	if len(newPassword) < 8 || len(newPassword) > 128 {
		return SessionDTO{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"newPassword": {"Must be between 8 and 128 bytes."},
		})
	}
	if s.pool == nil || s.queries == nil {
		return SessionDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	user, err := s.queries.GetUserByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return SessionDTO{}, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
	}
	if err != nil {
		return SessionDTO{}, platform.Internal(fmt.Errorf("lookup user for change password: %w", err))
	}
	if user.Status == "suspended" {
		return SessionDTO{}, platform.Forbidden(platform.CodeAccountSuspended, "This account has been suspended.")
	}

	if currentPassword == "" || !user.PasswordHash.Valid || user.PasswordHash.String == "" {
		VerifyDummyPassword(currentPassword)
		return SessionDTO{}, platform.Unauthorized(platform.CodeInvalidCredentials, "Current password is incorrect.")
	}

	ok, verifyErr := VerifyPassword(currentPassword, user.PasswordHash.String)
	if verifyErr != nil || !ok {
		return SessionDTO{}, platform.Unauthorized(platform.CodeInvalidCredentials, "Current password is incorrect.")
	}

	newHash, err := HashPassword(newPassword)
	if err != nil {
		return SessionDTO{}, platform.Internal(fmt.Errorf("hash new password: %w", err))
	}

	now := s.now()
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return SessionDTO{}, platform.Internal(fmt.Errorf("begin change password tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	updatedUser, err := qtx.UpdateUserPasswordAndBumpTokenVersion(ctx, db.UpdateUserPasswordAndBumpTokenVersionParams{
		ID:           user.ID,
		PasswordHash: pgtype.Text{String: newHash, Valid: true},
	})
	if err != nil {
		return SessionDTO{}, platform.Internal(fmt.Errorf("update user password: %w", err))
	}

	var keepFamilyID *uuid.UUID
	if strings.TrimSpace(rawRefreshCookie) != "" {
		rt, rtErr := qtx.GetRefreshTokenByHash(ctx, HashToken(rawRefreshCookie))
		if rtErr == nil && rt.UserID == user.ID && rt.RevokedAt == nil && rt.UsedAt == nil && rt.ExpiresAt.After(now) {
			keepFamilyID = &rt.FamilyID
		} else if rtErr != nil && !errors.Is(rtErr, pgx.ErrNoRows) {
			return SessionDTO{}, platform.Internal(fmt.Errorf("lookup caller refresh token: %w", rtErr))
		}
	}

	if keepFamilyID != nil {
		if err := qtx.RevokeOtherUserRefreshTokens(ctx, db.RevokeOtherUserRefreshTokensParams{
			UserID:    user.ID,
			FamilyID:  *keepFamilyID,
			RevokedAt: &now,
		}); err != nil {
			return SessionDTO{}, platform.Internal(fmt.Errorf("revoke other refresh tokens: %w", err))
		}
	} else {
		if err := qtx.RevokeAllUserRefreshTokens(ctx, db.RevokeAllUserRefreshTokensParams{
			UserID:    user.ID,
			RevokedAt: &now,
		}); err != nil {
			return SessionDTO{}, platform.Internal(fmt.Errorf("revoke all refresh tokens: %w", err))
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return SessionDTO{}, platform.Internal(fmt.Errorf("commit change password tx: %w", err))
	}

	accessToken, err := SignAccessToken(s.jwtSecret, updatedUser.ID, updatedUser.Role, updatedUser.TokenVersion, now)
	if err != nil {
		return SessionDTO{}, platform.Internal(err)
	}

	dto, errResp := s.buildPrivateUserDTO(ctx, updatedUser)
	if errResp != nil {
		return SessionDTO{}, errResp
	}

	return SessionDTO{
		AccessToken: accessToken,
		ExpiresIn:   accessTokenExpiresInSeconds,
		User:        dto,
	}, nil
}

// GoogleAuth verifies a Google OIDC ID token and resolves sign-in, dual-verified E1 linking, or 1-step onboarding signup.
func (s *Service) GoogleAuth(ctx context.Context, in GoogleAuthInput, meta RequestMetadata) (Result, *platform.ErrorResponse) {
	if s.googleClientID == "" || s.googleVerifier == nil {
		return Result{}, platform.ServiceUnavailable("Google Sign-In is not configured.")
	}
	if s.pool == nil || s.queries == nil {
		return Result{}, platform.ServiceUnavailable("Database unavailable.")
	}

	claims, err := s.googleVerifier.VerifyIDToken(ctx, in.IDToken, s.googleClientID)
	if err != nil || strings.TrimSpace(claims.Subject) == "" || !isValidEmail(strings.ToLower(strings.TrimSpace(claims.Email))) {
		return Result{}, platform.Unauthorized(platform.CodeUnauthenticated, "Invalid or expired Google ID token.")
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	subParam := pgtype.Text{String: claims.Subject, Valid: true}
	now := s.now()

	// 1. Existing user linked via google_sub.
	user, err := s.queries.GetUserByGoogleSub(ctx, subParam)
	if err == nil {
		if user.Status == "suspended" {
			return Result{}, platform.Forbidden(platform.CodeAccountSuspended, "This account has been suspended.")
		}
		return s.issueSessionForUser(ctx, user, meta, now)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Result{}, platform.Internal(fmt.Errorf("lookup user by google_sub: %w", err))
	}

	// 2. Existing user matching lower(email): dual-verified E1 auto-linking rule.
	user, err = s.queries.GetUserByEmail(ctx, email)
	if err == nil {
		if !claims.EmailVerified || !user.EmailVerified {
			return Result{}, platform.Conflict(platform.CodeEmailExistsUnverified, "An account with this email already exists. Verify your email and sign in with your password to link Google.")
		}
		if user.Status == "suspended" {
			return Result{}, platform.Forbidden(platform.CodeAccountSuspended, "This account has been suspended.")
		}
		if user.GoogleSub.Valid && user.GoogleSub.String != "" {
			return Result{}, platform.Conflict("CONFLICT", "This account is already linked to a different Google account.")
		}
		linked, linkErr := s.queries.LinkUserGoogleSub(ctx, db.LinkUserGoogleSubParams{
			ID:        user.ID,
			GoogleSub: subParam,
		})
		if errors.Is(linkErr, pgx.ErrNoRows) {
			return Result{}, platform.Conflict("CONFLICT", "This account is already linked to a different Google account.")
		}
		if linkErr != nil {
			var pgErr *pgconn.PgError
			if errors.As(linkErr, &pgErr) && pgErr.Code == "23505" {
				return Result{}, platform.Conflict("CONFLICT", "This Google account is already linked to another account.")
			}
			return Result{}, platform.Internal(fmt.Errorf("link google_sub: %w", linkErr))
		}
		return s.issueSessionForUser(ctx, linked, meta, now)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Result{}, platform.Internal(fmt.Errorf("lookup user by email for google auth: %w", err))
	}

	// 3. First-time Google signup.
	if !claims.EmailVerified {
		return Result{}, platform.Forbidden(platform.CodeEmailNotVerified, "Google account email must be verified.")
	}

	if strings.TrimSpace(in.Username) == "" ||
		!in.AgeConfirmed ||
		!in.TermsAccepted ||
		strings.TrimSpace(in.PrimaryLanguage) == "" ||
		len(in.SelectedLanguages) == 0 {
		return Result{}, platform.OnboardingRequired("Complete onboarding details to finish creating your account.")
	}

	fields := make(map[string][]string)
	username := strings.ToLower(strings.TrimSpace(in.Username))
	if !usernameRegex.MatchString(username) {
		fields["username"] = append(fields["username"], "Must be 3-30 lowercase alphanumeric characters or underscores.")
	}
	primary, selected := validateLanguageSelection(in.PrimaryLanguage, in.SelectedLanguages, fields)
	if len(fields) > 0 {
		return Result{}, platform.ValidationError("One or more fields are invalid.", fields)
	}

	activeCount, err := s.queries.CountActiveLanguagesByCodes(ctx, selected)
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("count active languages for google signup: %w", err))
	}
	if int(activeCount) != len(selected) {
		return Result{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"selectedLanguages": {"Contains an unsupported or inactive language code."},
		})
	}

	displayName := clampDisplayName(in.DisplayName, "")
	if displayName == "" {
		displayName = clampDisplayName(claims.Name, username)
	}

	userID, err := uuid.NewV7()
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("generate google user id: %w", err))
	}
	familyID, err := uuid.NewV7()
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("generate family id: %w", err))
	}
	tokenID, err := uuid.NewV7()
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("generate refresh token id: %w", err))
	}
	rawRefresh, refreshHash, err := GenerateRefreshToken()
	if err != nil {
		return Result{}, platform.Internal(err)
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return Result{}, platform.Internal(fmt.Errorf("begin google signup tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	created, err := qtx.CreateGoogleUser(ctx, db.CreateGoogleUserParams{
		ID:                userID,
		Email:             email,
		Username:          username,
		DisplayName:       displayName,
		GoogleSub:         subParam,
		AgeConfirmedAt:    now,
		TermsAcceptedAt:   now,
		PrimaryLanguage:   primary,
		SelectedLanguages: selected,
	})
	if err != nil {
		return Result{}, mapCreateUserError(err)
	}

	if err := qtx.CreateDefaultNotificationPreferences(ctx, created.ID); err != nil {
		return Result{}, platform.Internal(fmt.Errorf("create notification preferences: %w", err))
	}

	if _, err := qtx.CreateRefreshToken(ctx, db.CreateRefreshTokenParams{
		ID:        tokenID,
		UserID:    created.ID,
		FamilyID:  familyID,
		TokenHash: refreshHash,
		ExpiresAt: now.Add(RefreshTokenTTL),
		UserAgent: sanitizeUserAgent(meta.UserAgent),
		IpAddress: parseClientIPAddr(meta.ClientIP),
	}); err != nil {
		return Result{}, platform.Internal(fmt.Errorf("create refresh token: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		return Result{}, platform.Internal(fmt.Errorf("commit google signup tx: %w", err))
	}

	accessToken, err := SignAccessToken(s.jwtSecret, created.ID, created.Role, created.TokenVersion, now)
	if err != nil {
		return Result{}, platform.Internal(err)
	}

	return Result{
		Session: SessionDTO{
			AccessToken: accessToken,
			ExpiresIn:   accessTokenExpiresInSeconds,
			User:        toPrivateUserDTO(created),
		},
		RefreshToken: rawRefresh,
	}, nil
}

// DeleteMe performs step-up verified hybrid account deletion, atomically reconciling social counters
// and comment threads, deleting owned rows, and enqueuing S3 media cleanup post-commit.
func (s *Service) DeleteMe(ctx context.Context, userID uuid.UUID, in DeleteMeInput) *platform.ErrorResponse {
	if s.pool == nil || s.queries == nil {
		return platform.ServiceUnavailable("Database unavailable.")
	}

	user, err := s.queries.GetUserByID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
	}
	if err != nil {
		return platform.Internal(fmt.Errorf("lookup user for delete: %w", err))
	}
	if user.Status == "suspended" {
		return platform.Forbidden(platform.CodeAccountSuspended, "This account has been suspended.")
	}

	now := s.now()
	if errResp := s.verifyStepUpForDelete(ctx, user, in, now); errResp != nil {
		return errResp
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return platform.Internal(fmt.Errorf("begin delete account tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	// Maintain poems -> users -> collections lock order.
	if _, err := qtx.LockUserPoemsForUpdate(ctx, user.ID); err != nil {
		return platform.Internal(fmt.Errorf("lock user poems for delete: %w", err))
	}
	if err := qtx.DecrementPoemLikesCountForDeletedUser(ctx, user.ID); err != nil {
		return platform.Internal(fmt.Errorf("decrement poem likes count: %w", err))
	}
	if err := qtx.DecrementPoemRepostsCountForDeletedUser(ctx, user.ID); err != nil {
		return platform.Internal(fmt.Errorf("decrement poem reposts count: %w", err))
	}
	if err := qtx.DecrementCommentLikesCountForDeletedUser(ctx, user.ID); err != nil {
		return platform.Internal(fmt.Errorf("decrement comment likes count: %w", err))
	}

	nullAuthorID := uuid.NullUUID{UUID: user.ID, Valid: true}
	if err := qtx.DeleteUserRepliesOnOtherPoemsAndUpdateCounts(ctx, nullAuthorID); err != nil {
		return platform.Internal(fmt.Errorf("delete user replies on other poems: %w", err))
	}
	if err := qtx.AnonymizeUserParentCommentsOnOtherPoems(ctx, nullAuthorID); err != nil {
		return platform.Internal(fmt.Errorf("anonymize parent comments on other poems: %w", err))
	}
	if err := qtx.DeleteUserLeafCommentsOnOtherPoemsAndUpdateCounts(ctx, nullAuthorID); err != nil {
		return platform.Internal(fmt.Errorf("delete leaf comments on other poems: %w", err))
	}

	lockedUser, err := qtx.GetUserByIDForUpdate(ctx, user.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
	}
	if err != nil {
		return platform.Internal(fmt.Errorf("lock user for delete: %w", err))
	}

	storageKeys, err := qtx.ListUserMediaStorageKeys(ctx, lockedUser.ID)
	if err != nil {
		return platform.Internal(fmt.Errorf("list user media storage keys: %w", err))
	}

	if err := qtx.DecrementFollowersCountForDeletedUser(ctx, lockedUser.ID); err != nil {
		return platform.Internal(fmt.Errorf("decrement followers count: %w", err))
	}
	if err := qtx.DecrementFollowingCountForDeletedUser(ctx, lockedUser.ID); err != nil {
		return platform.Internal(fmt.Errorf("decrement following count: %w", err))
	}
	if err := qtx.DecrementCollectionsPoemsCountForDeletedUser(ctx, lockedUser.ID); err != nil {
		return platform.Internal(fmt.Errorf("decrement collections poems count: %w", err))
	}

	if err := qtx.DeleteUserByID(ctx, lockedUser.ID); err != nil {
		return platform.Internal(fmt.Errorf("delete user row: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		return platform.Internal(fmt.Errorf("commit delete account tx: %w", err))
	}

	if s.sseRevoker != nil {
		if revErr := s.sseRevoker(ctx, lockedUser.ID); revErr != nil {
			s.logger.Warn("delete_me_sse_revoke_failed",
				"user_id", lockedUser.ID.String(),
				"request_id", platform.RequestIDFromContext(ctx),
				"error", revErr,
			)
		}
	}

	if len(storageKeys) > 0 && s.enqueuer != nil {
		for start := 0; start < len(storageKeys); start += mediaDeleteEnqueueBatchSize {
			end := min(start+mediaDeleteEnqueueBatchSize, len(storageKeys))
			chunk := storageKeys[start:end]
			if enqErr := s.enqueuer.EnqueueMediaDeleteKeys(ctx, chunk); enqErr != nil {
				s.logger.Warn("delete_me_media_cleanup_enqueue_failed",
					"user_id", lockedUser.ID.String(),
					"batch_start", start,
					"key_count", len(chunk),
					"request_id", platform.RequestIDFromContext(ctx),
					"error", enqErr,
				)
			}
		}
	}

	return nil
}

func (s *Service) verifyStepUpForDelete(ctx context.Context, user db.User, in DeleteMeInput, now time.Time) *platform.ErrorResponse {
	if in.Password != "" {
		if user.PasswordHash.Valid && user.PasswordHash.String != "" {
			ok, err := VerifyPassword(in.Password, user.PasswordHash.String)
			if err == nil && ok {
				return nil
			}
			return platform.Unauthorized(platform.CodeInvalidCredentials, "Invalid credentials for account deletion.")
		}
		VerifyDummyPassword(in.Password)
		return platform.Unauthorized(platform.CodeInvalidCredentials, "Invalid credentials for account deletion.")
	}

	if strings.TrimSpace(in.GoogleIDToken) != "" && user.GoogleSub.Valid && user.GoogleSub.String != "" {
		if s.googleClientID == "" || s.googleVerifier == nil {
			return platform.ServiceUnavailable("Google Sign-In is not configured.")
		}
		claims, err := s.googleVerifier.VerifyIDToken(ctx, in.GoogleIDToken, s.googleClientID)
		if err != nil || claims.Subject != user.GoogleSub.String || claims.IssuedAt.IsZero() {
			return platform.Unauthorized(platform.CodeInvalidCredentials, "Invalid credentials for account deletion.")
		}
		if claims.IssuedAt.Before(now.Add(-googleDeleteMaxTokenAge)) || claims.IssuedAt.After(now.Add(googleDeleteMaxClockSkew)) {
			return platform.Unauthorized(platform.CodeInvalidCredentials, "Google authentication is too old; please re-authenticate and try again.")
		}
		return nil
	}

	return platform.Unauthorized(platform.CodeInvalidCredentials, "Step-up verification is required to delete your account.")
}

func clampDisplayName(raw, fallback string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback
	}
	runes := []rune(trimmed)
	if len(runes) > 60 {
		trimmed = strings.TrimSpace(string(runes[:60]))
	}
	if trimmed == "" {
		return fallback
	}
	return trimmed
}

func mapCreateUserError(err error) *platform.ErrorResponse {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "idx_users_username_unique":
			return platform.Conflict(platform.CodeUsernameTaken, "This username is already taken.")
		case "idx_users_email_unique":
			return platform.Conflict(platform.CodeRegistrationConflict, "Unable to complete registration with the provided details.")
		}
	}
	return platform.Internal(fmt.Errorf("create user: %w", err))
}

func isValidEmail(email string) bool {
	if email == "" || len(email) > 254 {
		return false
	}
	if strings.ContainsAny(email, " \t\r\n<>") {
		return false
	}
	addr, err := mail.ParseAddress(email)
	if err != nil {
		return false
	}
	return addr.Name == "" && addr.Address == email
}

func parseClientIPAddr(clientIP string) *netip.Addr {
	trimmed := strings.TrimSpace(clientIP)
	if trimmed == "" || trimmed == "unknown" {
		return nil
	}
	addr, err := netip.ParseAddr(trimmed)
	if err != nil {
		return nil
	}
	return &addr
}

func sanitizeUserAgent(ua string) string {
	trimmed := strings.TrimSpace(ua)
	if len(trimmed) > 512 {
		return trimmed[:512]
	}
	return trimmed
}

// BuildMediaURL joins an S3 public base URL and storage key into a public asset URL.
func BuildMediaURL(baseURL, storageKey string) string {
	trimmedKey := strings.TrimLeft(strings.TrimSpace(storageKey), "/")
	if trimmedKey == "" {
		return ""
	}
	trimmedBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmedBase == "" {
		return "/" + trimmedKey
	}
	return trimmedBase + "/" + trimmedKey
}

// ToPrivateUserDTO maps a db.User and optional resolved avatar/cover URLs into PrivateUserDTO.
func ToPrivateUserDTO(u db.User, avatarURL, coverURL *string) PrivateUserDTO {
	influences := slices.Clone(u.Influences)
	if influences == nil {
		influences = []string{}
	}
	selectedLangs := slices.Clone(u.SelectedLanguages)
	if selectedLangs == nil {
		selectedLangs = []string{}
	}
	return PrivateUserDTO{
		ID:                u.ID,
		Username:          u.Username,
		DisplayName:       u.DisplayName,
		Email:             u.Email,
		EmailVerified:     u.EmailVerified,
		Role:              u.Role,
		Bio:               u.Bio,
		Location:          u.Location,
		Influences:        influences,
		AvatarURL:         avatarURL,
		CoverURL:          coverURL,
		Theme:             u.Theme,
		InterfaceLanguage: u.InterfaceLanguage,
		PrimaryLanguage:   u.PrimaryLanguage,
		SelectedLanguages: selectedLangs,
		FollowersCount:    u.FollowersCount,
		FollowingCount:    u.FollowingCount,
		PoemsCount:        u.PoemsCount,
		CreatedAt:         u.CreatedAt,
	}
}

func toPrivateUserDTO(u db.User) PrivateUserDTO {
	return ToPrivateUserDTO(u, nil, nil)
}

func (s *Service) buildPrivateUserDTO(ctx context.Context, u db.User) (PrivateUserDTO, *platform.ErrorResponse) {
	return BuildPrivateUserDTO(ctx, s.queries, s.s3PublicBaseURL, u)
}

// BuildPrivateUserDTO maps a db.User to PrivateUserDTO and resolves active avatar/cover URLs if present.
func BuildPrivateUserDTO(ctx context.Context, queries db.Querier, s3PublicBaseURL string, u db.User) (PrivateUserDTO, *platform.ErrorResponse) {
	if (!u.AvatarMediaID.Valid && !u.CoverMediaID.Valid) || queries == nil {
		return toPrivateUserDTO(u), nil
	}

	ids := make([]uuid.UUID, 0, 2)
	if u.AvatarMediaID.Valid {
		ids = append(ids, u.AvatarMediaID.UUID)
	}
	if u.CoverMediaID.Valid && (!u.AvatarMediaID.Valid || u.CoverMediaID.UUID != u.AvatarMediaID.UUID) {
		ids = append(ids, u.CoverMediaID.UUID)
	}

	rows, err := queries.ListActiveMediaStorageKeysByIDs(ctx, ids)
	if err != nil {
		return PrivateUserDTO{}, platform.Internal(fmt.Errorf("resolve user media urls: %w", err))
	}

	keysByID := make(map[uuid.UUID]string, len(rows))
	for _, row := range rows {
		keysByID[row.ID] = row.StorageKey
	}

	var avatarURL, coverURL *string
	if u.AvatarMediaID.Valid {
		if key, ok := keysByID[u.AvatarMediaID.UUID]; ok && key != "" {
			resolved := BuildMediaURL(s3PublicBaseURL, key)
			avatarURL = &resolved
		}
	}
	if u.CoverMediaID.Valid {
		if key, ok := keysByID[u.CoverMediaID.UUID]; ok && key != "" {
			resolved := BuildMediaURL(s3PublicBaseURL, key)
			coverURL = &resolved
		}
	}

	return ToPrivateUserDTO(u, avatarURL, coverURL), nil
}
