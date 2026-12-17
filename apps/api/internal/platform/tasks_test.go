package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/testcontainers/testcontainers-go"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
)

type fakeEmailSender struct {
	mu       sync.Mutex
	messages []EmailMessage
	err      error
}

func (f *fakeEmailSender) Send(_ context.Context, msg EmailMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.messages = append(f.messages, msg)
	return nil
}

type fakeS3Client struct {
	mu          sync.Mutex
	deletedKeys []string
	failKeys    map[string]error
}

func (f *fakeS3Client) PresignPutObject(_ context.Context, _, _ string, _ int64, _ time.Duration) (string, error) {
	return "", nil
}

func (f *fakeS3Client) GetObjectRange(_ context.Context, _ string, _, _ int64) ([]byte, error) {
	return nil, nil
}

func (f *fakeS3Client) DeleteObject(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.failKeys[key]; ok {
		return err
	}
	f.deletedKeys = append(f.deletedKeys, key)
	return nil
}

func TestWorkerMuxEmailHandlers(t *testing.T) {
	const rawVerifyToken = "verify+token/with=special&chars"
	const rawResetToken = "reset+token/with=special&chars"
	userID := uuid.New()

	t.Run("verification email renders escaped link and never logs raw token", func(t *testing.T) {
		var logBuf bytes.Buffer
		logger := NewLogger(&logBuf)
		mailer := &fakeEmailSender{}
		mux := NewWorkerMux("https://qafia.app/", mailer, &fakeS3Client{}, logger)

		payload, err := json.Marshal(EmailVerificationPayload{
			UserID: userID,
			Email:  "poet@example.com",
			Token:  rawVerifyToken,
		})
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}

		task := asynq.NewTask(TaskTypeEmailSendVerification, payload)
		if err := mux.ProcessTask(context.Background(), task); err != nil {
			t.Fatalf("ProcessTask: %v", err)
		}

		if len(mailer.messages) != 1 {
			t.Fatalf("messages len = %d, want 1", len(mailer.messages))
		}
		msg := mailer.messages[0]
		wantLink := "https://qafia.app/verify-email?token=" + url.QueryEscape(rawVerifyToken)
		if !strings.Contains(msg.TextBody, wantLink) {
			t.Fatalf("TextBody missing escaped verification link %q: %s", wantLink, msg.TextBody)
		}
		if !strings.Contains(msg.HTMLBody, `href="https://qafia.app/verify-email?token=`) {
			t.Fatalf("HTMLBody missing verification href: %s", msg.HTMLBody)
		}
		if strings.Contains(logBuf.String(), rawVerifyToken) || strings.Contains(logBuf.String(), url.QueryEscape(rawVerifyToken)) {
			t.Fatalf("slog output leaked raw token or URL: %s", logBuf.String())
		}
	})

	t.Run("password reset email renders escaped link, retries on error, never logs token", func(t *testing.T) {
		var logBuf bytes.Buffer
		logger := NewLogger(&logBuf)
		mailer := &fakeEmailSender{}
		mux := NewWorkerMux("http://localhost:5173", mailer, &fakeS3Client{}, logger)

		payload, err := json.Marshal(PasswordResetPayload{
			UserID: userID,
			Email:  "poet@example.com",
			Token:  rawResetToken,
		})
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}

		task := asynq.NewTask(TaskTypeEmailSendPasswordReset, payload)
		if err := mux.ProcessTask(context.Background(), task); err != nil {
			t.Fatalf("ProcessTask: %v", err)
		}

		if len(mailer.messages) != 1 {
			t.Fatalf("messages len = %d, want 1", len(mailer.messages))
		}
		wantLink := "http://localhost:5173/reset-password?token=" + url.QueryEscape(rawResetToken)
		if !strings.Contains(mailer.messages[0].TextBody, wantLink) {
			t.Fatalf("TextBody missing escaped reset link %q: %s", wantLink, mailer.messages[0].TextBody)
		}
		if strings.Contains(logBuf.String(), rawResetToken) || strings.Contains(logBuf.String(), url.QueryEscape(rawResetToken)) {
			t.Fatalf("slog output leaked raw token or URL: %s", logBuf.String())
		}

		// Sender error bubbles up for asynq retry and still does not leak token.
		logBuf.Reset()
		mailer.err = errors.New("smtp dial refused")
		err = mux.ProcessTask(context.Background(), task)
		if err == nil || !strings.Contains(err.Error(), "smtp dial refused") {
			t.Fatalf("expected sender error, got %v", err)
		}
		if strings.Contains(logBuf.String(), rawResetToken) {
			t.Fatalf("slog error output leaked raw token: %s", logBuf.String())
		}
	})
}

func TestWorkerMuxMediaDeleteKeys(t *testing.T) {
	t.Run("deletes all keys", func(t *testing.T) {
		s3 := &fakeS3Client{}
		mux := NewWorkerMux("http://localhost:5173", &fakeEmailSender{}, s3, NewLogger(nil))
		payload, _ := json.Marshal(MediaDeleteKeysPayload{
			Keys: []string{"avatars/1.webp", "covers/2.png"},
		})

		if err := mux.ProcessTask(context.Background(), asynq.NewTask(TaskTypeMediaDeleteKeys, payload)); err != nil {
			t.Fatalf("ProcessTask: %v", err)
		}
		if len(s3.deletedKeys) != 2 || s3.deletedKeys[0] != "avatars/1.webp" || s3.deletedKeys[1] != "covers/2.png" {
			t.Fatalf("unexpected deletedKeys: %+v", s3.deletedKeys)
		}
	})

	t.Run("returns joined error when any deletion fails", func(t *testing.T) {
		s3 := &fakeS3Client{
			failKeys: map[string]error{"covers/2.png": errors.New("s3 timeout")},
		}
		mux := NewWorkerMux("http://localhost:5173", &fakeEmailSender{}, s3, NewLogger(nil))
		payload, _ := json.Marshal(MediaDeleteKeysPayload{
			Keys: []string{"avatars/1.webp", "covers/2.png"},
		})

		err := mux.ProcessTask(context.Background(), asynq.NewTask(TaskTypeMediaDeleteKeys, payload))
		if err == nil || !strings.Contains(err.Error(), "s3 timeout") {
			t.Fatalf("expected s3 timeout error, got %v", err)
		}
		if len(s3.deletedKeys) != 1 || s3.deletedKeys[0] != "avatars/1.webp" {
			t.Fatalf("expected remaining key to still be deleted, got %+v", s3.deletedKeys)
		}
	})
}

func TestWorkerMuxMediaCleanupOrphans(t *testing.T) {
	t.Run("invokes configured orphan cleaner", func(t *testing.T) {
		called := false
		mux := NewWorkerMuxWithHandlers("http://localhost:5173", &fakeEmailSender{}, &fakeS3Client{}, WorkerHandlers{
			OrphanMediaCleaner: func(_ context.Context) (int, error) {
				called = true
				return 3, nil
			},
		}, NewLogger(nil))

		if err := mux.ProcessTask(context.Background(), asynq.NewTask(TaskTypeMediaCleanupOrphans, nil)); err != nil {
			t.Fatalf("ProcessTask: %v", err)
		}
		if !called {
			t.Fatal("expected OrphanMediaCleaner to be invoked")
		}
	})

	t.Run("returns error when cleaner is unconfigured or fails", func(t *testing.T) {
		unconfigured := NewWorkerMux("http://localhost:5173", &fakeEmailSender{}, &fakeS3Client{}, NewLogger(nil))
		if err := unconfigured.ProcessTask(context.Background(), asynq.NewTask(TaskTypeMediaCleanupOrphans, nil)); err == nil {
			t.Fatal("expected error for unconfigured orphan cleaner")
		}

		mux := NewWorkerMuxWithHandlers("http://localhost:5173", &fakeEmailSender{}, &fakeS3Client{}, WorkerHandlers{
			OrphanMediaCleaner: func(_ context.Context) (int, error) {
				return 1, errors.New("db unreachable")
			},
		}, NewLogger(nil))
		if err := mux.ProcessTask(context.Background(), asynq.NewTask(TaskTypeMediaCleanupOrphans, nil)); err == nil || !strings.Contains(err.Error(), "db unreachable") {
			t.Fatalf("expected db unreachable error, got %v", err)
		}
	})

	t.Run("discovery refresh trending invokes configured handler", func(t *testing.T) {
		called := false
		mux := NewWorkerMuxWithHandlers("http://localhost:5173", &fakeEmailSender{}, &fakeS3Client{}, WorkerHandlers{
			TrendingRefresher: func(_ context.Context) error {
				called = true
				return nil
			},
		}, NewLogger(nil))
		if err := mux.ProcessTask(context.Background(), asynq.NewTask(TaskTypeDiscoveryRefreshTrending, nil)); err != nil {
			t.Fatalf("ProcessTask: %v", err)
		}
		if !called {
			t.Fatal("expected TrendingRefresher to be called")
		}

		unconfigured := NewWorkerMux("http://localhost:5173", &fakeEmailSender{}, &fakeS3Client{}, NewLogger(nil))
		if err := unconfigured.ProcessTask(context.Background(), asynq.NewTask(TaskTypeDiscoveryRefreshTrending, nil)); err == nil {
			t.Fatal("expected error for unconfigured trending refresher")
		}
	})

	t.Run("notifications cleanup invokes configured handler", func(t *testing.T) {
		called := false
		mux := NewWorkerMuxWithHandlers("http://localhost:5173", &fakeEmailSender{}, &fakeS3Client{}, WorkerHandlers{
			NotificationsCleaner: func(_ context.Context) (int64, error) {
				called = true
				return 7, nil
			},
		}, NewLogger(nil))
		if err := mux.ProcessTask(context.Background(), asynq.NewTask(TaskTypeNotificationsCleanup, nil)); err != nil {
			t.Fatalf("ProcessTask: %v", err)
		}
		if !called {
			t.Fatal("expected NotificationsCleaner to be called")
		}

		unconfigured := NewWorkerMux("http://localhost:5173", &fakeEmailSender{}, &fakeS3Client{}, NewLogger(nil))
		if err := unconfigured.ProcessTask(context.Background(), asynq.NewTask(TaskTypeNotificationsCleanup, nil)); err == nil {
			t.Fatal("expected error for unconfigured notifications cleaner")
		}

		failing := NewWorkerMuxWithHandlers("http://localhost:5173", &fakeEmailSender{}, &fakeS3Client{}, WorkerHandlers{
			NotificationsCleaner: func(_ context.Context) (int64, error) {
				return 0, errors.New("cleanup db error")
			},
		}, NewLogger(nil))
		if err := failing.ProcessTask(context.Background(), asynq.NewTask(TaskTypeNotificationsCleanup, nil)); err == nil || !strings.Contains(err.Error(), "cleanup db error") {
			t.Fatalf("expected cleanup db error, got %v", err)
		}
	})
}

func TestAsynqEnqueuerIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	redisContainer, err := tcredis.Run(ctx, "redis:7-alpine")
	if err != nil {
		t.Fatalf("start redis container: %v", err)
	}
	t.Cleanup(func() {
		if termErr := testcontainers.TerminateContainer(redisContainer); termErr != nil {
			t.Errorf("terminate redis container: %v", termErr)
		}
	})

	redisURL, err := redisContainer.ConnectionString(ctx)
	if err != nil {
		t.Fatalf("redis connection string: %v", err)
	}

	enqueuer, err := NewAsynqEnqueuer(redisURL)
	if err != nil {
		t.Fatalf("NewAsynqEnqueuer: %v", err)
	}
	t.Cleanup(func() {
		_ = enqueuer.Close()
	})

	uid := uuid.New()
	if err := enqueuer.EnqueueVerificationEmail(ctx, uid, "poet@example.com", "verify-secret"); err != nil {
		t.Fatalf("EnqueueVerificationEmail: %v", err)
	}
	if err := enqueuer.EnqueuePasswordResetEmail(ctx, uid, "poet@example.com", "reset-secret"); err != nil {
		t.Fatalf("EnqueuePasswordResetEmail: %v", err)
	}
	if err := enqueuer.EnqueueMediaDeleteKeys(ctx, []string{"avatars/u1.webp"}); err != nil {
		t.Fatalf("EnqueueMediaDeleteKeys: %v", err)
	}
	// Empty keys should be a no-op.
	if err := enqueuer.EnqueueMediaDeleteKeys(ctx, nil); err != nil {
		t.Fatalf("EnqueueMediaDeleteKeys empty: %v", err)
	}

	opt, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		t.Fatalf("ParseRedisURI: %v", err)
	}
	inspector := asynq.NewInspector(opt)
	t.Cleanup(func() {
		_ = inspector.Close()
	})

	pending, err := inspector.ListPendingTasks("default")
	if err != nil {
		t.Fatalf("ListPendingTasks: %v", err)
	}
	if len(pending) != 3 {
		t.Fatalf("pending tasks = %d, want 3", len(pending))
	}

	seenTypes := make(map[string]bool, 3)
	for _, task := range pending {
		seenTypes[task.Type] = true
		if task.MaxRetry != 3 {
			t.Fatalf("task %s MaxRetry = %d, want 3", task.Type, task.MaxRetry)
		}
	}
	for _, want := range []string{TaskTypeEmailSendVerification, TaskTypeEmailSendPasswordReset, TaskTypeMediaDeleteKeys} {
		if !seenTypes[want] {
			t.Fatalf("missing pending task type %s in %+v", want, seenTypes)
		}
	}
}
