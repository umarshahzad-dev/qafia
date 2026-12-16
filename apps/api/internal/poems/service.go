// Package poems implements the poem lifecycle, deterministic prosody/textnorm integration,
// hashtag normalization/upserts, atomic author poem counts, and cursor-paginated listings.
package poems

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/prosody"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

const (
	// StatusDraft marks an unpublished private poem draft.
	StatusDraft = "draft"
	// StatusPublished marks a publicly visible published poem.
	StatusPublished = "published"
	// StatusArchived marks a previously published poem hidden from public feeds.
	StatusArchived = "archived"

	minTitleRunes   = 1
	maxTitleRunes   = 120
	minContentRunes = 10
	maxContentRunes = 15000
	maxSecondary    = 2
	maxHashtags     = 5
	maxHashtagRunes = 30
)

// DetectLanguageDTO represents the deterministic script/language classification response.
type DetectLanguageDTO struct {
	Language   string  `json:"language"`
	Confidence float64 `json:"confidence"`
	Script     string  `json:"script"`
	Direction  string  `json:"direction" enum:"ltr,rtl"`
}

// PoemAuthorDTO represents public author metadata embedded inside a poem response.
type PoemAuthorDTO struct {
	ID              uuid.UUID `json:"id"`
	Username        string    `json:"username"`
	DisplayName     string    `json:"displayName"`
	AvatarURL       *string   `json:"avatarUrl"`
	PrimaryLanguage string    `json:"primaryLanguage"`
	IsFollowing     bool      `json:"isFollowing"`
}

// PoemAIAnalysisDTO represents the latest validated literary analysis cached on a poem.
type PoemAIAnalysisDTO struct {
	Form          string    `json:"form"`
	Style         string    `json:"style"`
	Themes        []string  `json:"themes"`
	RhymeScheme   string    `json:"rhymeScheme"`
	Meter         string    `json:"meter"`
	StanzaPattern string    `json:"stanzaPattern"`
	Insights      string    `json:"insights"`
	IsStale       bool      `json:"isStale"`
	AnalyzedAt    time.Time `json:"analyzedAt"`
}

type storedAIAnalysisPayload struct {
	Form          string   `json:"form"`
	Style         string   `json:"style"`
	Themes        []string `json:"themes"`
	RhymeScheme   string   `json:"rhymeScheme"`
	Meter         string   `json:"meter"`
	StanzaPattern string   `json:"stanzaPattern"`
	Insights      string   `json:"insights"`
}

// PoemDTO represents a full poem resource returned by read and mutation endpoints.
type PoemDTO struct {
	ID                 uuid.UUID          `json:"id"`
	Author             PoemAuthorDTO      `json:"author"`
	Title              string             `json:"title"`
	Content            string             `json:"content"`
	Language           string             `json:"language"`
	SecondaryLanguages []string           `json:"secondaryLanguages"`
	Hashtags           []string           `json:"hashtags"`
	Status             string             `json:"status" enum:"draft,published,archived"`
	ProsodyResult      *prosody.Result    `json:"prosodyResult"`
	AIAnalysis         *PoemAIAnalysisDTO `json:"aiAnalysis,omitempty"`
	LikesCount         int32              `json:"likesCount"`
	CommentsCount      int32              `json:"commentsCount"`
	RepostsCount       int32              `json:"repostsCount"`
	IsLiked            bool               `json:"isLiked"`
	IsReposted         bool               `json:"isReposted"`
	PublishedAt        *time.Time         `json:"publishedAt"`
	CreatedAt          time.Time          `json:"createdAt"`
	UpdatedAt          time.Time          `json:"updatedAt"`
}

// PublishMetaDTO carries optional publish side-effect hints for the frontend UI.
type PublishMetaDTO struct {
	AddedLanguage string `json:"addedLanguage,omitempty" doc:"Language code auto-added to selectedLanguages on publish"`
}

// CreateOrPublishResult bundles a PoemDTO with optional publish metadata.
type CreateOrPublishResult struct {
	Poem PoemDTO
	Meta *PublishMetaDTO
}

// PoemListResult bundles a page of poems with keyset pagination metadata.
type PoemListResult struct {
	Items      []PoemDTO
	Pagination PaginationDTO
}

// NormalizedHashtag holds a validated canonical/display hashtag pair.
type NormalizedHashtag struct {
	NormalizedTag string
	DisplayTag    string
}

// CreatePoemInput holds validated/raw fields for POST /api/v1/poems.
type CreatePoemInput struct {
	Title              string
	Content            string
	Language           string
	SecondaryLanguages []string
	Hashtags           []string
	Publish            bool
}

// CleanCreateInput holds normalized, syntax-validated fields for poem creation.
type CleanCreateInput struct {
	Title              string
	Content            string
	Language           string
	SecondaryLanguages []string
	Hashtags           []NormalizedHashtag
	Publish            bool
}

// UpdatePoemInput holds optional partial update fields for PATCH /api/v1/poems/{poemId}.
type UpdatePoemInput struct {
	Title              *string
	Content            *string
	Language           *string
	SecondaryLanguages *[]string
	Hashtags           *[]string
}

// CleanUpdateInput holds normalized, syntax-validated partial update fields.
type CleanUpdateInput struct {
	Title              *string
	Content            *string
	Language           *string
	SecondaryLanguages *[]string
	Hashtags           *[]NormalizedHashtag
}

// ListMyPoemsInput holds query filters for GET /api/v1/poems/mine.
type ListMyPoemsInput struct {
	Status string
	Limit  int
	Cursor string
}

// ListUserPoemsInput holds query filters for GET /api/v1/users/{username}/poems.
type ListUserPoemsInput struct {
	Language string
	Limit    int
	Cursor   string
}

// Service implements poem lifecycle operations, hashtags, prosody/search indexing, and listings.
type Service struct {
	pool            *pgxpool.Pool
	queries         db.Querier
	limiter         *platform.RateLimiter
	s3PublicBaseURL string
	logger          *slog.Logger
	now             func() time.Time
}

// NewService constructs a poems Service.
func NewService(
	pool *pgxpool.Pool,
	queries db.Querier,
	limiter *platform.RateLimiter,
	s3PublicBaseURL string,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = platform.NewLogger(nil)
	}
	return &Service{
		pool:            pool,
		queries:         queries,
		limiter:         limiter,
		s3PublicBaseURL: strings.TrimRight(strings.TrimSpace(s3PublicBaseURL), "/"),
		logger:          logger,
		now:             time.Now,
	}
}

// WithClock overrides the service clock for deterministic tests.
func (s *Service) WithClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// NormalizePoemContent applies Unicode NFC normalization and normalizes CRLF/CR line endings
// to LF while preserving line breaks, stanza spacing, indentation, and punctuation verbatim.
func NormalizePoemContent(raw string) string {
	nfc := textnorm.NormalizeNFC(raw)
	if !strings.ContainsRune(nfc, '\r') {
		return nfc
	}
	nfc = strings.ReplaceAll(nfc, "\r\n", "\n")
	return strings.ReplaceAll(nfc, "\r", "\n")
}

// ValidateHashtags validates, normalizes, and deduplicates 0..5 hashtags.
func ValidateHashtags(raw []string) ([]NormalizedHashtag, string) {
	if len(raw) > maxHashtags {
		return nil, "Must contain at most 5 hashtags."
	}
	out := make([]NormalizedHashtag, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, entry := range raw {
		clean := strings.TrimSpace(textnorm.NormalizeNFC(entry))
		clean = strings.TrimLeft(clean, "#")
		if clean == "" {
			return nil, "Each hashtag must be between 1 and 30 characters without spaces or #."
		}
		for _, r := range clean {
			if unicode.IsSpace(r) || r == '#' {
				return nil, "Each hashtag must be between 1 and 30 characters without spaces or #."
			}
		}
		if utf8.RuneCountInString(clean) > maxHashtagRunes {
			return nil, "Each hashtag must be between 1 and 30 characters without spaces or #."
		}

		normTag := textnorm.NormalizeTag(clean)
		normRunes := utf8.RuneCountInString(normTag)
		if normRunes < 1 || normRunes > maxHashtagRunes {
			return nil, "Each hashtag must be between 1 and 30 characters without spaces or #."
		}

		displayTag := lowerDisplayTag(clean)
		if utf8.RuneCountInString(displayTag) > maxHashtagRunes {
			displayTag = normTag
		}

		if _, dup := seen[normTag]; dup {
			continue
		}
		seen[normTag] = struct{}{}
		out = append(out, NormalizedHashtag{
			NormalizedTag: normTag,
			DisplayTag:    displayTag,
		})
	}
	return out, ""
}

// ValidateCreateInput normalizes and validates fields for POST /api/v1/poems.
func ValidateCreateInput(in CreatePoemInput) (CleanCreateInput, map[string][]string) {
	fields := make(map[string][]string)

	title := strings.TrimSpace(textnorm.NormalizeNFC(in.Title))
	titleRunes := utf8.RuneCountInString(title)
	if titleRunes < minTitleRunes || titleRunes > maxTitleRunes {
		fields["title"] = append(fields["title"], "Must be between 1 and 120 characters.")
	}

	content := NormalizePoemContent(in.Content)
	contentRunes := utf8.RuneCountInString(content)
	if strings.TrimSpace(content) == "" || contentRunes < minContentRunes || contentRunes > maxContentRunes {
		fields["content"] = append(fields["content"], "Must be between 10 and 15000 characters.")
	}

	language := strings.ToLower(strings.TrimSpace(in.Language))
	if language == "" {
		fields["language"] = append(fields["language"], "Language is required.")
	}

	secondary, secErr := normalizeSecondaryLanguages(in.SecondaryLanguages)
	if secErr != "" {
		fields["secondaryLanguages"] = append(fields["secondaryLanguages"], secErr)
	} else if language != "" && slices.Contains(secondary, language) {
		fields["secondaryLanguages"] = append(fields["secondaryLanguages"], "Secondary languages must not include the primary language.")
	}

	tags, tagErr := ValidateHashtags(in.Hashtags)
	if tagErr != "" {
		fields["hashtags"] = append(fields["hashtags"], tagErr)
	}

	if len(fields) > 0 {
		return CleanCreateInput{}, fields
	}
	return CleanCreateInput{
		Title:              title,
		Content:            content,
		Language:           language,
		SecondaryLanguages: secondary,
		Hashtags:           tags,
		Publish:            in.Publish,
	}, nil
}

// ValidateUpdateInput normalizes and validates provided fields for PATCH /api/v1/poems/{poemId}.
func ValidateUpdateInput(in UpdatePoemInput) (CleanUpdateInput, map[string][]string) {
	fields := make(map[string][]string)
	var clean CleanUpdateInput

	if in.Title != nil {
		title := strings.TrimSpace(textnorm.NormalizeNFC(*in.Title))
		titleRunes := utf8.RuneCountInString(title)
		if titleRunes < minTitleRunes || titleRunes > maxTitleRunes {
			fields["title"] = append(fields["title"], "Must be between 1 and 120 characters.")
		} else {
			clean.Title = &title
		}
	}

	if in.Content != nil {
		content := NormalizePoemContent(*in.Content)
		contentRunes := utf8.RuneCountInString(content)
		if strings.TrimSpace(content) == "" || contentRunes < minContentRunes || contentRunes > maxContentRunes {
			fields["content"] = append(fields["content"], "Must be between 10 and 15000 characters.")
		} else {
			clean.Content = &content
		}
	}

	if in.Language != nil {
		language := strings.ToLower(strings.TrimSpace(*in.Language))
		if language == "" {
			fields["language"] = append(fields["language"], "Language must not be empty.")
		} else {
			clean.Language = &language
		}
	}

	if in.SecondaryLanguages != nil {
		secondary, secErr := normalizeSecondaryLanguages(*in.SecondaryLanguages)
		if secErr != "" {
			fields["secondaryLanguages"] = append(fields["secondaryLanguages"], secErr)
		} else {
			clean.SecondaryLanguages = &secondary
		}
	}

	if in.Hashtags != nil {
		tags, tagErr := ValidateHashtags(*in.Hashtags)
		if tagErr != "" {
			fields["hashtags"] = append(fields["hashtags"], tagErr)
		} else {
			clean.Hashtags = &tags
		}
	}

	if len(fields) > 0 {
		return CleanUpdateInput{}, fields
	}
	return clean, nil
}

// BuildSearchText constructs the normalized poems.search_text value from title, content, and hashtags.
func BuildSearchText(lang, title, content string, tags []NormalizedHashtag) string {
	parts := make([]string, 0, 2+len(tags)*2)
	parts = append(parts, title, content)
	for _, tag := range tags {
		if tag.DisplayTag != "" {
			parts = append(parts, tag.DisplayTag)
		}
		if tag.NormalizedTag != "" && tag.NormalizedTag != tag.DisplayTag {
			parts = append(parts, tag.NormalizedTag)
		}
	}
	return textnorm.NormalizeSearch(lang, strings.Join(parts, " "))
}

// PreviewProsodyInput holds request fields for stateless prosody preview.
type PreviewProsodyInput struct {
	Language string
	Content  string
}

// DetectLanguage runs the deterministic Unicode script detector on draft text.
func (s *Service) DetectLanguage(text string) (DetectLanguageDTO, *platform.ErrorResponse) {
	if utf8.RuneCountInString(text) > maxContentRunes {
		return DetectLanguageDTO{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"text": {"Must be at most 15000 characters."},
		})
	}
	det := textnorm.DetectLanguage(text)
	return DetectLanguageDTO{
		Language:   det.Language,
		Confidence: det.Confidence,
		Script:     det.Script,
		Direction:  directionForLanguage(det.Language),
	}, nil
}

// PreviewProsody validates draft text and returns deterministic prosody analysis with zero DB writes.
func (s *Service) PreviewProsody(in PreviewProsodyInput) (prosody.Result, *platform.ErrorResponse) {
	fields := make(map[string][]string)

	lang := strings.ToLower(strings.TrimSpace(in.Language))
	switch lang {
	case "", textnorm.LangEN, textnorm.LangUR, textnorm.LangTR, textnorm.LangBN, textnorm.LangAR:
	default:
		fields["language"] = append(fields["language"], "Must be one of en, ur, tr, bn, ar.")
	}

	content := NormalizePoemContent(in.Content)
	if utf8.RuneCountInString(content) > maxContentRunes {
		fields["content"] = append(fields["content"], "Must be at most 15000 characters.")
	}

	if len(fields) > 0 {
		return prosody.Result{}, platform.ValidationError("One or more fields are invalid.", fields)
	}

	return prosody.Analyze(lang, content), nil
}

// CreatePoem creates a draft poem or publishes it immediately with atomic counters and hashtags.
func (s *Service) CreatePoem(ctx context.Context, principal auth.Principal, in CreatePoemInput) (CreateOrPublishResult, *platform.ErrorResponse) {
	if in.Publish && !principal.EmailVerified {
		return CreateOrPublishResult{}, platform.Forbidden(platform.CodeEmailNotVerified, "Please verify your email address before publishing.")
	}

	clean, fields := ValidateCreateInput(in)
	if len(fields) > 0 {
		return CreateOrPublishResult{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if s.pool == nil || s.queries == nil {
		return CreateOrPublishResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	activeLangs, errResp := s.loadActiveLanguages(ctx)
	if errResp != nil {
		return CreateOrPublishResult{}, errResp
	}
	if errFields := validateActiveLanguageCodes(activeLangs, clean.Language, clean.SecondaryLanguages); len(errFields) > 0 {
		return CreateOrPublishResult{}, platform.ValidationError("One or more fields are invalid.", errFields)
	}

	if clean.Publish && s.limiter != nil {
		if rlErr := s.limiter.Check(ctx, platform.RateLimitPublish, principal.UserID.String()); rlErr != nil {
			return CreateOrPublishResult{}, rlErr
		}
	}

	prosodyBytes, err := marshalProsody(clean.Language, clean.Content)
	if err != nil {
		return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("marshal prosody result: %w", err))
	}
	searchText := BuildSearchText(clean.Language, clean.Title, clean.Content, clean.Hashtags)

	poemID, err := uuid.NewV7()
	if err != nil {
		return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("generate poem id: %w", err))
	}

	status := StatusDraft
	var publishedAt *time.Time
	if clean.Publish {
		status = StatusPublished
		now := s.now().UTC()
		publishedAt = &now
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("begin create poem tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	if _, err := qtx.CreatePoem(ctx, db.CreatePoemParams{
		ID:                 poemID,
		AuthorID:           principal.UserID,
		Title:              clean.Title,
		Content:            clean.Content,
		Language:           clean.Language,
		SecondaryLanguages: clean.SecondaryLanguages,
		Status:             status,
		ProsodyResult:      prosodyBytes,
		SearchText:         searchText,
		PublishedAt:        publishedAt,
	}); err != nil {
		return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("insert poem: %w", err))
	}

	if err := syncPoemHashtags(ctx, qtx, poemID, clean.Hashtags, false); err != nil {
		return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("attach poem hashtags: %w", err))
	}

	var meta *PublishMetaDTO
	if clean.Publish {
		if err := qtx.IncrementUserPoemsCount(ctx, principal.UserID); err != nil {
			return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("increment user poems_count: %w", err))
		}
		added, addErr := maybeAutoAddSelectedLanguage(ctx, qtx, principal.UserID, clean.Language)
		if addErr != nil {
			return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("auto-add selected language: %w", addErr))
		}
		if added {
			meta = &PublishMetaDTO{AddedLanguage: clean.Language}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("commit create poem tx: %w", err))
	}

	dto, errResp := s.loadPoemDTO(ctx, poemID, uuid.NullUUID{UUID: principal.UserID, Valid: true})
	if errResp != nil {
		return CreateOrPublishResult{}, errResp
	}
	return CreateOrPublishResult{Poem: dto, Meta: meta}, nil
}

// GetPoem returns a single poem with author, hashtags, prosody, and optional AI analysis,
// enforcing draft/archived privacy, moderation visibility, suspended author, and bidirectional blocks.
func (s *Service) GetPoem(ctx context.Context, poemID uuid.UUID, viewerID uuid.NullUUID) (PoemDTO, *platform.ErrorResponse) {
	if s.queries == nil {
		return PoemDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	row, err := s.queries.GetPoemDetailByID(ctx, db.GetPoemDetailByIDParams{
		ViewerID: viewerID,
		ID:       poemID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return PoemDTO{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}
	if err != nil {
		return PoemDTO{}, platform.Internal(fmt.Errorf("get poem %s: %w", poemID, err))
	}

	if row.AuthorStatus != "active" || row.IsHidden || row.IsBlocked {
		return PoemDTO{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}
	isOwner := viewerID.Valid && viewerID.UUID == row.AuthorID
	if row.Status != StatusPublished && !isOwner {
		return PoemDTO{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}

	tagRows, err := s.queries.ListHashtagsByPoemID(ctx, poemID)
	if err != nil {
		return PoemDTO{}, platform.Internal(fmt.Errorf("list hashtags for poem %s: %w", poemID, err))
	}
	tags := make([]string, 0, len(tagRows))
	for _, tr := range tagRows {
		tags = append(tags, tr.DisplayTag)
	}

	return s.detailRowToDTO(row, tags), nil
}

// UpdatePoem partially updates an owned poem, recomputes prosody and search_text,
// replaces hashtags if provided, and flags any stored AI analysis as stale.
func (s *Service) UpdatePoem(ctx context.Context, actorID, poemID uuid.UUID, in UpdatePoemInput) (PoemDTO, *platform.ErrorResponse) {
	clean, fields := ValidateUpdateInput(in)
	if len(fields) > 0 {
		return PoemDTO{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if s.pool == nil || s.queries == nil {
		return PoemDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	var activeLangs map[string]struct{}
	if clean.Language != nil || clean.SecondaryLanguages != nil {
		var errResp *platform.ErrorResponse
		activeLangs, errResp = s.loadActiveLanguages(ctx)
		if errResp != nil {
			return PoemDTO{}, errResp
		}
		errFields := make(map[string][]string)
		if clean.Language != nil {
			if _, ok := activeLangs[*clean.Language]; !ok {
				errFields["language"] = []string{"Contains an unsupported or inactive language code."}
			}
		}
		if clean.SecondaryLanguages != nil {
			for _, code := range *clean.SecondaryLanguages {
				if _, ok := activeLangs[code]; !ok {
					errFields["secondaryLanguages"] = []string{"Contains an unsupported or inactive language code."}
					break
				}
			}
		}
		if len(errFields) > 0 {
			return PoemDTO{}, platform.ValidationError("One or more fields are invalid.", errFields)
		}
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return PoemDTO{}, platform.Internal(fmt.Errorf("begin update poem tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	poem, errResp := lockAndCheckOwner(ctx, qtx, actorID, poemID)
	if errResp != nil {
		return PoemDTO{}, errResp
	}

	mergedTitle := poem.Title
	if clean.Title != nil {
		mergedTitle = *clean.Title
	}
	mergedContent := poem.Content
	if clean.Content != nil {
		mergedContent = *clean.Content
	}
	mergedLang := poem.Language
	if clean.Language != nil {
		mergedLang = *clean.Language
	}
	mergedSecondary := slices.Clone(poem.SecondaryLanguages)
	if mergedSecondary == nil {
		mergedSecondary = []string{}
	}
	if clean.SecondaryLanguages != nil {
		mergedSecondary = *clean.SecondaryLanguages
	}

	if slices.Contains(mergedSecondary, mergedLang) {
		return PoemDTO{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"secondaryLanguages": {"Secondary languages must not include the primary language."},
		})
	}

	var tagsForSearch []NormalizedHashtag
	if clean.Hashtags != nil {
		tagsForSearch = *clean.Hashtags
		if err := syncPoemHashtags(ctx, qtx, poem.ID, tagsForSearch, true); err != nil {
			return PoemDTO{}, platform.Internal(fmt.Errorf("replace poem hashtags: %w", err))
		}
	} else {
		existingTags, err := qtx.ListHashtagsByPoemID(ctx, poem.ID)
		if err != nil {
			return PoemDTO{}, platform.Internal(fmt.Errorf("load existing hashtags: %w", err))
		}
		tagsForSearch = make([]NormalizedHashtag, 0, len(existingTags))
		for _, et := range existingTags {
			tagsForSearch = append(tagsForSearch, NormalizedHashtag{
				NormalizedTag: et.NormalizedTag,
				DisplayTag:    et.DisplayTag,
			})
		}
	}

	prosodyBytes, err := marshalProsody(mergedLang, mergedContent)
	if err != nil {
		return PoemDTO{}, platform.Internal(fmt.Errorf("marshal updated prosody: %w", err))
	}
	searchText := BuildSearchText(mergedLang, mergedTitle, mergedContent, tagsForSearch)

	if _, err := qtx.UpdatePoemFields(ctx, db.UpdatePoemFieldsParams{
		ID:                 poem.ID,
		Title:              mergedTitle,
		Content:            mergedContent,
		Language:           mergedLang,
		SecondaryLanguages: mergedSecondary,
		ProsodyResult:      prosodyBytes,
		SearchText:         searchText,
	}); err != nil {
		return PoemDTO{}, platform.Internal(fmt.Errorf("update poem fields: %w", err))
	}

	contentChanged := mergedTitle != poem.Title || mergedContent != poem.Content || mergedLang != poem.Language
	if poem.Status == StatusPublished || contentChanged {
		if err := qtx.MarkPoemAIAnalysisStale(ctx, poem.ID); err != nil {
			return PoemDTO{}, platform.Internal(fmt.Errorf("mark poem ai analysis stale: %w", err))
		}
	}

	if poem.Status == StatusPublished && mergedLang != poem.Language {
		if _, addErr := maybeAutoAddSelectedLanguage(ctx, qtx, actorID, mergedLang); addErr != nil {
			return PoemDTO{}, platform.Internal(fmt.Errorf("auto-add language on published edit: %w", addErr))
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return PoemDTO{}, platform.Internal(fmt.Errorf("commit update poem tx: %w", err))
	}

	return s.loadPoemDTO(ctx, poem.ID, uuid.NullUUID{UUID: actorID, Valid: true})
}

// PublishPoem transitions a draft or archived poem to published, recomputes prosody and search_text,
// increments users.poems_count, and auto-adds the poem language to selected_languages if missing.
func (s *Service) PublishPoem(ctx context.Context, principal auth.Principal, poemID uuid.UUID) (CreateOrPublishResult, *platform.ErrorResponse) {
	if !principal.EmailVerified {
		return CreateOrPublishResult{}, platform.Forbidden(platform.CodeEmailNotVerified, "Please verify your email address before publishing.")
	}
	if s.pool == nil || s.queries == nil {
		return CreateOrPublishResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("begin publish poem tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	poem, errResp := lockAndCheckOwner(ctx, qtx, principal.UserID, poemID)
	if errResp != nil {
		return CreateOrPublishResult{}, errResp
	}

	if poem.Status == StatusPublished {
		return CreateOrPublishResult{}, platform.Conflict("CONFLICT", "Poem is already published.")
	}

	if s.limiter != nil {
		if rlErr := s.limiter.Check(ctx, platform.RateLimitPublish, principal.UserID.String()); rlErr != nil {
			return CreateOrPublishResult{}, rlErr
		}
	}

	existingTags, err := qtx.ListHashtagsByPoemID(ctx, poem.ID)
	if err != nil {
		return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("list hashtags for publish: %w", err))
	}
	tagsForSearch := make([]NormalizedHashtag, 0, len(existingTags))
	for _, et := range existingTags {
		tagsForSearch = append(tagsForSearch, NormalizedHashtag{
			NormalizedTag: et.NormalizedTag,
			DisplayTag:    et.DisplayTag,
		})
	}

	prosodyBytes, err := marshalProsody(poem.Language, poem.Content)
	if err != nil {
		return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("marshal publish prosody: %w", err))
	}
	searchText := BuildSearchText(poem.Language, poem.Title, poem.Content, tagsForSearch)
	now := s.now().UTC()

	if _, err := qtx.PublishPoemRow(ctx, db.PublishPoemRowParams{
		ID:            poem.ID,
		PublishedAt:   &now,
		ProsodyResult: prosodyBytes,
		SearchText:    searchText,
	}); err != nil {
		return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("publish poem row: %w", err))
	}

	if !poem.IsHidden {
		if err := qtx.IncrementUserPoemsCount(ctx, principal.UserID); err != nil {
			return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("increment user poems_count: %w", err))
		}
	}

	var meta *PublishMetaDTO
	added, addErr := maybeAutoAddSelectedLanguage(ctx, qtx, principal.UserID, poem.Language)
	if addErr != nil {
		return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("auto-add selected language: %w", addErr))
	}
	if added {
		meta = &PublishMetaDTO{AddedLanguage: poem.Language}
	}

	if err := tx.Commit(ctx); err != nil {
		return CreateOrPublishResult{}, platform.Internal(fmt.Errorf("commit publish poem tx: %w", err))
	}

	dto, errResp := s.loadPoemDTO(ctx, poem.ID, uuid.NullUUID{UUID: principal.UserID, Valid: true})
	if errResp != nil {
		return CreateOrPublishResult{}, errResp
	}
	return CreateOrPublishResult{Poem: dto, Meta: meta}, nil
}

// UnpublishPoem transitions a published poem back to draft and decrements users.poems_count.
func (s *Service) UnpublishPoem(ctx context.Context, actorID, poemID uuid.UUID) (PoemDTO, *platform.ErrorResponse) {
	return s.transitionOutOfPublished(ctx, actorID, poemID, StatusDraft, "Only published poems can be unpublished.")
}

// ArchivePoem transitions a published poem to archived and decrements users.poems_count.
func (s *Service) ArchivePoem(ctx context.Context, actorID, poemID uuid.UUID) (PoemDTO, *platform.ErrorResponse) {
	return s.transitionOutOfPublished(ctx, actorID, poemID, StatusArchived, "Only published poems can be archived.")
}

func (s *Service) transitionOutOfPublished(ctx context.Context, actorID, poemID uuid.UUID, targetStatus, conflictMsg string) (PoemDTO, *platform.ErrorResponse) {
	if s.pool == nil || s.queries == nil {
		return PoemDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return PoemDTO{}, platform.Internal(fmt.Errorf("begin poem transition tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	poem, errResp := lockAndCheckOwner(ctx, qtx, actorID, poemID)
	if errResp != nil {
		return PoemDTO{}, errResp
	}

	if poem.Status != StatusPublished {
		return PoemDTO{}, platform.Conflict("CONFLICT", conflictMsg)
	}

	if _, err := qtx.UpdatePoemStatus(ctx, db.UpdatePoemStatusParams{
		ID:     poem.ID,
		Status: targetStatus,
	}); err != nil {
		return PoemDTO{}, platform.Internal(fmt.Errorf("update poem status to %s: %w", targetStatus, err))
	}

	if !poem.IsHidden {
		if err := qtx.DecrementUserPoemsCount(ctx, actorID); err != nil {
			return PoemDTO{}, platform.Internal(fmt.Errorf("decrement user poems_count: %w", err))
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return PoemDTO{}, platform.Internal(fmt.Errorf("commit poem transition tx: %w", err))
	}

	return s.loadPoemDTO(ctx, poem.ID, uuid.NullUUID{UUID: actorID, Valid: true})
}

// DeletePoem hard-deletes an owned poem, adjusts affected collection and author poem counts,
// and relies on FK cascades to remove dependent rows.
func (s *Service) DeletePoem(ctx context.Context, actorID, poemID uuid.UUID) *platform.ErrorResponse {
	if s.pool == nil || s.queries == nil {
		return platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return platform.Internal(fmt.Errorf("begin delete poem tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	poem, errResp := lockAndCheckOwner(ctx, qtx, actorID, poemID)
	if errResp != nil {
		return errResp
	}

	if poem.Status == StatusPublished && !poem.IsHidden {
		if err := qtx.DecrementUserPoemsCount(ctx, actorID); err != nil {
			return platform.Internal(fmt.Errorf("decrement user poems_count on delete: %w", err))
		}
	}

	removedCollectionIDs, err := qtx.DeleteCollectionPoemsByPoemID(ctx, poem.ID)
	if err != nil {
		return platform.Internal(fmt.Errorf("delete collection_poems for poem %s: %w", poem.ID, err))
	}
	if len(removedCollectionIDs) > 0 {
		if err := qtx.DecrementCollectionsPoemsCountByIDs(ctx, removedCollectionIDs); err != nil {
			return platform.Internal(fmt.Errorf("decrement collection poems_count: %w", err))
		}
	}

	if err := qtx.DeletePoemByID(ctx, poem.ID); err != nil {
		return platform.Internal(fmt.Errorf("delete poem %s: %w", poem.ID, err))
	}

	if err := tx.Commit(ctx); err != nil {
		return platform.Internal(fmt.Errorf("commit delete poem tx: %w", err))
	}
	return nil
}

// ListMyPoems returns a cursor-paginated list of the authenticated user's own poems.
func (s *Service) ListMyPoems(ctx context.Context, actorID uuid.UUID, in ListMyPoemsInput) (PoemListResult, *platform.ErrorResponse) {
	status := strings.ToLower(strings.TrimSpace(in.Status))
	switch status {
	case "", StatusDraft, StatusPublished, StatusArchived:
	default:
		return PoemListResult{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"status": {"Must be one of draft, published, or archived."},
		})
	}

	limit, errResp := ValidatePageLimit(in.Limit)
	if errResp != nil {
		return PoemListResult{}, errResp
	}

	cursor, errResp := DecodeCursor(in.Cursor)
	if errResp != nil {
		return PoemListResult{}, errResp
	}

	if s.queries == nil {
		return PoemListResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	var cursorTS *time.Time
	var cursorID uuid.NullUUID
	if cursor != nil {
		ts := cursor.Timestamp
		cursorTS = &ts
		cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
	}

	if status == StatusPublished {
		rows, err := s.queries.ListMyPublishedPoems(ctx, db.ListMyPublishedPoemsParams{
			AuthorID:  actorID,
			CursorTs:  cursorTS,
			CursorID:  cursorID,
			PageLimit: limit + 1,
		})
		if err != nil {
			return PoemListResult{}, platform.Internal(fmt.Errorf("list my published poems: %w", err))
		}

		hasMore := len(rows) > int(limit)
		if hasMore {
			rows = rows[:limit]
		}

		poemIDs := make([]uuid.UUID, 0, len(rows))
		for _, r := range rows {
			poemIDs = append(poemIDs, r.ID)
		}
		tagsByPoem, err := s.loadHashtagsMap(ctx, poemIDs)
		if err != nil {
			return PoemListResult{}, platform.Internal(fmt.Errorf("batch load hashtags: %w", err))
		}

		items := make([]PoemDTO, 0, len(rows))
		for _, r := range rows {
			items = append(items, s.buildListPoemDTO(poemRowFields{
				id:                     r.ID,
				authorID:               r.AuthorID,
				authorUsername:         r.AuthorUsername,
				authorDisplayName:      r.AuthorDisplayName,
				authorPrimaryLanguage:  r.AuthorPrimaryLanguage,
				authorAvatarStorageKey: r.AuthorAvatarStorageKey,
				isFollowing:            false,
				title:                  r.Title,
				content:                r.Content,
				language:               r.Language,
				secondaryLanguages:     r.SecondaryLanguages,
				status:                 r.Status,
				prosodyResult:          r.ProsodyResult,
				likesCount:             r.LikesCount,
				commentsCount:          r.CommentsCount,
				repostsCount:           r.RepostsCount,
				isLiked:                r.IsLiked,
				isReposted:             r.IsReposted,
				publishedAt:            r.PublishedAt,
				createdAt:              r.CreatedAt,
				updatedAt:              r.UpdatedAt,
			}, tagsByPoem[r.ID]))
		}

		var nextCursor string
		if hasMore && len(rows) > 0 {
			last := rows[len(rows)-1]
			ts := last.UpdatedAt
			if last.PublishedAt != nil {
				ts = *last.PublishedAt
			}
			nextCursor = EncodeCursor(ts, last.ID)
		}
		return PoemListResult{
			Items:      items,
			Pagination: PaginationDTO{NextCursor: nextCursor, HasMore: hasMore},
		}, nil
	}

	var statusParam pgtype.Text
	if status != "" {
		statusParam = pgtype.Text{String: status, Valid: true}
	}

	rows, err := s.queries.ListMyPoemsByUpdated(ctx, db.ListMyPoemsByUpdatedParams{
		AuthorID:  actorID,
		Status:    statusParam,
		CursorTs:  cursorTS,
		CursorID:  cursorID,
		PageLimit: limit + 1,
	})
	if err != nil {
		return PoemListResult{}, platform.Internal(fmt.Errorf("list my poems: %w", err))
	}

	hasMore := len(rows) > int(limit)
	if hasMore {
		rows = rows[:limit]
	}

	poemIDs := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		poemIDs = append(poemIDs, r.ID)
	}
	tagsByPoem, err := s.loadHashtagsMap(ctx, poemIDs)
	if err != nil {
		return PoemListResult{}, platform.Internal(fmt.Errorf("batch load hashtags: %w", err))
	}

	items := make([]PoemDTO, 0, len(rows))
	for _, r := range rows {
		items = append(items, s.buildListPoemDTO(poemRowFields{
			id:                     r.ID,
			authorID:               r.AuthorID,
			authorUsername:         r.AuthorUsername,
			authorDisplayName:      r.AuthorDisplayName,
			authorPrimaryLanguage:  r.AuthorPrimaryLanguage,
			authorAvatarStorageKey: r.AuthorAvatarStorageKey,
			isFollowing:            false,
			title:                  r.Title,
			content:                r.Content,
			language:               r.Language,
			secondaryLanguages:     r.SecondaryLanguages,
			status:                 r.Status,
			prosodyResult:          r.ProsodyResult,
			likesCount:             r.LikesCount,
			commentsCount:          r.CommentsCount,
			repostsCount:           r.RepostsCount,
			isLiked:                r.IsLiked,
			isReposted:             r.IsReposted,
			publishedAt:            r.PublishedAt,
			createdAt:              r.CreatedAt,
			updatedAt:              r.UpdatedAt,
		}, tagsByPoem[r.ID]))
	}

	var nextCursor string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = EncodeCursor(last.UpdatedAt, last.ID)
	}
	return PoemListResult{
		Items:      items,
		Pagination: PaginationDTO{NextCursor: nextCursor, HasMore: hasMore},
	}, nil
}

// ListUserPoems returns a cursor-paginated list of a user's published, non-hidden poems,
// returning 404 if the user does not exist, is suspended, or is bidirectionally blocked.
func (s *Service) ListUserPoems(ctx context.Context, username string, viewerID uuid.NullUUID, in ListUserPoemsInput) (PoemListResult, *platform.ErrorResponse) {
	limit, errResp := ValidatePageLimit(in.Limit)
	if errResp != nil {
		return PoemListResult{}, errResp
	}

	cursor, errResp := DecodeCursor(in.Cursor)
	if errResp != nil {
		return PoemListResult{}, errResp
	}

	if s.queries == nil {
		return PoemListResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	langFilter := strings.ToLower(strings.TrimSpace(in.Language))
	if langFilter != "" {
		activeLangs, errResp := s.loadActiveLanguages(ctx)
		if errResp != nil {
			return PoemListResult{}, errResp
		}
		if _, ok := activeLangs[langFilter]; !ok {
			return PoemListResult{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
				"language": {"Contains an unsupported or inactive language code."},
			})
		}
	}

	normalizedUsername := strings.ToLower(strings.TrimSpace(username))
	if normalizedUsername == "" {
		return PoemListResult{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}

	profile, err := s.queries.GetPublicProfileByUsername(ctx, db.GetPublicProfileByUsernameParams{
		ViewerID: viewerID,
		Username: normalizedUsername,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return PoemListResult{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}
	if err != nil {
		return PoemListResult{}, platform.Internal(fmt.Errorf("lookup user %q for poems: %w", normalizedUsername, err))
	}
	if profile.IsBlocked {
		return PoemListResult{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}

	var langParam pgtype.Text
	if langFilter != "" {
		langParam = pgtype.Text{String: langFilter, Valid: true}
	}
	var cursorTS *time.Time
	var cursorID uuid.NullUUID
	if cursor != nil {
		ts := cursor.Timestamp
		cursorTS = &ts
		cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
	}

	rows, err := s.queries.ListPublishedPoemsByAuthor(ctx, db.ListPublishedPoemsByAuthorParams{
		ViewerID:  viewerID,
		AuthorID:  profile.ID,
		Language:  langParam,
		CursorTs:  cursorTS,
		CursorID:  cursorID,
		PageLimit: limit + 1,
	})
	if err != nil {
		return PoemListResult{}, platform.Internal(fmt.Errorf("list user poems for %s: %w", profile.ID, err))
	}

	hasMore := len(rows) > int(limit)
	if hasMore {
		rows = rows[:limit]
	}

	poemIDs := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		poemIDs = append(poemIDs, r.ID)
	}
	tagsByPoem, err := s.loadHashtagsMap(ctx, poemIDs)
	if err != nil {
		return PoemListResult{}, platform.Internal(fmt.Errorf("batch load user poem hashtags: %w", err))
	}

	items := make([]PoemDTO, 0, len(rows))
	for _, r := range rows {
		items = append(items, s.buildListPoemDTO(poemRowFields{
			id:                     r.ID,
			authorID:               profile.ID,
			authorUsername:         profile.Username,
			authorDisplayName:      profile.DisplayName,
			authorPrimaryLanguage:  profile.PrimaryLanguage,
			authorAvatarStorageKey: profile.AvatarStorageKey,
			isFollowing:            profile.IsFollowing,
			title:                  r.Title,
			content:                r.Content,
			language:               r.Language,
			secondaryLanguages:     r.SecondaryLanguages,
			status:                 r.Status,
			prosodyResult:          r.ProsodyResult,
			likesCount:             r.LikesCount,
			commentsCount:          r.CommentsCount,
			repostsCount:           r.RepostsCount,
			isLiked:                r.IsLiked,
			isReposted:             r.IsReposted,
			publishedAt:            r.PublishedAt,
			createdAt:              r.CreatedAt,
			updatedAt:              r.UpdatedAt,
		}, tagsByPoem[r.ID]))
	}

	var nextCursor string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		ts := last.UpdatedAt
		if last.PublishedAt != nil {
			ts = *last.PublishedAt
		}
		nextCursor = EncodeCursor(ts, last.ID)
	}
	return PoemListResult{
		Items:      items,
		Pagination: PaginationDTO{NextCursor: nextCursor, HasMore: hasMore},
	}, nil
}

func (s *Service) loadPoemDTO(ctx context.Context, poemID uuid.UUID, viewerID uuid.NullUUID) (PoemDTO, *platform.ErrorResponse) {
	row, err := s.queries.GetPoemDetailByID(ctx, db.GetPoemDetailByIDParams{
		ViewerID: viewerID,
		ID:       poemID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return PoemDTO{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}
	if err != nil {
		return PoemDTO{}, platform.Internal(fmt.Errorf("reload poem %s: %w", poemID, err))
	}
	tagRows, err := s.queries.ListHashtagsByPoemID(ctx, poemID)
	if err != nil {
		return PoemDTO{}, platform.Internal(fmt.Errorf("reload hashtags for poem %s: %w", poemID, err))
	}
	tags := make([]string, 0, len(tagRows))
	for _, tr := range tagRows {
		tags = append(tags, tr.DisplayTag)
	}
	return s.detailRowToDTO(row, tags), nil
}

func (s *Service) loadActiveLanguages(ctx context.Context) (map[string]struct{}, *platform.ErrorResponse) {
	rows, err := s.queries.ListActiveLanguages(ctx)
	if err != nil {
		return nil, platform.Internal(fmt.Errorf("list active languages: %w", err))
	}
	set := make(map[string]struct{}, len(rows))
	for _, r := range rows {
		set[r.Code] = struct{}{}
	}
	return set, nil
}

func (s *Service) loadHashtagsMap(ctx context.Context, poemIDs []uuid.UUID) (map[uuid.UUID][]string, error) {
	result := make(map[uuid.UUID][]string, len(poemIDs))
	if len(poemIDs) == 0 {
		return result, nil
	}
	rows, err := s.queries.ListHashtagsByPoemIDs(ctx, poemIDs)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		result[r.PoemID] = append(result[r.PoemID], r.DisplayTag)
	}
	return result, nil
}

type poemRowFields struct {
	id                     uuid.UUID
	authorID               uuid.UUID
	authorUsername         string
	authorDisplayName      string
	authorPrimaryLanguage  string
	authorAvatarStorageKey string
	isFollowing            bool
	title                  string
	content                string
	language               string
	secondaryLanguages     []string
	status                 string
	prosodyResult          []byte
	likesCount             int32
	commentsCount          int32
	repostsCount           int32
	isLiked                bool
	isReposted             bool
	publishedAt            *time.Time
	createdAt              time.Time
	updatedAt              time.Time
}

func (s *Service) buildListPoemDTO(row poemRowFields, tags []string) PoemDTO {
	sec := slices.Clone(row.secondaryLanguages)
	if sec == nil {
		sec = []string{}
	}
	if tags == nil {
		tags = []string{}
	}
	return PoemDTO{
		ID: row.id,
		Author: PoemAuthorDTO{
			ID:              row.authorID,
			Username:        row.authorUsername,
			DisplayName:     row.authorDisplayName,
			AvatarURL:       s.optionalMediaURL(row.authorAvatarStorageKey),
			PrimaryLanguage: row.authorPrimaryLanguage,
			IsFollowing:     row.isFollowing,
		},
		Title:              row.title,
		Content:            row.content,
		Language:           row.language,
		SecondaryLanguages: sec,
		Hashtags:           tags,
		Status:             row.status,
		ProsodyResult:      unmarshalProsody(row.prosodyResult),
		LikesCount:         row.likesCount,
		CommentsCount:      row.commentsCount,
		RepostsCount:       row.repostsCount,
		IsLiked:            row.isLiked,
		IsReposted:         row.isReposted,
		PublishedAt:        row.publishedAt,
		CreatedAt:          row.createdAt,
		UpdatedAt:          row.updatedAt,
	}
}

func (s *Service) detailRowToDTO(row db.GetPoemDetailByIDRow, tags []string) PoemDTO {
	dto := s.buildListPoemDTO(poemRowFields{
		id:                     row.ID,
		authorID:               row.AuthorID,
		authorUsername:         row.AuthorUsername,
		authorDisplayName:      row.AuthorDisplayName,
		authorPrimaryLanguage:  row.AuthorPrimaryLanguage,
		authorAvatarStorageKey: row.AuthorAvatarStorageKey,
		isFollowing:            row.IsFollowing,
		title:                  row.Title,
		content:                row.Content,
		language:               row.Language,
		secondaryLanguages:     row.SecondaryLanguages,
		status:                 row.Status,
		prosodyResult:          row.ProsodyResult,
		likesCount:             row.LikesCount,
		commentsCount:          row.CommentsCount,
		repostsCount:           row.RepostsCount,
		isLiked:                row.IsLiked,
		isReposted:             row.IsReposted,
		publishedAt:            row.PublishedAt,
		createdAt:              row.CreatedAt,
		updatedAt:              row.UpdatedAt,
	}, tags)

	if row.AiJobID.Valid && len(row.AiResult) > 0 && row.AiAnalyzedAt != nil {
		var payload storedAIAnalysisPayload
		if err := json.Unmarshal(row.AiResult, &payload); err == nil {
			themes := payload.Themes
			if themes == nil {
				themes = []string{}
			}
			dto.AIAnalysis = &PoemAIAnalysisDTO{
				Form:          payload.Form,
				Style:         payload.Style,
				Themes:        themes,
				RhymeScheme:   payload.RhymeScheme,
				Meter:         payload.Meter,
				StanzaPattern: payload.StanzaPattern,
				Insights:      payload.Insights,
				IsStale:       row.AiIsStale,
				AnalyzedAt:    *row.AiAnalyzedAt,
			}
		}
	}
	return dto
}

func (s *Service) optionalMediaURL(storageKey string) *string {
	u := auth.BuildMediaURL(s.s3PublicBaseURL, storageKey)
	if u == "" {
		return nil
	}
	return &u
}

func lockAndCheckOwner(ctx context.Context, qtx *db.Queries, actorID, poemID uuid.UUID) (db.Poem, *platform.ErrorResponse) {
	poem, err := qtx.GetPoemByIDForUpdate(ctx, poemID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Poem{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}
	if err != nil {
		return db.Poem{}, platform.Internal(fmt.Errorf("lock poem %s: %w", poemID, err))
	}
	if poem.AuthorID != actorID {
		if poem.Status != StatusPublished || poem.IsHidden {
			return db.Poem{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
		}
		author, authorErr := qtx.GetUserByID(ctx, poem.AuthorID)
		if errors.Is(authorErr, pgx.ErrNoRows) || (authorErr == nil && author.Status != "active") {
			return db.Poem{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
		}
		if authorErr != nil {
			return db.Poem{}, platform.Internal(fmt.Errorf("lookup poem author %s: %w", poem.AuthorID, authorErr))
		}
		blocked, blockErr := qtx.IsBlockedBetween(ctx, db.IsBlockedBetweenParams{
			BlockerID: actorID,
			BlockedID: poem.AuthorID,
		})
		if blockErr != nil {
			return db.Poem{}, platform.Internal(fmt.Errorf("check block for poem %s: %w", poemID, blockErr))
		}
		if blocked {
			return db.Poem{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
		}
		return db.Poem{}, platform.Forbidden(platform.CodeForbidden, "You do not own this poem.")
	}
	return poem, nil
}

func syncPoemHashtags(ctx context.Context, qtx *db.Queries, poemID uuid.UUID, tags []NormalizedHashtag, replace bool) error {
	if replace {
		if err := qtx.DeletePoemHashtags(ctx, poemID); err != nil {
			return err
		}
	}
	for _, tag := range tags {
		tagID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		var hashtagID uuid.UUID
		inserted, err := qtx.UpsertHashtag(ctx, db.UpsertHashtagParams{
			ID:            tagID,
			NormalizedTag: tag.NormalizedTag,
			DisplayTag:    tag.DisplayTag,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			existing, lookupErr := qtx.GetHashtagByNormalizedTag(ctx, tag.NormalizedTag)
			if lookupErr != nil {
				return lookupErr
			}
			hashtagID = existing.ID
		} else if err != nil {
			return err
		} else {
			hashtagID = inserted.ID
		}
		if err := qtx.InsertPoemHashtag(ctx, db.InsertPoemHashtagParams{
			PoemID:    poemID,
			HashtagID: hashtagID,
		}); err != nil {
			return err
		}
	}
	return nil
}

func maybeAutoAddSelectedLanguage(ctx context.Context, qtx *db.Queries, userID uuid.UUID, language string) (bool, error) {
	_, err := qtx.AppendUserSelectedLanguage(ctx, db.AppendUserSelectedLanguageParams{
		Language: language,
		UserID:   userID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func normalizeSecondaryLanguages(raw []string) ([]string, string) {
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, entry := range raw {
		code := strings.ToLower(strings.TrimSpace(entry))
		if code == "" {
			return nil, "Each secondary language must be a valid language code."
		}
		if _, dup := seen[code]; dup {
			continue
		}
		seen[code] = struct{}{}
		out = append(out, code)
	}
	if len(out) > maxSecondary {
		return nil, "Must contain at most 2 secondary languages."
	}
	return out, ""
}

func validateActiveLanguageCodes(active map[string]struct{}, primary string, secondary []string) map[string][]string {
	fields := make(map[string][]string)
	if _, ok := active[primary]; !ok {
		fields["language"] = []string{"Contains an unsupported or inactive language code."}
	}
	for _, code := range secondary {
		if _, ok := active[code]; !ok {
			fields["secondaryLanguages"] = []string{"Contains an unsupported or inactive language code."}
			break
		}
	}
	return fields
}

func marshalProsody(lang, content string) ([]byte, error) {
	res := prosody.Analyze(lang, content)
	return json.Marshal(res)
}

func unmarshalProsody(raw []byte) *prosody.Result {
	if len(raw) == 0 {
		return nil
	}
	var res prosody.Result
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil
	}
	return &res
}

func directionForLanguage(lang string) string {
	switch lang {
	case textnorm.LangUR, textnorm.LangAR:
		return "rtl"
	default:
		return "ltr"
	}
}

func lowerDisplayTag(s string) string {
	for _, r := range s {
		switch r {
		case 'ğ', 'Ğ', 'ş', 'Ş', 'ı', 'İ', 'ç', 'Ç', 'ö', 'Ö', 'ü', 'Ü':
			return textnorm.LowerTurkish(s)
		}
	}
	return strings.ToLower(s)
}
