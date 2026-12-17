package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/notifications"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

const (
	sseEventAIJobCompleted = "ai_job_completed"
	errCodePoemUnavailable = "POEM_NOT_FOUND"
	errCodeInternalFailure = "AI_PROCESSING_FAILED"
)

// JobCompletedEventPayload is the JSON payload published on SSE `event: ai_job_completed`.
type JobCompletedEventPayload struct {
	JobID   uuid.UUID  `json:"jobId"`
	JobType string     `json:"jobType"`
	Status  string     `json:"status"`
	PoemID  *uuid.UUID `json:"poemId,omitempty"`
}

// Worker executes queued AI analysis and draft generation tasks via Provider.
type Worker struct {
	pool      *pgxpool.Pool
	queries   db.Querier
	provider  Provider
	sseBroker *platform.SSEBroker
	notifier  notifications.Emitter
	logger    *slog.Logger
}

// NewWorker constructs an AI background task Worker.
func NewWorker(
	pool *pgxpool.Pool,
	queries db.Querier,
	provider Provider,
	sseBroker *platform.SSEBroker,
	notifier notifications.Emitter,
	logger *slog.Logger,
) *Worker {
	if logger == nil {
		logger = platform.NewLogger(nil)
	}
	return &Worker{
		pool:      pool,
		queries:   queries,
		provider:  provider,
		sseBroker: sseBroker,
		notifier:  notifier,
		logger:    logger,
	}
}

// HandleAnalysisTask executes an async `ai:analysis` job, persists `poem_ai_analyses`, and emits SSE + notification events.
func (w *Worker) HandleAnalysisTask(ctx context.Context, jobID uuid.UUID) error {
	if w == nil || w.pool == nil || w.queries == nil || w.provider == nil {
		return errors.New("ai worker is not initialized")
	}

	job, skip, err := w.claimJob(ctx, jobID)
	if err != nil {
		return err
	}
	if skip {
		return nil
	}

	if !job.PoemID.Valid {
		return w.failPermanently(ctx, job, errCodeInvalidRequest, "Analysis job is missing target poem.", errors.New("missing poem_id"))
	}

	poem, err := w.queries.GetPoemForAIWorker(ctx, job.PoemID.UUID)
	if errors.Is(err, pgx.ErrNoRows) {
		return w.failPermanently(ctx, job, errCodePoemUnavailable, "Poem is no longer available for analysis.", err)
	}
	if err != nil {
		return w.handleTaskError(ctx, job, err)
	}

	result, usage, err := w.provider.AnalyzePoem(ctx, AnalysisRequest{
		PoemID:   poem.ID,
		Title:    poem.Title,
		Content:  poem.Content,
		Language: poem.Language,
	})
	if err != nil {
		return w.handleTaskError(ctx, job, err)
	}

	resultJSON, err := json.Marshal(result)
	if err != nil {
		return w.handleTaskError(ctx, job, fmt.Errorf("marshal analysis result: %w", err))
	}

	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return w.handleTaskError(ctx, job, fmt.Errorf("begin complete analysis tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	completed, err := qtx.CompleteAIJob(ctx, db.CompleteAIJobParams{
		ID:               job.ID,
		ResultPayload:    resultJSON,
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
	})
	if err != nil {
		return w.handleTaskError(ctx, job, fmt.Errorf("complete ai job %s: %w", job.ID, err))
	}

	if _, err := qtx.UpsertPoemAIAnalysis(ctx, db.UpsertPoemAIAnalysisParams{
		PoemID: poem.ID,
		JobID:  job.ID,
		Result: resultJSON,
	}); err != nil {
		return w.handleTaskError(ctx, job, fmt.Errorf("upsert poem ai analysis %s: %w", poem.ID, err))
	}

	if err := tx.Commit(ctx); err != nil {
		return w.handleTaskError(ctx, job, fmt.Errorf("commit analysis job %s: %w", job.ID, err))
	}

	w.emitCompletionSideEffects(ctx, completed, &poem.ID, &poem.Title)
	return nil
}

// HandleGenerateTask executes an async `ai:generate` job, stores the validated draft, and emits SSE + notification events.
func (w *Worker) HandleGenerateTask(ctx context.Context, jobID uuid.UUID) error {
	if w == nil || w.pool == nil || w.queries == nil || w.provider == nil {
		return errors.New("ai worker is not initialized")
	}

	job, skip, err := w.claimJob(ctx, jobID)
	if err != nil {
		return err
	}
	if skip {
		return nil
	}

	var req GenerateRequest
	if err := json.Unmarshal(job.RequestPayload, &req); err != nil {
		return w.failPermanently(ctx, job, errCodeInvalidRequest, "Generation job request payload is invalid.", err)
	}

	draft, usage, err := w.provider.GeneratePoem(ctx, req)
	if err != nil {
		return w.handleTaskError(ctx, job, err)
	}

	resultJSON, err := json.Marshal(draft)
	if err != nil {
		return w.handleTaskError(ctx, job, fmt.Errorf("marshal draft result: %w", err))
	}

	completed, err := w.queries.CompleteAIJob(ctx, db.CompleteAIJobParams{
		ID:               job.ID,
		ResultPayload:    resultJSON,
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
	})
	if err != nil {
		return w.handleTaskError(ctx, job, fmt.Errorf("complete generate job %s: %w", job.ID, err))
	}

	w.emitCompletionSideEffects(ctx, completed, nil, nil)
	return nil
}

func (w *Worker) claimJob(ctx context.Context, jobID uuid.UUID) (db.AiJob, bool, error) {
	job, err := w.queries.MarkAIJobProcessing(ctx, jobID)
	if err == nil {
		return job, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return db.AiJob{}, false, fmt.Errorf("mark ai job processing %s: %w", jobID, err)
	}

	existing, lookupErr := w.queries.GetAIJobByID(ctx, jobID)
	if errors.Is(lookupErr, pgx.ErrNoRows) {
		return db.AiJob{}, true, nil
	}
	if lookupErr != nil {
		return db.AiJob{}, false, fmt.Errorf("get ai job %s: %w", jobID, lookupErr)
	}
	if existing.Status == jobStatusCompleted || existing.Status == jobStatusFailed {
		return db.AiJob{}, true, nil
	}
	return db.AiJob{}, false, fmt.Errorf("unexpected ai job state %s for %s", existing.Status, jobID)
}

func (w *Worker) handleTaskError(ctx context.Context, job db.AiJob, err error) error {
	code, msg, retryable := classifyWorkerError(err)
	permanent := !retryable || errors.Is(err, asynq.SkipRetry)
	finalAttempt := isFinalAttempt(ctx)

	if !permanent && !finalAttempt {
		w.logger.Warn("ai_job_retry_scheduled",
			"job_id", job.ID.String(),
			"job_type", job.JobType,
			"error_code", code,
			"error", err,
		)
		return err
	}

	failedJob, failErr := w.queries.FailAIJob(context.Background(), db.FailAIJobParams{
		ID:           job.ID,
		ErrorCode:    pgtype.Text{String: code, Valid: true},
		ErrorMessage: pgtype.Text{String: msg, Valid: true},
	})
	if failErr != nil {
		w.logger.Error("ai_job_fail_persist_error", "job_id", job.ID.String(), "error", failErr)
	} else {
		w.publishSSECompletion(context.Background(), failedJob)
	}

	w.logger.Error("ai_job_failed",
		"job_id", job.ID.String(),
		"job_type", job.JobType,
		"error_code", code,
		"permanent", permanent,
		"error", err,
	)

	if permanent && !errors.Is(err, asynq.SkipRetry) {
		return fmt.Errorf("%w: %w", asynq.SkipRetry, err)
	}
	return err
}

func (w *Worker) failPermanently(ctx context.Context, job db.AiJob, code, msg string, cause error) error {
	failedJob, failErr := w.queries.FailAIJob(ctx, db.FailAIJobParams{
		ID:           job.ID,
		ErrorCode:    pgtype.Text{String: code, Valid: true},
		ErrorMessage: pgtype.Text{String: msg, Valid: true},
	})
	if failErr != nil {
		w.logger.Error("ai_job_fail_persist_error", "job_id", job.ID.String(), "error", failErr)
	} else {
		w.publishSSECompletion(ctx, failedJob)
	}
	return fmt.Errorf("%w: %w", asynq.SkipRetry, cause)
}

func (w *Worker) emitCompletionSideEffects(ctx context.Context, job db.AiJob, poemID *uuid.UUID, poemTitle *string) {
	w.publishSSECompletion(ctx, job)

	if w.notifier != nil && job.Status == jobStatusCompleted {
		jobType := job.JobType
		err := w.notifier.Emit(ctx, notifications.EmitInput{
			RecipientID: job.UserID,
			ActorID:     nil,
			Type:        notifications.TypeAIJobCompleted,
			TargetType:  notifications.TargetAIJob,
			TargetID:    job.ID,
			Metadata: notifications.NotificationMetadataDTO{
				JobType:   &jobType,
				PoemID:    poemID,
				PoemTitle: poemTitle,
			},
		})
		if err != nil {
			w.logger.Warn("ai_job_notification_emit_failed", "job_id", job.ID.String(), "error", err)
		}
	}
}

func (w *Worker) publishSSECompletion(ctx context.Context, job db.AiJob) {
	if w.sseBroker == nil {
		return
	}
	payload := JobCompletedEventPayload{
		JobID:   job.ID,
		JobType: job.JobType,
		Status:  job.Status,
	}
	if job.PoemID.Valid {
		id := job.PoemID.UUID
		payload.PoemID = &id
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		w.logger.Warn("ai_job_sse_marshal_failed", "job_id", job.ID.String(), "error", err)
		return
	}
	if err := w.sseBroker.PublishEvent(ctx, job.UserID, platform.SSEEvent{
		Event: sseEventAIJobCompleted,
		Data:  raw,
	}); err != nil {
		w.logger.Warn("ai_job_sse_publish_failed", "job_id", job.ID.String(), "error", err)
	}
}

func classifyWorkerError(err error) (code, message string, retryable bool) {
	var pErr *ProviderError
	if errors.As(err, &pErr) {
		return pErr.Code, pErr.Message, pErr.Retryable
	}
	return errCodeInternalFailure, "AI processing failed. Please try again later.", true
}

func isFinalAttempt(ctx context.Context) bool {
	retried, ok := asynq.GetRetryCount(ctx)
	if !ok {
		return true
	}
	maxRetry, okMax := asynq.GetMaxRetry(ctx)
	if !okMax {
		return true
	}
	return retried >= maxRetry
}
