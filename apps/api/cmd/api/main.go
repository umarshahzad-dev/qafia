// Package main runs the Qafia HTTP API server and operational CLI subcommands.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	apidb "github.com/umarshahzad-dev/qafia/apps/api/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/admin"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/ai"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/discovery"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/notifications"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/poems"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/social"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/users"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/workerapp"
)

func main() {
	logger := platform.NewLogger(os.Stdout)

	if err := run(context.Background(), os.Args[1:], os.Getenv, logger, os.Stdout); err != nil {
		logger.Error("api command failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, logger *slog.Logger, stdout io.Writer) error {
	fs := flag.NewFlagSet("api", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	exportOpenAPIPath := fs.String("export-openapi", "", "Write OpenAPI 3.1 YAML specification to path and exit")
	promoteEmail := fs.String("promote-admin", "", "Promote a verified user by email to role=admin and exit")

	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse flags: %w", err)
	}

	if *exportOpenAPIPath != "" {
		return exportOpenAPI(*exportOpenAPIPath)
	}

	if *promoteEmail != "" {
		databaseURL := strings.TrimSpace(getenv("DATABASE_URL"))
		if databaseURL == "" {
			return errors.New("DATABASE_URL must be set for --promote-admin")
		}
		row, err := promoteAdminByURL(ctx, databaseURL, *promoteEmail)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(stdout, "promoted user %s (%s) to role=%s\n", row.Email, row.Username, row.Role)
		return nil
	}

	cfg, err := platform.LoadConfig(getenv)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	bootCtx, bootCancel := context.WithTimeout(ctx, 10*time.Second)
	defer bootCancel()

	pool, err := platform.NewDBPool(bootCtx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect postgres: %w", err)
	}
	defer pool.Close()

	if err := apidb.MigrateUp(bootCtx, cfg.DatabaseURL); err != nil {
		return fmt.Errorf("migrate postgres: %w", err)
	}

	redisClient, err := platform.NewRedisClient(bootCtx, cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("connect redis: %w", err)
	}
	defer func() {
		_ = redisClient.Close()
	}()

	s3Client, err := platform.NewS3Client(bootCtx, cfg)
	if err != nil {
		return fmt.Errorf("init s3 client: %w", err)
	}

	queries := db.New(pool)
	rateLimiter := platform.NewRateLimiter(redisClient, logger)

	enqueuer, err := platform.NewAsynqEnqueuer(cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("init asynq enqueuer: %w", err)
	}
	defer func() {
		_ = enqueuer.Close()
	}()

	sseBroker := platform.NewSSEBroker(redisClient, logger)
	notifSvc := notifications.NewService(queries, redisClient, sseBroker, cfg.S3PublicBaseURL, logger)

	authSvc := auth.NewService(pool, queries, cfg.JWTAccessSecret, enqueuer, logger)
	authSvc.WithGoogleOAuth(auth.NewIDTokenVerifier(), cfg.GoogleClientID)
	authSvc.WithMediaPublicBaseURL(cfg.S3PublicBaseURL)
	authSvc.WithSSERevoker(sseBroker.RevokeUserStream)

	usersSvc := users.NewService(pool, queries, s3Client, enqueuer, cfg.S3PublicBaseURL, logger)
	poemsSvc := poems.NewService(pool, queries, rateLimiter, cfg.S3PublicBaseURL, logger)
	socialSvc := social.NewService(pool, queries, cfg.S3PublicBaseURL, logger)
	socialSvc.WithEmitter(notifSvc)
	discoverySvc := discovery.NewService(queries, redisClient, cfg.S3PublicBaseURL, logger)
	aiSvc := ai.NewService(pool, queries, redisClient, enqueuer, cfg.GeminiModel, logger)
	adminSvc := admin.NewService(pool, queries, logger)
	adminSvc.WithSSERevoker(sseBroker.RevokeUserStream)

	var workerRunner *workerapp.Runner
	if cfg.EmbedWorker {
		workerRunner, err = workerapp.Start(bootCtx, cfg, pool, redisClient, s3Client, logger)
		if err != nil {
			return fmt.Errorf("start embedded worker: %w", err)
		}
		defer workerRunner.Shutdown()
		logger.Info("embedded worker started", "env", cfg.AppEnv)
	}

	router := platform.NewRouter(platform.Dependencies{
		Config:      cfg,
		Logger:      logger,
		DB:          pool,
		Redis:       platform.RedisPinger{Client: redisClient},
		Queries:     queries,
		Metrics:     platform.NewMetrics(),
		RateLimiter: rateLimiter,
		RegisterV1: func(v1 *huma.Group) {
			auth.RegisterRoutes(v1, authSvc, rateLimiter, cfg)
			users.RegisterRoutes(v1, usersSvc, authSvc, rateLimiter)
			poems.RegisterRoutes(v1, poemsSvc, authSvc, rateLimiter)
			social.RegisterRoutes(v1, socialSvc, authSvc, rateLimiter)
			discovery.RegisterRoutes(v1, discoverySvc, authSvc, rateLimiter)
			notifications.RegisterRoutes(v1, notifSvc, authSvc, rateLimiter)
			ai.RegisterRoutes(v1, aiSvc, authSvc, rateLimiter)
			admin.RegisterRoutes(v1, adminSvc, authSvc, rateLimiter)
		},
		RegisterRawV1: func(r chi.Router) {
			notifications.RegisterRawRoutes(r, sseBroker)
		},
	})

	srv := &http.Server{
		Addr:              ":" + cfg.APIPort,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("api server starting", "addr", srv.Addr, "env", cfg.AppEnv)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case <-sigCtx.Done():
		logger.Info("api server shutting down")
	case err := <-errCh:
		if err != nil {
			return fmt.Errorf("api server error: %w", err)
		}
		return nil
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown failed: %w", err)
	}
	workerRunner.Shutdown()
	logger.Info("api server stopped")
	return nil
}

func exportOpenAPI(outPath string) error {
	yamlBytes, err := platform.ExportOpenAPIYAML(func(v1 *huma.Group) {
		auth.RegisterRoutes(v1, nil, nil, platform.Config{})
		users.RegisterRoutes(v1, nil, nil, nil)
		poems.RegisterRoutes(v1, nil, nil, nil)
		social.RegisterRoutes(v1, nil, nil, nil)
		discovery.RegisterRoutes(v1, nil, nil, nil)
		notifications.RegisterRoutes(v1, nil, nil, nil)
		ai.RegisterRoutes(v1, nil, nil, nil)
		admin.RegisterRoutes(v1, nil, nil, nil)
	})
	if err != nil {
		return fmt.Errorf("generate openapi yaml: %w", err)
	}
	if dir := filepath.Dir(outPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create openapi output directory: %w", err)
		}
	}
	if err := os.WriteFile(outPath, yamlBytes, 0o600); err != nil {
		return fmt.Errorf("write openapi yaml to %s: %w", outPath, err)
	}
	return nil
}

func promoteAdminByURL(ctx context.Context, databaseURL, email string) (db.PromoteUserToAdminRow, error) {
	connCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	pool, err := platform.NewDBPool(connCtx, databaseURL)
	if err != nil {
		return db.PromoteUserToAdminRow{}, fmt.Errorf("connect postgres: %w", err)
	}
	defer pool.Close()

	return promoteAdmin(connCtx, db.New(pool), email)
}

func promoteAdmin(ctx context.Context, queries db.Querier, email string) (db.PromoteUserToAdminRow, error) {
	trimmed := strings.TrimSpace(email)
	if trimmed == "" {
		return db.PromoteUserToAdminRow{}, errors.New("email must not be empty")
	}

	user, err := queries.GetUserByEmailForPromotion(ctx, trimmed)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.PromoteUserToAdminRow{}, fmt.Errorf("user with email %q does not exist", trimmed)
	}
	if err != nil {
		return db.PromoteUserToAdminRow{}, fmt.Errorf("lookup user %q: %w", trimmed, err)
	}

	if !user.EmailVerified {
		return db.PromoteUserToAdminRow{}, fmt.Errorf("user %q is not email-verified", user.Email)
	}

	promoted, err := queries.PromoteUserToAdmin(ctx, user.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.PromoteUserToAdminRow{}, fmt.Errorf("user %q could not be promoted (not found or unverified)", user.Email)
	}
	if err != nil {
		return db.PromoteUserToAdminRow{}, fmt.Errorf("promote user %q: %w", user.Email, err)
	}
	return promoted, nil
}
