// Package users implements public profiles, user settings updates, presigned S3 media uploads,
// magic-byte verification, and orphan media cleanup.
package users

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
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
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

const (
	// PresignExpirySeconds is the lifetime of S3 presigned upload URLs.
	PresignExpirySeconds = 300
	presignExpiry        = PresignExpirySeconds * time.Second

	maxAvatarBytes int64 = 2 << 20 // 2 MiB
	maxCoverBytes  int64 = 5 << 20 // 5 MiB

	orphanPendingMaxAge     = 1 * time.Hour
	orphanCleanupBatchSize  = 100
	orphanCleanupMaxBatches = 20
)

var usernameRegex = regexp.MustCompile(`^[a-z0-9_]{3,30}$`)

// PublicProfileDTO represents a public poet profile returned by GET /api/v1/users/{username}.
type PublicProfileDTO struct {
	ID                uuid.UUID `json:"id"`
	Username          string    `json:"username"`
	DisplayName       string    `json:"displayName"`
	Bio               string    `json:"bio"`
	Location          string    `json:"location"`
	Influences        []string  `json:"influences"`
	AvatarURL         *string   `json:"avatarUrl"`
	CoverURL          *string   `json:"coverUrl"`
	PrimaryLanguage   string    `json:"primaryLanguage"`
	SelectedLanguages []string  `json:"selectedLanguages"`
	FollowersCount    int32     `json:"followersCount"`
	FollowingCount    int32     `json:"followingCount"`
	PoemsCount        int32     `json:"poemsCount"`
	IsFollowing       bool      `json:"isFollowing"`
	CreatedAt         time.Time `json:"createdAt"`
}

// PresignMediaDTO represents the presigned direct-upload response for POST /api/v1/media/presign.
type PresignMediaDTO struct {
	MediaID   uuid.UUID         `json:"mediaId"`
	UploadURL string            `json:"uploadUrl"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers"`
	ExpiresIn int               `json:"expiresIn"`
}

// ConfirmedMediaDTO represents an activated media asset returned by POST /api/v1/media/{mediaId}/confirm.
type ConfirmedMediaDTO struct {
	MediaID     uuid.UUID `json:"mediaId"`
	Purpose     string    `json:"purpose"`
	URL         string    `json:"url"`
	MimeType    string    `json:"mimeType"`
	SizeBytes   int32     `json:"sizeBytes"`
	ConfirmedAt time.Time `json:"confirmedAt"`
}

// UpdateProfileInput captures partial profile updates for PATCH /api/v1/users/me.
type UpdateProfileInput struct {
	DisplayName *string
	Bio         *string
	Location    *string
	Influences  *[]string
	Theme       *string
}

// UpdateLanguagesInput captures language preference updates for PUT /api/v1/users/me/languages.
type UpdateLanguagesInput struct {
	InterfaceLanguage string
	PrimaryLanguage   string
	SelectedLanguages []string
}

// PresignMediaInput captures upload authorization parameters for POST /api/v1/media/presign.
type PresignMediaInput struct {
	Purpose     string
	ContentType string
	SizeBytes   int64
}

// Service implements profile reads/updates, media presign/confirm, and orphan media cleanup.
type Service struct {
	pool            *pgxpool.Pool
	queries         db.Querier
	s3              platform.S3Client
	enqueuer        platform.TaskEnqueuer
	s3PublicBaseURL string
	logger          *slog.Logger
	now             func() time.Time
}

// NewService constructs a users Service.
func NewService(
	pool *pgxpool.Pool,
	queries db.Querier,
	s3 platform.S3Client,
	enqueuer platform.TaskEnqueuer,
	s3PublicBaseURL string,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = platform.NewLogger(nil)
	}
	return &Service{
		pool:            pool,
		queries:         queries,
		s3:              s3,
		enqueuer:        enqueuer,
		s3PublicBaseURL: strings.TrimRight(strings.TrimSpace(s3PublicBaseURL), "/"),
		logger:          logger,
		now:             time.Now,
	}
}

// NewOrphanMediaCleaner constructs a worker callback for periodic orphan media cleanup.
func NewOrphanMediaCleaner(queries db.Querier, s3 platform.S3Client, logger *slog.Logger) platform.OrphanMediaCleaner {
	svc := NewService(nil, queries, s3, nil, "", logger)
	return svc.CleanupOrphanMedia
}

// WithClock overrides the service clock (for deterministic tests).
func (s *Service) WithClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// DetectVerifiedImageMIME inspects header bytes (up to 512 bytes) and returns a verified
// image MIME type (image/jpeg, image/png, image/webp) if both magic signature and
// http.DetectContentType agree.
func DetectVerifiedImageMIME(header []byte) (string, bool) {
	if len(header) == 0 {
		return "", false
	}
	detected := http.DetectContentType(header)
	switch {
	case len(header) >= 3 && header[0] == 0xFF && header[1] == 0xD8 && header[2] == 0xFF:
		if detected == "image/jpeg" {
			return "image/jpeg", true
		}
	case len(header) >= 8 && bytes.Equal(header[:8], []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}):
		if detected == "image/png" {
			return "image/png", true
		}
	case len(header) >= 12 && bytes.Equal(header[:4], []byte("RIFF")) && bytes.Equal(header[8:12], []byte("WEBP")):
		if detected == "image/webp" {
			return "image/webp", true
		}
	}
	return "", false
}

// NormalizeInfluences trims entries, validates rune lengths (1..50), caps at 10 items,
// and deduplicates case-insensitively while preserving first-seen casing.
func NormalizeInfluences(raw []string) ([]string, string) {
	if len(raw) > 10 {
		return nil, "Must contain at most 10 influences."
	}
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, entry := range raw {
		trimmed := strings.TrimSpace(entry)
		rc := utf8.RuneCountInString(trimmed)
		if rc < 1 || rc > 50 {
			return nil, "Each influence must be between 1 and 50 characters."
		}
		key := strings.ToLower(trimmed)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}
	return out, ""
}

// ValidateProfileUpdateInput trims and validates partial profile update fields.
func ValidateProfileUpdateInput(in UpdateProfileInput) (UpdateProfileInput, map[string][]string) {
	fields := make(map[string][]string)
	var clean UpdateProfileInput

	if in.DisplayName != nil {
		v := strings.TrimSpace(*in.DisplayName)
		rc := utf8.RuneCountInString(v)
		if rc < 1 || rc > 60 {
			fields["displayName"] = append(fields["displayName"], "Must be between 1 and 60 characters.")
		} else {
			clean.DisplayName = &v
		}
	}

	if in.Bio != nil {
		v := strings.TrimSpace(*in.Bio)
		if utf8.RuneCountInString(v) > 300 {
			fields["bio"] = append(fields["bio"], "Must be at most 300 characters.")
		} else {
			clean.Bio = &v
		}
	}

	if in.Location != nil {
		v := strings.TrimSpace(*in.Location)
		if utf8.RuneCountInString(v) > 100 {
			fields["location"] = append(fields["location"], "Must be at most 100 characters.")
		} else {
			clean.Location = &v
		}
	}

	if in.Theme != nil {
		v := strings.TrimSpace(*in.Theme)
		switch v {
		case "light", "dark", "system":
			clean.Theme = &v
		default:
			fields["theme"] = append(fields["theme"], "Must be one of light, dark, or system.")
		}
	}

	if in.Influences != nil {
		norm, errMsg := NormalizeInfluences(*in.Influences)
		if errMsg != "" {
			fields["influences"] = append(fields["influences"], errMsg)
		} else {
			clean.Influences = &norm
		}
	}

	if len(fields) > 0 {
		return UpdateProfileInput{}, fields
	}
	return clean, nil
}

// ValidateUsernameInput normalizes and validates a username handle.
func ValidateUsernameInput(raw string) (string, map[string][]string) {
	clean := strings.ToLower(strings.TrimSpace(raw))
	if !usernameRegex.MatchString(clean) {
		return "", map[string][]string{
			"username": {"Must be 3-30 lowercase alphanumeric characters or underscores."},
		}
	}
	return clean, nil
}

// ValidateLanguagesInput normalizes language codes, deduplicates selectedLanguages preserving
// order, and validates cardinality and primary-in-selected invariants.
func ValidateLanguagesInput(in UpdateLanguagesInput) (UpdateLanguagesInput, map[string][]string) {
	fields := make(map[string][]string)

	selected := make([]string, 0, len(in.SelectedLanguages))
	seen := make(map[string]struct{}, len(in.SelectedLanguages))
	hasEmpty := false
	for _, rawCode := range in.SelectedLanguages {
		code := strings.ToLower(strings.TrimSpace(rawCode))
		if code == "" {
			hasEmpty = true
			continue
		}
		if _, dup := seen[code]; dup {
			continue
		}
		seen[code] = struct{}{}
		selected = append(selected, code)
	}
	if hasEmpty || len(selected) < 1 || len(selected) > 5 {
		fields["selectedLanguages"] = append(fields["selectedLanguages"], "Must contain 1 to 5 valid language codes.")
	}

	primary := strings.ToLower(strings.TrimSpace(in.PrimaryLanguage))
	if primary == "" {
		fields["primaryLanguage"] = append(fields["primaryLanguage"], "Primary language is required.")
	} else if _, ok := seen[primary]; !ok {
		fields["primaryLanguage"] = append(fields["primaryLanguage"], "Primary language must be included in selectedLanguages.")
	}

	iface := strings.ToLower(strings.TrimSpace(in.InterfaceLanguage))

	if len(fields) > 0 {
		return UpdateLanguagesInput{}, fields
	}
	return UpdateLanguagesInput{
		InterfaceLanguage: iface,
		PrimaryLanguage:   primary,
		SelectedLanguages: selected,
	}, nil
}

// ValidatePresignInput validates media presign purpose, content type, and size bounds,
// returning the normalized input and canonical file extension.
func ValidatePresignInput(in PresignMediaInput) (PresignMediaInput, string, map[string][]string) {
	fields := make(map[string][]string)

	purpose := strings.ToLower(strings.TrimSpace(in.Purpose))
	switch purpose {
	case "avatar", "cover":
	default:
		fields["purpose"] = append(fields["purpose"], "Must be avatar or cover.")
	}

	contentType := strings.ToLower(strings.TrimSpace(in.ContentType))
	var ext string
	switch contentType {
	case "image/jpeg":
		ext = "jpg"
	case "image/png":
		ext = "png"
	case "image/webp":
		ext = "webp"
	default:
		fields["contentType"] = append(fields["contentType"], "Must be image/jpeg, image/png, or image/webp.")
	}

	switch purpose {
	case "avatar":
		if in.SizeBytes < 1 || in.SizeBytes > maxAvatarBytes {
			fields["sizeBytes"] = append(fields["sizeBytes"], fmt.Sprintf("Avatar size must be between 1 and %d bytes.", maxAvatarBytes))
		}
	case "cover":
		if in.SizeBytes < 1 || in.SizeBytes > maxCoverBytes {
			fields["sizeBytes"] = append(fields["sizeBytes"], fmt.Sprintf("Cover size must be between 1 and %d bytes.", maxCoverBytes))
		}
	default:
		if in.SizeBytes < 1 {
			fields["sizeBytes"] = append(fields["sizeBytes"], "Size must be at least 1 byte.")
		}
	}

	if len(fields) > 0 {
		return PresignMediaInput{}, "", fields
	}
	return PresignMediaInput{
		Purpose:     purpose,
		ContentType: contentType,
		SizeBytes:   in.SizeBytes,
	}, ext, nil
}

// GetPublicProfile returns a user's public profile by username unless nonexistent, suspended, or blocked.
func (s *Service) GetPublicProfile(ctx context.Context, username string, viewerID uuid.NullUUID) (PublicProfileDTO, *platform.ErrorResponse) {
	if s.queries == nil {
		return PublicProfileDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	normalized := strings.ToLower(strings.TrimSpace(username))
	if normalized == "" {
		return PublicProfileDTO{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}

	row, err := s.queries.GetPublicProfileByUsername(ctx, db.GetPublicProfileByUsernameParams{
		ViewerID: viewerID,
		Username: normalized,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicProfileDTO{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}
	if err != nil {
		return PublicProfileDTO{}, platform.Internal(fmt.Errorf("get public profile %q: %w", normalized, err))
	}
	if row.IsBlocked {
		return PublicProfileDTO{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}

	influences := slices.Clone(row.Influences)
	if influences == nil {
		influences = []string{}
	}
	selectedLangs := slices.Clone(row.SelectedLanguages)
	if selectedLangs == nil {
		selectedLangs = []string{}
	}

	return PublicProfileDTO{
		ID:                row.ID,
		Username:          row.Username,
		DisplayName:       row.DisplayName,
		Bio:               row.Bio,
		Location:          row.Location,
		Influences:        influences,
		AvatarURL:         s.optionalMediaURL(row.AvatarStorageKey),
		CoverURL:          s.optionalMediaURL(row.CoverStorageKey),
		PrimaryLanguage:   row.PrimaryLanguage,
		SelectedLanguages: selectedLangs,
		FollowersCount:    row.FollowersCount,
		FollowingCount:    row.FollowingCount,
		PoemsCount:        row.PoemsCount,
		IsFollowing:       row.IsFollowing,
		CreatedAt:         row.CreatedAt,
	}, nil
}

// UpdateProfile partially updates the authenticated user's profile attributes.
func (s *Service) UpdateProfile(ctx context.Context, actorID uuid.UUID, in UpdateProfileInput) (auth.PrivateUserDTO, *platform.ErrorResponse) {
	clean, fields := ValidateProfileUpdateInput(in)
	if len(fields) > 0 {
		return auth.PrivateUserDTO{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if s.queries == nil {
		return auth.PrivateUserDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	if clean.DisplayName == nil && clean.Bio == nil && clean.Location == nil && clean.Influences == nil && clean.Theme == nil {
		user, err := s.queries.GetUserByID(ctx, actorID)
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.PrivateUserDTO{}, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		if err != nil {
			return auth.PrivateUserDTO{}, platform.Internal(fmt.Errorf("get current profile: %w", err))
		}
		return auth.BuildPrivateUserDTO(ctx, s.queries, s.s3PublicBaseURL, user)
	}

	params := db.UpdateUserProfileParams{
		ID: actorID,
	}
	if clean.DisplayName != nil {
		params.DisplayName = pgtype.Text{String: *clean.DisplayName, Valid: true}
	}
	if clean.Bio != nil {
		params.Bio = pgtype.Text{String: *clean.Bio, Valid: true}
	}
	if clean.Location != nil {
		params.Location = pgtype.Text{String: *clean.Location, Valid: true}
	}
	if clean.Theme != nil {
		params.Theme = pgtype.Text{String: *clean.Theme, Valid: true}
	}
	if clean.Influences != nil {
		params.Influences = *clean.Influences
		if params.Influences == nil {
			params.Influences = []string{}
		}
	}

	updated, err := s.queries.UpdateUserProfile(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.PrivateUserDTO{}, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
	}
	if err != nil {
		return auth.PrivateUserDTO{}, platform.Internal(fmt.Errorf("update user profile: %w", err))
	}

	return auth.BuildPrivateUserDTO(ctx, s.queries, s.s3PublicBaseURL, updated)
}

// UpdateUsername updates the authenticated user's unique lowercase handle.
func (s *Service) UpdateUsername(ctx context.Context, actorID uuid.UUID, rawUsername string) (auth.PrivateUserDTO, *platform.ErrorResponse) {
	clean, fields := ValidateUsernameInput(rawUsername)
	if len(fields) > 0 {
		return auth.PrivateUserDTO{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if s.queries == nil {
		return auth.PrivateUserDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	current, err := s.queries.GetUserByID(ctx, actorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.PrivateUserDTO{}, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
	}
	if err != nil {
		return auth.PrivateUserDTO{}, platform.Internal(fmt.Errorf("lookup user for username update: %w", err))
	}
	if current.Username == clean {
		return auth.BuildPrivateUserDTO(ctx, s.queries, s.s3PublicBaseURL, current)
	}

	updated, err := s.queries.UpdateUserUsername(ctx, db.UpdateUserUsernameParams{
		ID:       actorID,
		Username: clean,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "idx_users_username_unique" {
			return auth.PrivateUserDTO{}, platform.Conflict(platform.CodeUsernameTaken, "This username is already taken.")
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.PrivateUserDTO{}, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
		}
		return auth.PrivateUserDTO{}, platform.Internal(fmt.Errorf("update username: %w", err))
	}

	return auth.BuildPrivateUserDTO(ctx, s.queries, s.s3PublicBaseURL, updated)
}

// UpdateLanguages validates active language codes and updates the user's language preferences.
func (s *Service) UpdateLanguages(ctx context.Context, actorID uuid.UUID, in UpdateLanguagesInput) (auth.PrivateUserDTO, *platform.ErrorResponse) {
	clean, fields := ValidateLanguagesInput(in)
	if len(fields) > 0 {
		return auth.PrivateUserDTO{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if s.queries == nil {
		return auth.PrivateUserDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	activeRows, err := s.queries.ListActiveLanguages(ctx)
	if err != nil {
		return auth.PrivateUserDTO{}, platform.Internal(fmt.Errorf("list active languages: %w", err))
	}
	activeSet := make(map[string]struct{}, len(activeRows))
	for _, row := range activeRows {
		activeSet[row.Code] = struct{}{}
	}

	errFields := make(map[string][]string)
	for _, code := range clean.SelectedLanguages {
		if _, ok := activeSet[code]; !ok {
			errFields["selectedLanguages"] = []string{"Contains an unsupported or inactive language code."}
			break
		}
	}
	if clean.InterfaceLanguage != "" {
		if _, ok := activeSet[clean.InterfaceLanguage]; !ok {
			errFields["interfaceLanguage"] = []string{"Contains an unsupported or inactive language code."}
		}
	}
	if len(errFields) > 0 {
		return auth.PrivateUserDTO{}, platform.ValidationError("One or more fields are invalid.", errFields)
	}

	updated, err := s.queries.UpdateUserLanguages(ctx, db.UpdateUserLanguagesParams{
		InterfaceLanguage: clean.InterfaceLanguage,
		PrimaryLanguage:   clean.PrimaryLanguage,
		SelectedLanguages: clean.SelectedLanguages,
		ID:                actorID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.PrivateUserDTO{}, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
	}
	if err != nil {
		return auth.PrivateUserDTO{}, platform.Internal(fmt.Errorf("update user languages: %w", err))
	}

	return auth.BuildPrivateUserDTO(ctx, s.queries, s.s3PublicBaseURL, updated)
}

// PresignMedia validates media metadata, inserts a pending media_assets row, and returns a 5m S3 PUT URL.
func (s *Service) PresignMedia(ctx context.Context, actorID uuid.UUID, in PresignMediaInput) (PresignMediaDTO, *platform.ErrorResponse) {
	clean, ext, fields := ValidatePresignInput(in)
	if len(fields) > 0 {
		return PresignMediaDTO{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if s.queries == nil {
		return PresignMediaDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}
	if s.s3 == nil {
		return PresignMediaDTO{}, platform.ServiceUnavailable("Media storage unavailable.")
	}

	mediaID, err := uuid.NewV7()
	if err != nil {
		return PresignMediaDTO{}, platform.Internal(fmt.Errorf("generate media id: %w", err))
	}
	storageKey := fmt.Sprintf("users/%s/%s/%s.%s", actorID.String(), clean.Purpose, mediaID.String(), ext)

	uploadURL, err := s.s3.PresignPutObject(ctx, storageKey, clean.ContentType, clean.SizeBytes, presignExpiry)
	if err != nil {
		return PresignMediaDTO{}, platform.Internal(fmt.Errorf("presign media upload: %w", err))
	}

	// #nosec G115 -- SizeBytes is bounded to <= 5 MiB by ValidatePresignInput.
	if _, err := s.queries.CreateMediaAsset(ctx, db.CreateMediaAssetParams{
		ID:         mediaID,
		OwnerID:    actorID,
		Purpose:    clean.Purpose,
		StorageKey: storageKey,
		MimeType:   clean.ContentType,
		SizeBytes:  int32(clean.SizeBytes),
	}); err != nil {
		return PresignMediaDTO{}, platform.Internal(fmt.Errorf("create pending media asset: %w", err))
	}

	return PresignMediaDTO{
		MediaID:   mediaID,
		UploadURL: uploadURL,
		Method:    http.MethodPut,
		Headers: map[string]string{
			"Content-Type": clean.ContentType,
		},
		ExpiresIn: PresignExpirySeconds,
	}, nil
}

// ConfirmMedia verifies magic bytes in S3, activates the asset, binds it to the user's avatar/cover,
// marks any replaced asset deleted, and enqueues async S3 cleanup for the replaced key.
func (s *Service) ConfirmMedia(ctx context.Context, actorID, mediaID uuid.UUID) (ConfirmedMediaDTO, *platform.ErrorResponse) {
	if s.pool == nil || s.queries == nil {
		return ConfirmedMediaDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}
	if s.s3 == nil {
		return ConfirmedMediaDTO{}, platform.ServiceUnavailable("Media storage unavailable.")
	}

	asset, err := s.queries.GetMediaAssetByID(ctx, mediaID)
	if errors.Is(err, pgx.ErrNoRows) || asset.OwnerID != actorID || asset.Status == "deleted" {
		return ConfirmedMediaDTO{}, platform.NotFound(platform.CodeNotFound, "Media asset not found.")
	}
	if err != nil {
		return ConfirmedMediaDTO{}, platform.Internal(fmt.Errorf("lookup media asset %s: %w", mediaID, err))
	}

	if asset.Status == "active" {
		return s.toConfirmedMediaDTO(asset), nil
	}

	header, err := s.s3.GetObjectRange(ctx, asset.StorageKey, 0, 511)
	if err != nil {
		if platform.IsS3NotFound(err) {
			latest, refreshErr := s.queries.GetMediaAssetByID(ctx, mediaID)
			if errors.Is(refreshErr, pgx.ErrNoRows) || (refreshErr == nil && (latest.OwnerID != actorID || latest.Status == "deleted")) {
				return ConfirmedMediaDTO{}, platform.NotFound(platform.CodeNotFound, "Media asset not found.")
			}
			if refreshErr != nil {
				return ConfirmedMediaDTO{}, platform.Internal(fmt.Errorf("re-check media asset %s after S3 404: %w", mediaID, refreshErr))
			}
			if latest.Status == "active" {
				return s.toConfirmedMediaDTO(latest), nil
			}
			return ConfirmedMediaDTO{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
				"mediaId": {"Uploaded media object was not found in storage."},
			})
		}
		return ConfirmedMediaDTO{}, platform.Internal(fmt.Errorf("read uploaded media header %q: %w", asset.StorageKey, err))
	}

	detectedMIME, ok := DetectVerifiedImageMIME(header)
	if !ok || detectedMIME != asset.MimeType {
		if delErr := s.s3.DeleteObject(ctx, asset.StorageKey); delErr != nil && !platform.IsS3NotFound(delErr) {
			s.logger.Warn("confirm_media_invalid_s3_delete_failed",
				"media_id", asset.ID.String(),
				"storage_key", asset.StorageKey,
				"request_id", platform.RequestIDFromContext(ctx),
				"error", delErr,
			)
		}
		if markErr := s.queries.MarkMediaAssetDeleted(ctx, asset.ID); markErr != nil {
			return ConfirmedMediaDTO{}, platform.Internal(fmt.Errorf("mark invalid media deleted: %w", markErr))
		}
		return ConfirmedMediaDTO{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"mediaId": {"Uploaded file content does not match declared image type."},
		})
	}

	now := s.now().UTC()
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return ConfirmedMediaDTO{}, platform.Internal(fmt.Errorf("begin confirm media tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	lockedAsset, err := qtx.GetMediaAssetByIDForUpdate(ctx, mediaID)
	if errors.Is(err, pgx.ErrNoRows) || lockedAsset.OwnerID != actorID || lockedAsset.Status == "deleted" {
		return ConfirmedMediaDTO{}, platform.NotFound(platform.CodeNotFound, "Media asset not found.")
	}
	if err != nil {
		return ConfirmedMediaDTO{}, platform.Internal(fmt.Errorf("lock media asset %s: %w", mediaID, err))
	}

	if lockedAsset.Status == "active" {
		return s.toConfirmedMediaDTO(lockedAsset), nil
	}

	user, err := qtx.GetUserByIDForUpdate(ctx, actorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ConfirmedMediaDTO{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}
	if err != nil {
		return ConfirmedMediaDTO{}, platform.Internal(fmt.Errorf("lock user for media confirm: %w", err))
	}

	confirmed, err := qtx.ConfirmMediaAsset(ctx, db.ConfirmMediaAssetParams{
		ID:          lockedAsset.ID,
		ConfirmedAt: &now,
	})
	if err != nil {
		return ConfirmedMediaDTO{}, platform.Internal(fmt.Errorf("confirm media asset: %w", err))
	}

	var prevMediaID uuid.NullUUID
	newMediaRef := uuid.NullUUID{UUID: confirmed.ID, Valid: true}
	switch confirmed.Purpose {
	case "avatar":
		prevMediaID = user.AvatarMediaID
		if err := qtx.SetUserAvatarMedia(ctx, db.SetUserAvatarMediaParams{
			ID:            user.ID,
			AvatarMediaID: newMediaRef,
		}); err != nil {
			return ConfirmedMediaDTO{}, platform.Internal(fmt.Errorf("set user avatar_media_id: %w", err))
		}
	case "cover":
		prevMediaID = user.CoverMediaID
		if err := qtx.SetUserCoverMedia(ctx, db.SetUserCoverMediaParams{
			ID:           user.ID,
			CoverMediaID: newMediaRef,
		}); err != nil {
			return ConfirmedMediaDTO{}, platform.Internal(fmt.Errorf("set user cover_media_id: %w", err))
		}
	default:
		return ConfirmedMediaDTO{}, platform.Internal(fmt.Errorf("unexpected media purpose %q", confirmed.Purpose))
	}

	var replacedKey string
	if prevMediaID.Valid && prevMediaID.UUID != confirmed.ID {
		prevAsset, prevErr := qtx.GetMediaAssetByIDForUpdate(ctx, prevMediaID.UUID)
		if prevErr == nil {
			if prevAsset.Status != "deleted" {
				if err := qtx.MarkMediaAssetDeleted(ctx, prevAsset.ID); err != nil {
					return ConfirmedMediaDTO{}, platform.Internal(fmt.Errorf("mark replaced media deleted: %w", err))
				}
			}
			replacedKey = prevAsset.StorageKey
		} else if !errors.Is(prevErr, pgx.ErrNoRows) {
			return ConfirmedMediaDTO{}, platform.Internal(fmt.Errorf("lock replaced media %s: %w", prevMediaID.UUID, prevErr))
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return ConfirmedMediaDTO{}, platform.Internal(fmt.Errorf("commit confirm media tx: %w", err))
	}

	if replacedKey != "" && s.enqueuer != nil {
		if enqErr := s.enqueuer.EnqueueMediaDeleteKeys(ctx, []string{replacedKey}); enqErr != nil {
			s.logger.Warn("replaced_media_cleanup_enqueue_failed",
				"user_id", actorID.String(),
				"media_id", confirmed.ID.String(),
				"replaced_key", replacedKey,
				"request_id", platform.RequestIDFromContext(ctx),
				"error", enqErr,
			)
		}
	}

	return s.toConfirmedMediaDTO(confirmed), nil
}

// CleanupOrphanMedia deletes S3 objects and DB rows for expired pending (> 1h) and soft-deleted
// media_assets in bounded batches. Stale pending rows are atomically claimed (status='deleted') before
// S3 deletion, and DB rows are hard-deleted only when S3 deletion succeeds (or returns 404/NoSuchKey)
// and status remains 'deleted'.
func (s *Service) CleanupOrphanMedia(ctx context.Context) (int, error) {
	if s.queries == nil {
		return 0, errors.New("queries not configured")
	}
	if s.s3 == nil {
		return 0, errors.New("s3 client not configured")
	}

	cutoff := s.now().UTC().Add(-orphanPendingMaxAge)
	totalCleaned := 0
	batchesUsed := 0

	deleteBatch := func(rows []orphanMediaTarget) (int, error) {
		deletedIDs := make([]uuid.UUID, 0, len(rows))
		var errs []error
		for _, row := range rows {
			if delErr := s.s3.DeleteObject(ctx, row.storageKey); delErr != nil && !platform.IsS3NotFound(delErr) {
				errs = append(errs, fmt.Errorf("delete orphan s3 key %q: %w", row.storageKey, delErr))
				continue
			}
			deletedIDs = append(deletedIDs, row.id)
		}

		cleaned := 0
		if len(deletedIDs) > 0 {
			if err := s.queries.DeleteMediaAssetsByIDs(ctx, deletedIDs); err != nil {
				return 0, fmt.Errorf("delete orphan media rows: %w", err)
			}
			cleaned = len(deletedIDs)
		}
		if len(errs) > 0 {
			return cleaned, errors.Join(errs...)
		}
		return cleaned, nil
	}

	// Phase 1: atomically claim stale pending rows (hits idx_media_assets_pending_cleanup).
	for batchesUsed < orphanCleanupMaxBatches {
		rows, err := s.queries.ClaimStalePendingMediaAssets(ctx, db.ClaimStalePendingMediaAssetsParams{
			Cutoff:     cutoff,
			BatchLimit: orphanCleanupBatchSize,
		})
		if err != nil {
			return totalCleaned, fmt.Errorf("claim stale pending media assets: %w", err)
		}
		if len(rows) == 0 {
			break
		}
		batchesUsed++

		targets := make([]orphanMediaTarget, 0, len(rows))
		for _, r := range rows {
			targets = append(targets, orphanMediaTarget{id: r.ID, storageKey: r.StorageKey})
		}
		cleaned, err := deleteBatch(targets)
		totalCleaned += cleaned
		if err != nil {
			return totalCleaned, err
		}
		if len(rows) < orphanCleanupBatchSize {
			break
		}
	}

	// Phase 2: drain already-deleted rows (hits idx_media_assets_deleted_cleanup).
	for batchesUsed < orphanCleanupMaxBatches {
		rows, err := s.queries.ListDeletedMediaAssets(ctx, orphanCleanupBatchSize)
		if err != nil {
			return totalCleaned, fmt.Errorf("list deleted media assets: %w", err)
		}
		if len(rows) == 0 {
			break
		}
		batchesUsed++

		targets := make([]orphanMediaTarget, 0, len(rows))
		for _, r := range rows {
			targets = append(targets, orphanMediaTarget{id: r.ID, storageKey: r.StorageKey})
		}
		cleaned, err := deleteBatch(targets)
		totalCleaned += cleaned
		if err != nil {
			return totalCleaned, err
		}
		if len(rows) < orphanCleanupBatchSize {
			break
		}
	}

	return totalCleaned, nil
}

type orphanMediaTarget struct {
	id         uuid.UUID
	storageKey string
}

func (s *Service) optionalMediaURL(storageKey string) *string {
	u := auth.BuildMediaURL(s.s3PublicBaseURL, storageKey)
	if u == "" {
		return nil
	}
	return &u
}

func (s *Service) toConfirmedMediaDTO(asset db.MediaAsset) ConfirmedMediaDTO {
	confirmedAt := asset.CreatedAt
	if asset.ConfirmedAt != nil {
		confirmedAt = *asset.ConfirmedAt
	}
	return ConfirmedMediaDTO{
		MediaID:     asset.ID,
		Purpose:     asset.Purpose,
		URL:         auth.BuildMediaURL(s.s3PublicBaseURL, asset.StorageKey),
		MimeType:    asset.MimeType,
		SizeBytes:   asset.SizeBytes,
		ConfirmedAt: confirmedAt,
	}
}
