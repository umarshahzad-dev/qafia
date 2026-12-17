package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
)

const (
	// TaskTypeEmailSendVerification delivers a 24h email verification link.
	TaskTypeEmailSendVerification = "email:send_verification"
	// TaskTypeEmailSendPasswordReset delivers a 30m password reset link.
	TaskTypeEmailSendPasswordReset = "email:send_password_reset"
	// TaskTypeMediaDeleteKeys deletes S3 object keys after account/media purge.
	TaskTypeMediaDeleteKeys = "media:delete_keys"
	// TaskTypeMediaCleanupOrphans purges expired pending and soft-deleted media assets.
	TaskTypeMediaCleanupOrphans = "media:cleanup_orphans"
	// TaskTypeDiscoveryRefreshTrending refreshes 24h per-language trending hashtags and poems in Redis.
	TaskTypeDiscoveryRefreshTrending = "discovery:refresh_trending"
	// TaskTypeNotificationsCleanup deletes notification rows older than 90 days.
	TaskTypeNotificationsCleanup = "notifications:cleanup_old"
	// TaskTypeAIAnalysis runs an asynchronous Gemini literary analysis job.
	TaskTypeAIAnalysis = "ai:analysis"
	// TaskTypeAIGenerate runs an asynchronous Gemini poetry draft generation job.
	TaskTypeAIGenerate = "ai:generate"

	defaultTaskMaxRetry = 3
	defaultTaskTimeout  = 30 * time.Second
	aiTaskMaxRetry      = 3
	aiTaskTimeout       = 45 * time.Second
)

// EmailVerificationPayload holds the task payload for email:send_verification.
type EmailVerificationPayload struct {
	UserID uuid.UUID `json:"userId"`
	Email  string    `json:"email"`
	Token  string    `json:"token"`
}

// PasswordResetPayload holds the task payload for email:send_password_reset.
type PasswordResetPayload struct {
	UserID uuid.UUID `json:"userId"`
	Email  string    `json:"email"`
	Token  string    `json:"token"`
}

// MediaDeleteKeysPayload holds the task payload for media:delete_keys.
type MediaDeleteKeysPayload struct {
	Keys []string `json:"keys"`
}

// AIJobTaskPayload holds the task payload for ai:analysis and ai:generate.
type AIJobTaskPayload struct {
	JobID uuid.UUID `json:"jobId"`
}

// TaskEnqueuer abstracts asynchronous background task submission.
type TaskEnqueuer interface {
	EnqueueVerificationEmail(ctx context.Context, userID uuid.UUID, email, rawToken string) error
	EnqueuePasswordResetEmail(ctx context.Context, userID uuid.UUID, email, rawToken string) error
	EnqueueMediaDeleteKeys(ctx context.Context, keys []string) error
	EnqueueAIAnalysis(ctx context.Context, jobID uuid.UUID) error
	EnqueueAIGenerate(ctx context.Context, jobID uuid.UUID) error
}

// AsynqEnqueuer enqueues background tasks into Redis via hibiken/asynq.
type AsynqEnqueuer struct {
	client *asynq.Client
}

// NewAsynqEnqueuer constructs an AsynqEnqueuer connected to redisURL.
func NewAsynqEnqueuer(redisURL string) (*AsynqEnqueuer, error) {
	opt, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		return nil, fmt.Errorf("parse redis uri for asynq: %w", err)
	}
	return &AsynqEnqueuer{
		client: asynq.NewClient(opt),
	}, nil
}

// Close closes the underlying asynq client connection.
func (e *AsynqEnqueuer) Close() error {
	if e == nil || e.client == nil {
		return nil
	}
	return e.client.Close()
}

// EnqueueVerificationEmail enqueues an email:send_verification task.
func (e *AsynqEnqueuer) EnqueueVerificationEmail(ctx context.Context, userID uuid.UUID, email, rawToken string) error {
	return e.enqueueJSON(ctx, TaskTypeEmailSendVerification, EmailVerificationPayload{
		UserID: userID,
		Email:  email,
		Token:  rawToken,
	})
}

// EnqueuePasswordResetEmail enqueues an email:send_password_reset task.
func (e *AsynqEnqueuer) EnqueuePasswordResetEmail(ctx context.Context, userID uuid.UUID, email, rawToken string) error {
	return e.enqueueJSON(ctx, TaskTypeEmailSendPasswordReset, PasswordResetPayload{
		UserID: userID,
		Email:  email,
		Token:  rawToken,
	})
}

// EnqueueMediaDeleteKeys enqueues a media:delete_keys task when keys is non-empty.
func (e *AsynqEnqueuer) EnqueueMediaDeleteKeys(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	return e.enqueueJSON(ctx, TaskTypeMediaDeleteKeys, MediaDeleteKeysPayload{
		Keys: keys,
	})
}

// EnqueueAIAnalysis enqueues an ai:analysis task with 3 retries and a 45s task timeout.
func (e *AsynqEnqueuer) EnqueueAIAnalysis(ctx context.Context, jobID uuid.UUID) error {
	return e.enqueueJSONWithOptions(ctx, TaskTypeAIAnalysis, AIJobTaskPayload{JobID: jobID}, asynq.MaxRetry(aiTaskMaxRetry), asynq.Timeout(aiTaskTimeout))
}

// EnqueueAIGenerate enqueues an ai:generate task with 3 retries and a 45s task timeout.
func (e *AsynqEnqueuer) EnqueueAIGenerate(ctx context.Context, jobID uuid.UUID) error {
	return e.enqueueJSONWithOptions(ctx, TaskTypeAIGenerate, AIJobTaskPayload{JobID: jobID}, asynq.MaxRetry(aiTaskMaxRetry), asynq.Timeout(aiTaskTimeout))
}

func (e *AsynqEnqueuer) enqueueJSON(ctx context.Context, taskType string, payload any) error {
	return e.enqueueJSONWithOptions(ctx, taskType, payload, asynq.MaxRetry(defaultTaskMaxRetry), asynq.Timeout(defaultTaskTimeout))
}

func (e *AsynqEnqueuer) enqueueJSONWithOptions(ctx context.Context, taskType string, payload any, opts ...asynq.Option) error {
	if e == nil || e.client == nil {
		return errors.New("asynq enqueuer is not initialized")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal task %s payload: %w", taskType, err)
	}
	task := asynq.NewTask(taskType, raw)
	if _, err := e.client.EnqueueContext(ctx, task, opts...); err != nil {
		return fmt.Errorf("enqueue task %s: %w", taskType, err)
	}
	return nil
}

// WorkerRetryDelay applies exponential backoff (5s, 20s, 60s) for AI tasks and defaults for others.
func WorkerRetryDelay(n int, err error, t *asynq.Task) time.Duration {
	if t != nil && (t.Type() == TaskTypeAIAnalysis || t.Type() == TaskTypeAIGenerate) {
		switch n {
		case 0:
			return 5 * time.Second
		case 1:
			return 20 * time.Second
		default:
			return 60 * time.Second
		}
	}
	return asynq.DefaultRetryDelayFunc(n, err, t)
}

// OrphanMediaCleaner deletes expired pending and soft-deleted media assets, returning cleaned count.
type OrphanMediaCleaner func(ctx context.Context) (int, error)

// TrendingRefresher refreshes cached 24h trending hashtags and poem IDs across active languages.
type TrendingRefresher func(ctx context.Context) error

// NotificationsCleaner deletes notification rows older than 90 days, returning deleted count.
type NotificationsCleaner func(ctx context.Context) (int64, error)

// AIJobHandler processes an asynchronous AI job task.
type AIJobHandler func(ctx context.Context, jobID uuid.UUID) error

// WorkerHandlers holds optional domain-level task handlers wired into the worker mux.
type WorkerHandlers struct {
	OrphanMediaCleaner   OrphanMediaCleaner
	TrendingRefresher    TrendingRefresher
	NotificationsCleaner NotificationsCleaner
	AIAnalysisHandler    AIJobHandler
	AIGenerateHandler    AIJobHandler
}

// NewWorkerMux registers all background task handlers on an asynq ServeMux.
func NewWorkerMux(appBaseURL string, mailer EmailSender, s3 S3Client, logger *slog.Logger) *asynq.ServeMux {
	return NewWorkerMuxWithHandlers(appBaseURL, mailer, s3, WorkerHandlers{}, logger)
}

// NewWorkerMuxWithHandlers registers platform and domain background task handlers on an asynq ServeMux.
func NewWorkerMuxWithHandlers(
	appBaseURL string,
	mailer EmailSender,
	s3 S3Client,
	handlers WorkerHandlers,
	logger *slog.Logger,
) *asynq.ServeMux {
	if logger == nil {
		logger = NewLogger(nil)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(appBaseURL), "/")

	mux := asynq.NewServeMux()
	mux.HandleFunc(TaskTypeEmailSendVerification, func(ctx context.Context, t *asynq.Task) error {
		return handleVerificationEmailTask(ctx, t, baseURL, mailer, logger)
	})
	mux.HandleFunc(TaskTypeEmailSendPasswordReset, func(ctx context.Context, t *asynq.Task) error {
		return handlePasswordResetEmailTask(ctx, t, baseURL, mailer, logger)
	})
	mux.HandleFunc(TaskTypeMediaDeleteKeys, func(ctx context.Context, t *asynq.Task) error {
		return handleMediaDeleteKeysTask(ctx, t, s3, logger)
	})
	mux.HandleFunc(TaskTypeMediaCleanupOrphans, func(ctx context.Context, _ *asynq.Task) error {
		return handleMediaCleanupOrphansTask(ctx, handlers.OrphanMediaCleaner, logger)
	})
	mux.HandleFunc(TaskTypeDiscoveryRefreshTrending, func(ctx context.Context, _ *asynq.Task) error {
		return handleDiscoveryRefreshTrendingTask(ctx, handlers.TrendingRefresher, logger)
	})
	mux.HandleFunc(TaskTypeNotificationsCleanup, func(ctx context.Context, _ *asynq.Task) error {
		return handleNotificationsCleanupTask(ctx, handlers.NotificationsCleaner, logger)
	})
	mux.HandleFunc(TaskTypeAIAnalysis, func(ctx context.Context, t *asynq.Task) error {
		return handleAIJobTask(ctx, t, handlers.AIAnalysisHandler)
	})
	mux.HandleFunc(TaskTypeAIGenerate, func(ctx context.Context, t *asynq.Task) error {
		return handleAIJobTask(ctx, t, handlers.AIGenerateHandler)
	})
	return mux
}

func handleVerificationEmailTask(
	ctx context.Context,
	t *asynq.Task,
	baseURL string,
	mailer EmailSender,
	logger *slog.Logger,
) error {
	var p EmailVerificationPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("decode verification email payload: %w (%w)", err, asynq.SkipRetry)
	}
	if p.Email == "" || p.Token == "" || mailer == nil {
		return fmt.Errorf("invalid verification email task state: %w", asynq.SkipRetry)
	}

	link := baseURL + "/verify-email?token=" + url.QueryEscape(p.Token)
	escapedLink := html.EscapeString(link)

	msg := EmailMessage{
		To:      p.Email,
		Subject: "Verify your Qafia email address",
		TextBody: "Welcome to Qafia.\n\n" +
			"Please verify your email address within 24 hours by opening the link below:\n" +
			link + "\n\n" +
			"If you did not create an account, you can safely ignore this email.\n",
		HTMLBody: fmt.Sprintf(
			`<p>Welcome to Qafia.</p><p>Please verify your email address within 24 hours by clicking the link below:</p><p><a href="%s">Verify Email Address</a></p><p>If you did not create an account, you can safely ignore this email.</p>`,
			escapedLink,
		),
	}

	if err := mailer.Send(ctx, msg); err != nil {
		logger.Error("worker_email_send_failed", "task_type", TaskTypeEmailSendVerification, "user_id", p.UserID.String(), "error", err)
		return err
	}
	logger.Info("worker_email_sent", "task_type", TaskTypeEmailSendVerification, "user_id", p.UserID.String())
	return nil
}

func handlePasswordResetEmailTask(
	ctx context.Context,
	t *asynq.Task,
	baseURL string,
	mailer EmailSender,
	logger *slog.Logger,
) error {
	var p PasswordResetPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("decode password reset payload: %w (%w)", err, asynq.SkipRetry)
	}
	if p.Email == "" || p.Token == "" || mailer == nil {
		return fmt.Errorf("invalid password reset task state: %w", asynq.SkipRetry)
	}

	link := baseURL + "/reset-password?token=" + url.QueryEscape(p.Token)
	escapedLink := html.EscapeString(link)

	msg := EmailMessage{
		To:      p.Email,
		Subject: "Reset your Qafia password",
		TextBody: "We received a request to reset your Qafia password.\n\n" +
			"Reset your password within 30 minutes using the link below:\n" +
			link + "\n\n" +
			"If you did not request a password reset, you can safely ignore this email.\n",
		HTMLBody: fmt.Sprintf(
			`<p>We received a request to reset your Qafia password.</p><p>Reset your password within 30 minutes by clicking the link below:</p><p><a href="%s">Reset Password</a></p><p>If you did not request a password reset, you can safely ignore this email.</p>`,
			escapedLink,
		),
	}

	if err := mailer.Send(ctx, msg); err != nil {
		logger.Error("worker_email_send_failed", "task_type", TaskTypeEmailSendPasswordReset, "user_id", p.UserID.String(), "error", err)
		return err
	}
	logger.Info("worker_email_sent", "task_type", TaskTypeEmailSendPasswordReset, "user_id", p.UserID.String())
	return nil
}

func handleMediaDeleteKeysTask(
	ctx context.Context,
	t *asynq.Task,
	s3 S3Client,
	logger *slog.Logger,
) error {
	var p MediaDeleteKeysPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("decode media delete keys payload: %w (%w)", err, asynq.SkipRetry)
	}
	if s3 == nil {
		return errors.New("s3 client is not configured")
	}

	var errs []error
	deletedCount := 0
	for _, key := range p.Keys {
		trimmed := strings.TrimSpace(key)
		if trimmed == "" {
			continue
		}
		if err := s3.DeleteObject(ctx, trimmed); err != nil {
			errs = append(errs, fmt.Errorf("delete s3 key %q: %w", trimmed, err))
			continue
		}
		deletedCount++
	}
	if len(errs) > 0 {
		joined := errors.Join(errs...)
		logger.Error("worker_media_delete_failed", "task_type", TaskTypeMediaDeleteKeys, "deleted", deletedCount, "failed", len(errs), "error", joined)
		return joined
	}
	logger.Info("worker_media_deleted", "task_type", TaskTypeMediaDeleteKeys, "deleted", deletedCount)
	return nil
}

func handleMediaCleanupOrphansTask(
	ctx context.Context,
	cleaner OrphanMediaCleaner,
	logger *slog.Logger,
) error {
	if cleaner == nil {
		return errors.New("orphan media cleaner is not configured")
	}
	cleaned, err := cleaner(ctx)
	if err != nil {
		logger.Error("worker_media_cleanup_orphans_failed", "task_type", TaskTypeMediaCleanupOrphans, "cleaned", cleaned, "error", err)
		return err
	}
	logger.Info("worker_media_cleanup_orphans_completed", "task_type", TaskTypeMediaCleanupOrphans, "cleaned", cleaned)
	return nil
}

func handleDiscoveryRefreshTrendingTask(
	ctx context.Context,
	refresher TrendingRefresher,
	logger *slog.Logger,
) error {
	if refresher == nil {
		return errors.New("trending refresher is not configured")
	}
	if err := refresher(ctx); err != nil {
		logger.Error("worker_discovery_refresh_trending_failed", "task_type", TaskTypeDiscoveryRefreshTrending, "error", err)
		return err
	}
	logger.Info("worker_discovery_refresh_trending_completed", "task_type", TaskTypeDiscoveryRefreshTrending)
	return nil
}

func handleNotificationsCleanupTask(
	ctx context.Context,
	cleaner NotificationsCleaner,
	logger *slog.Logger,
) error {
	if cleaner == nil {
		return errors.New("notifications cleaner is not configured")
	}
	deleted, err := cleaner(ctx)
	if err != nil {
		logger.Error("worker_notifications_cleanup_failed", "task_type", TaskTypeNotificationsCleanup, "deleted", deleted, "error", err)
		return err
	}
	logger.Info("worker_notifications_cleanup_completed", "task_type", TaskTypeNotificationsCleanup, "deleted", deleted)
	return nil
}

func handleAIJobTask(ctx context.Context, t *asynq.Task, handler AIJobHandler) error {
	var p AIJobTaskPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("decode ai job payload: %w (%w)", err, asynq.SkipRetry)
	}
	if p.JobID == uuid.Nil {
		return fmt.Errorf("invalid ai job id: %w", asynq.SkipRetry)
	}
	if handler == nil {
		return errors.New("ai job handler is not configured")
	}
	return handler(ctx, p.JobID)
}
