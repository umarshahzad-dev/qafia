package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/poems"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

const (
	jobStatusQueued     = "queued"
	jobStatusProcessing = "processing"
	jobStatusCompleted  = "completed"
	jobStatusFailed     = "failed"

	defaultLength    = "medium"
	minTopicRunes    = 3
	maxTopicRunes    = 300
	maxStyleRunes    = 60
	maxMoodRunes     = 60
	providerGemini   = "gemini"
	errCodeQueueFail = "AI_QUEUE_UNAVAILABLE"
)

// PoemAnalysisResponseDTO represents either a cached poem analysis (HTTP 200) or a queued AI job (HTTP 202).
type PoemAnalysisResponseDTO struct {
	Cached   bool                     `json:"cached"`
	Analysis *poems.PoemAIAnalysisDTO `json:"analysis,omitempty"`
	Job      *JobDTO                  `json:"job,omitempty"`
}

// JobDTO represents an asynchronous AI job and its validated output or safe error state.
type JobDTO struct {
	ID           uuid.UUID                `json:"id"`
	PoemID       *uuid.UUID               `json:"poemId,omitempty"`
	JobType      string                   `json:"jobType" enum:"analysis,generate"`
	Status       string                   `json:"status" enum:"queued,processing,completed,failed"`
	Analysis     *poems.PoemAIAnalysisDTO `json:"analysis,omitempty"`
	Draft        *GeneratedDraftDTO       `json:"draft,omitempty"`
	ErrorCode    *string                  `json:"errorCode,omitempty"`
	ErrorMessage *string                  `json:"errorMessage,omitempty"`
	CreatedAt    time.Time                `json:"createdAt"`
	CompletedAt  *time.Time               `json:"completedAt,omitempty"`
}

// JobListResult bundles paginated AI jobs with the user's current daily quota summary.
type JobListResult struct {
	Items      []JobDTO
	Quota      QuotaSummaryDTO
	Pagination platform.PaginationDTO
}

type analysisRequestPayload struct {
	PoemID   uuid.UUID `json:"poemId"`
	Language string    `json:"language"`
}

// Service implements AI job submission, cached analysis lookup, quota enforcement, and job history queries.
type Service struct {
	pool     *pgxpool.Pool
	queries  db.Querier
	redis    *redis.Client
	enqueuer platform.TaskEnqueuer
	model    string
	logger   *slog.Logger
	now      func() time.Time
}

// NewService constructs an AI Service.
func NewService(
	pool *pgxpool.Pool,
	queries db.Querier,
	redisClient *redis.Client,
	enqueuer platform.TaskEnqueuer,
	model string,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = platform.NewLogger(nil)
	}
	trimmedModel := strings.TrimSpace(model)
	if trimmedModel == "" {
		trimmedModel = defaultGeminiModel
	}
	return &Service{
		pool:     pool,
		queries:  queries,
		redis:    redisClient,
		enqueuer: enqueuer,
		model:    trimmedModel,
		logger:   logger,
		now:      time.Now,
	}
}

// WithClock overrides the clock used for UTC daily quota calculations (used in tests).
func (s *Service) WithClock(now func() time.Time) {
	if s != nil && now != nil {
		s.now = now
	}
}

// RequestPoemAnalysis returns a fresh cached literary analysis (200) or queues a new async analysis job (202).
func (s *Service) RequestPoemAnalysis(ctx context.Context, actorID, poemID uuid.UUID) (PoemAnalysisResponseDTO, *platform.ErrorResponse) {
	if s == nil || s.pool == nil || s.queries == nil || s.redis == nil || s.enqueuer == nil {
		return PoemAnalysisResponseDTO{}, platform.ServiceUnavailable("AI service unavailable.")
	}

	poem, err := s.queries.GetPoemForAIAnalysis(ctx, db.GetPoemForAIAnalysisParams{
		PoemID:  poemID,
		ActorID: actorID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return PoemAnalysisResponseDTO{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}
	if err != nil {
		return PoemAnalysisResponseDTO{}, platform.Internal(fmt.Errorf("get poem %s for ai analysis: %w", poemID, err))
	}

	cached, err := s.queries.GetFreshPoemAIAnalysis(ctx, poem.ID)
	if err == nil {
		var result AnalysisResult
		if unmarshalErr := json.Unmarshal(cached.Result, &result); unmarshalErr == nil {
			dto := analysisResultToPoemDTO(result, cached.IsStale, cached.AnalyzedAt)
			return PoemAnalysisResponseDTO{
				Cached:   true,
				Analysis: &dto,
			}, nil
		}
		s.logger.Warn("ai_cached_analysis_corrupt", "poem_id", poem.ID.String(), "error", "unmarshal failed")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return PoemAnalysisResponseDTO{}, platform.Internal(fmt.Errorf("get fresh poem ai analysis %s: %w", poem.ID, err))
	}

	reqPayload, err := json.Marshal(analysisRequestPayload{
		PoemID:   poem.ID,
		Language: poem.Language,
	})
	if err != nil {
		return PoemAnalysisResponseDTO{}, platform.Internal(fmt.Errorf("marshal analysis request payload: %w", err))
	}

	jobRow, errResp := s.submitJob(ctx, actorID, uuid.NullUUID{UUID: poem.ID, Valid: true}, JobTypeAnalysis, reqPayload)
	if errResp != nil {
		return PoemAnalysisResponseDTO{}, errResp
	}

	jobDTO := aiJobRowToDTO(jobRow)
	return PoemAnalysisResponseDTO{
		Cached: false,
		Job:    &jobDTO,
	}, nil
}

// RequestDraftGeneration validates prompt parameters, enforces locks/quotas, and queues an async draft job.
func (s *Service) RequestDraftGeneration(ctx context.Context, actorID uuid.UUID, in GenerateRequest) (JobDTO, *platform.ErrorResponse) {
	if s == nil || s.pool == nil || s.queries == nil || s.redis == nil || s.enqueuer == nil {
		return JobDTO{}, platform.ServiceUnavailable("AI service unavailable.")
	}

	clean, errResp := s.validateGenerateInput(ctx, in)
	if errResp != nil {
		return JobDTO{}, errResp
	}

	reqPayload, err := json.Marshal(clean)
	if err != nil {
		return JobDTO{}, platform.Internal(fmt.Errorf("marshal generate request payload: %w", err))
	}

	jobRow, errResp := s.submitJob(ctx, actorID, uuid.NullUUID{}, JobTypeGenerate, reqPayload)
	if errResp != nil {
		return JobDTO{}, errResp
	}

	return aiJobRowToDTO(jobRow), nil
}

// GetJob returns a single AI job owned by actorID (or 404 NOT_FOUND if missing or owned by another user).
func (s *Service) GetJob(ctx context.Context, actorID, jobID uuid.UUID) (JobDTO, *platform.ErrorResponse) {
	if s == nil || s.queries == nil {
		return JobDTO{}, platform.ServiceUnavailable("AI service unavailable.")
	}

	row, err := s.queries.GetAIJobByIDForUser(ctx, db.GetAIJobByIDForUserParams{
		ID:     jobID,
		UserID: actorID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return JobDTO{}, platform.NotFound(platform.CodeNotFound, "AI job not found.")
	}
	if err != nil {
		return JobDTO{}, platform.Internal(fmt.Errorf("get ai job %s: %w", jobID, err))
	}

	return aiJobRowToDTO(row), nil
}

// ListJobs returns cursor-paginated AI jobs for actorID alongside their current UTC daily quota summary.
func (s *Service) ListJobs(ctx context.Context, actorID uuid.UUID, limit int, cursorRaw string) (JobListResult, *platform.ErrorResponse) {
	if s == nil || s.queries == nil || s.redis == nil {
		return JobListResult{}, platform.ServiceUnavailable("AI service unavailable.")
	}

	pageLimit, errResp := platform.ValidatePageLimit(limit)
	if errResp != nil {
		return JobListResult{}, errResp
	}
	cursor, errResp := platform.DecodeCursor(cursorRaw)
	if errResp != nil {
		return JobListResult{}, errResp
	}

	var cursorTS *time.Time
	var cursorID uuid.NullUUID
	if cursor != nil {
		ts := cursor.Timestamp
		cursorTS = &ts
		cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
	}

	rows, err := s.queries.ListAIJobsByUser(ctx, db.ListAIJobsByUserParams{
		UserID:    actorID,
		CursorTs:  cursorTS,
		CursorID:  cursorID,
		PageLimit: pageLimit + 1,
	})
	if err != nil {
		return JobListResult{}, platform.Internal(fmt.Errorf("list ai jobs: %w", err))
	}

	hasMore := len(rows) > int(pageLimit)
	if hasMore {
		rows = rows[:int(pageLimit)]
	}

	items := make([]JobDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, aiJobRowToDTO(row))
	}

	var nextCursor string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = platform.EncodeCursor(last.CreatedAt, last.ID)
	}

	quota, err := newQuotaStore(s.redis, s.now).summary(ctx, actorID)
	if err != nil {
		return JobListResult{}, platform.ServiceUnavailable("AI quota service unavailable.")
	}

	return JobListResult{
		Items: items,
		Quota: quota,
		Pagination: platform.PaginationDTO{
			NextCursor: nextCursor,
			HasMore:    hasMore,
		},
	}, nil
}

func (s *Service) submitJob(
	ctx context.Context,
	actorID uuid.UUID,
	poemID uuid.NullUUID,
	jobType string,
	reqPayload []byte,
) (db.AiJob, *platform.ErrorResponse) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.AiJob{}, platform.Internal(fmt.Errorf("begin ai job tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	if err := qtx.AcquireUserAIJobLock(ctx, actorID); err != nil {
		return db.AiJob{}, platform.Internal(fmt.Errorf("acquire ai job lock: %w", err))
	}

	hasActive, err := qtx.HasActiveAIJob(ctx, actorID)
	if err != nil {
		return db.AiJob{}, platform.Internal(fmt.Errorf("check active ai job: %w", err))
	}
	if hasActive {
		return db.AiJob{}, platform.Conflict(platform.CodeAIJobInProgress, "You already have an AI job in progress.")
	}

	qs := newQuotaStore(s.redis, s.now)
	allowed, retryAfter, usedAt, err := qs.consume(ctx, actorID, jobType)
	if err != nil {
		s.logger.Warn("ai_quota_check_failed", "user_id", actorID.String(), "job_type", jobType, "error", err)
		return db.AiJob{}, platform.ServiceUnavailable("AI quota service is temporarily unavailable.")
	}
	if !allowed {
		msg := "Daily AI analysis limit reached (10/day)."
		if jobType == JobTypeGenerate {
			msg = "Daily AI draft generation limit reached (5/day)."
		}
		return db.AiJob{}, platform.AIQuotaExceeded(msg, retryAfter)
	}

	releaseQuota := func() {
		if relErr := qs.release(context.Background(), actorID, jobType, usedAt); relErr != nil {
			s.logger.Warn("ai_quota_release_failed", "user_id", actorID.String(), "job_type", jobType, "error", relErr)
		}
	}

	jobID, err := uuid.NewV7()
	if err != nil {
		releaseQuota()
		return db.AiJob{}, platform.Internal(fmt.Errorf("generate ai job uuid: %w", err))
	}

	jobRow, err := qtx.InsertAIJob(ctx, db.InsertAIJobParams{
		ID:             jobID,
		UserID:         actorID,
		PoemID:         poemID,
		JobType:        jobType,
		RequestPayload: reqPayload,
		Provider:       providerGemini,
		Model:          s.model,
	})
	if err != nil {
		releaseQuota()
		return db.AiJob{}, platform.Internal(fmt.Errorf("insert ai job: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		releaseQuota()
		return db.AiJob{}, platform.Internal(fmt.Errorf("commit ai job tx: %w", err))
	}

	var enqErr error
	if jobType == JobTypeAnalysis {
		enqErr = s.enqueuer.EnqueueAIAnalysis(ctx, jobRow.ID)
	} else {
		enqErr = s.enqueuer.EnqueueAIGenerate(ctx, jobRow.ID)
	}
	if enqErr != nil {
		s.logger.Error("ai_job_enqueue_failed", "job_id", jobRow.ID.String(), "job_type", jobType, "error", enqErr)
		releaseQuota()
		_, _ = s.queries.FailAIJob(context.Background(), db.FailAIJobParams{
			ID:           jobRow.ID,
			ErrorCode:    pgtype.Text{String: errCodeQueueFail, Valid: true},
			ErrorMessage: pgtype.Text{String: "Unable to queue AI job. Please try again.", Valid: true},
		})
		return db.AiJob{}, platform.ServiceUnavailable("Unable to queue AI job. Please try again.")
	}

	return jobRow, nil
}

func (s *Service) validateGenerateInput(ctx context.Context, in GenerateRequest) (GenerateRequest, *platform.ErrorResponse) {
	fields := make(map[string][]string)

	topic := strings.TrimSpace(textnorm.NormalizeNFC(in.Topic))
	if count := utf8.RuneCountInString(topic); count < minTopicRunes || count > maxTopicRunes {
		fields["topic"] = append(fields["topic"], "Topic must be between 3 and 300 characters.")
	}

	lang := strings.ToLower(strings.TrimSpace(in.Language))
	if lang == "" {
		fields["language"] = append(fields["language"], "Language is required.")
	} else {
		langRow, err := s.queries.GetLanguageByCode(ctx, lang)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !langRow.IsActive) {
			fields["language"] = append(fields["language"], "Unsupported or inactive language code.")
		} else if err != nil {
			return GenerateRequest{}, platform.Internal(fmt.Errorf("lookup language %q: %w", lang, err))
		}
	}

	style := strings.TrimSpace(textnorm.NormalizeNFC(in.Style))
	if utf8.RuneCountInString(style) > maxStyleRunes {
		fields["style"] = append(fields["style"], "Style must be 60 characters or fewer.")
	}

	mood := strings.TrimSpace(textnorm.NormalizeNFC(in.Mood))
	if utf8.RuneCountInString(mood) > maxMoodRunes {
		fields["mood"] = append(fields["mood"], "Mood must be 60 characters or fewer.")
	}

	length := strings.ToLower(strings.TrimSpace(in.Length))
	if length == "" {
		length = defaultLength
	}
	switch length {
	case "short", "medium", "long":
	default:
		fields["length"] = append(fields["length"], "Length must be one of short, medium, or long.")
	}

	if len(fields) > 0 {
		return GenerateRequest{}, platform.ValidationError("One or more fields are invalid.", fields)
	}

	return GenerateRequest{
		Topic:    topic,
		Language: lang,
		Style:    style,
		Mood:     mood,
		Length:   length,
	}, nil
}

func aiJobRowToDTO(row db.AiJob) JobDTO {
	dto := JobDTO{
		ID:          row.ID,
		JobType:     row.JobType,
		Status:      row.Status,
		CreatedAt:   row.CreatedAt,
		CompletedAt: row.CompletedAt,
	}
	if row.PoemID.Valid {
		id := row.PoemID.UUID
		dto.PoemID = &id
	}
	if row.ErrorCode.Valid && row.ErrorCode.String != "" {
		code := row.ErrorCode.String
		dto.ErrorCode = &code
	}
	if row.ErrorMessage.Valid && row.ErrorMessage.String != "" {
		msg := row.ErrorMessage.String
		dto.ErrorMessage = &msg
	}

	if row.Status == jobStatusCompleted && len(row.ResultPayload) > 0 {
		switch row.JobType {
		case JobTypeAnalysis:
			var res AnalysisResult
			if err := json.Unmarshal(row.ResultPayload, &res); err == nil {
				ts := row.CreatedAt
				if row.CompletedAt != nil {
					ts = *row.CompletedAt
				}
				analysis := analysisResultToPoemDTO(res, false, ts)
				dto.Analysis = &analysis
			}
		case JobTypeGenerate:
			var draft GeneratedDraftDTO
			if err := json.Unmarshal(row.ResultPayload, &draft); err == nil {
				dto.Draft = &draft
			}
		}
	}

	return dto
}

func analysisResultToPoemDTO(res AnalysisResult, isStale bool, analyzedAt time.Time) poems.PoemAIAnalysisDTO {
	themes := res.Themes
	if themes == nil {
		themes = []string{}
	}
	return poems.PoemAIAnalysisDTO{
		Form:          res.Form,
		Style:         res.Style,
		Themes:        themes,
		RhymeScheme:   res.RhymeScheme,
		Meter:         res.Meter,
		StanzaPattern: res.StanzaPattern,
		Insights:      res.Insights,
		IsStale:       isStale,
		AnalyzedAt:    analyzedAt,
	}
}
