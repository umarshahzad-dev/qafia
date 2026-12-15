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
)

var usernameRegex = regexp.MustCompile(`^[a-z0-9_]{3,30}$`)

// VerificationEnqueuer enqueues email verification messages after registration (wired in M1-1b).
type VerificationEnqueuer interface {
	EnqueueVerificationEmail(ctx context.Context, userID uuid.UUID, email string) error
}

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
	Theme             string    `json:"theme"`
	InterfaceLanguage string    `json:"interfaceLanguage"`
	PrimaryLanguage   string    `json:"primaryLanguage"`
	SelectedLanguages []string  `json:"selectedLanguages"`
	FollowersCount    int32     `json:"followersCount"`
	FollowingCount    int32     `json:"followingCount"`
	PoemsCount        int32     `json:"poemsCount"`
	CreatedAt         time.Time `json:"createdAt"`
}

// SessionDTO represents the JSON response payload for register, login, and refresh.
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

// Service implements core authentication, session rotation, and token verification.
type Service struct {
	pool      *pgxpool.Pool
	queries   db.Querier
	jwtSecret string
	enqueuer  VerificationEnqueuer
	logger    *slog.Logger
	now       func() time.Time
}

// NewService constructs an auth Service.
func NewService(pool *pgxpool.Pool, queries db.Querier, jwtSecret string, enqueuer VerificationEnqueuer, logger *slog.Logger) *Service {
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

	selected := make([]string, 0, len(in.SelectedLanguages))
	seenLangs := make(map[string]struct{}, len(in.SelectedLanguages))
	selectedValid := len(in.SelectedLanguages) >= 1 && len(in.SelectedLanguages) <= 5
	for _, rawCode := range in.SelectedLanguages {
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

	primary := strings.ToLower(strings.TrimSpace(in.PrimaryLanguage))
	if primary == "" {
		fields["primaryLanguage"] = append(fields["primaryLanguage"], "Primary language is required.")
	} else if _, ok := seenLangs[primary]; !ok {
		fields["primaryLanguage"] = append(fields["primaryLanguage"], "Primary language must be included in selectedLanguages.")
	}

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

	if err := tx.Commit(ctx); err != nil {
		return Result{}, platform.Internal(fmt.Errorf("commit register tx: %w", err))
	}

	accessToken, err := SignAccessToken(s.jwtSecret, user.ID, user.Role, user.TokenVersion, now)
	if err != nil {
		return Result{}, platform.Internal(err)
	}

	if s.enqueuer != nil {
		if enqErr := s.enqueuer.EnqueueVerificationEmail(ctx, user.ID, user.Email); enqErr != nil {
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

	now := s.now()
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

	return Result{
		Session: SessionDTO{
			AccessToken: accessToken,
			ExpiresIn:   accessTokenExpiresInSeconds,
			User:        toPrivateUserDTO(user),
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

	user, err := qtx.GetUserByID(ctx, tok.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Result{}, true, platform.Unauthorized(platform.CodeUnauthenticated, "Invalid refresh session.")
	}
	if err != nil {
		return Result{}, false, platform.Internal(fmt.Errorf("lookup refresh user: %w", err))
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

	return Result{
		Session: SessionDTO{
			AccessToken: accessToken,
			ExpiresIn:   accessTokenExpiresInSeconds,
			User:        toPrivateUserDTO(user),
		},
		RefreshToken: newRawRefresh,
	}, false, nil
}

// Logout revokes the token family associated with rawToken (if present and known).
func (s *Service) Logout(ctx context.Context, rawToken string) *platform.ErrorResponse {
	if strings.TrimSpace(rawToken) == "" || s.queries == nil {
		return nil
	}
	familyID, err := s.queries.GetRefreshTokenFamilyByHash(ctx, HashToken(rawToken))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return platform.Internal(fmt.Errorf("lookup logout refresh family: %w", err))
	}
	if err := s.queries.RevokeRefreshTokenFamily(ctx, familyID); err != nil {
		return platform.Internal(fmt.Errorf("revoke logout refresh family: %w", err))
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
	return toPrivateUserDTO(user), nil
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

func toPrivateUserDTO(u db.User) PrivateUserDTO {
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
