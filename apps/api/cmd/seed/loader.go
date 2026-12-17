package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	apidb "github.com/umarshahzad-dev/qafia/apps/api/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
)

const copyBatchSize = 100000

var resetTables = []string{
	"users",
	"poems",
	"hashtags",
	"poem_hashtags",
	"follows",
	"blocks",
	"poem_likes",
	"reposts",
	"comments",
	"comment_likes",
	"collections",
	"collection_poems",
	"media_assets",
	"refresh_tokens",
	"auth_tokens",
	"notifications",
	"notification_preferences",
	"ai_jobs",
	"poem_ai_analyses",
	"reports",
	"admin_audit_logs",
}

type seedSummary struct {
	Users        int   `json:"users"`
	Hashtags     int   `json:"hashtags"`
	Poems        int   `json:"poems"`
	PoemHashtags int   `json:"poemHashtags"`
	Blocks       int   `json:"blocks"`
	Follows      int   `json:"follows"`
	PoemLikes    int   `json:"poemLikes"`
	Reposts      int   `json:"reposts"`
	Comments     int   `json:"comments"`
	ElapsedMs    int64 `json:"elapsedMs"`
}

func validateSeedConfig(cfg seedConfig, getenv func(string) string) error {
	if getenv != nil && strings.EqualFold(strings.TrimSpace(getenv("APP_ENV")), "production") {
		return errors.New("refusing to run cmd/seed when APP_ENV=production")
	}
	if cfg.Users < 1 {
		return errors.New("--users must be >= 1")
	}
	if cfg.Poems < 0 {
		return errors.New("--poems must be >= 0")
	}
	if len(cfg.Password) < 8 {
		return errors.New("--password must be at least 8 characters")
	}
	if strings.TrimSpace(cfg.DBURL) == "" {
		return errors.New("database URL is required via --db or DATABASE_URL")
	}
	return nil
}

func seedDatabase(ctx context.Context, cfg seedConfig, getenv func(string) string, logger *slog.Logger) (seedSummary, error) {
	started := time.Now()
	if err := validateSeedConfig(cfg, getenv); err != nil {
		return seedSummary{}, err
	}

	if err := apidb.MigrateUp(ctx, cfg.DBURL); err != nil {
		return seedSummary{}, fmt.Errorf("migrate database: %w", err)
	}

	pool, err := platform.NewDBPool(ctx, cfg.DBURL)
	if err != nil {
		return seedSummary{}, fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	if !cfg.Reset {
		if err := ensureDatabaseEmpty(ctx, pool); err != nil {
			return seedSummary{}, err
		}
	}

	ds, err := generateDataset(cfg)
	if err != nil {
		return seedSummary{}, fmt.Errorf("generate dataset: %w", err)
	}

	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return seedSummary{}, fmt.Errorf("begin seed tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if _, err := tx.Exec(ctx, "SET LOCAL synchronous_commit = off"); err != nil {
		return seedSummary{}, fmt.Errorf("set synchronous_commit off: %w", err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL maintenance_work_mem = '256MB'"); err != nil {
		return seedSummary{}, fmt.Errorf("set maintenance_work_mem: %w", err)
	}

	if cfg.Reset {
		truncateSQL := "TRUNCATE " + strings.Join(resetTables, ", ") + " CASCADE"
		if _, err := tx.Exec(ctx, truncateSQL); err != nil {
			return seedSummary{}, fmt.Errorf("truncate tables: %w", err)
		}
	} else {
		if err := ensureDatabaseEmpty(ctx, tx); err != nil {
			return seedSummary{}, err
		}
	}

	if err := copyAllTables(ctx, tx, ds); err != nil {
		return seedSummary{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return seedSummary{}, fmt.Errorf("commit seed tx: %w", err)
	}

	if _, err := pool.Exec(ctx, "ANALYZE users, hashtags, poems, poem_hashtags, blocks, follows, poem_likes, reposts, comments"); err != nil {
		return seedSummary{}, fmt.Errorf("analyze seeded tables: %w", err)
	}

	summary := seedSummary{
		Users:        len(ds.Users),
		Hashtags:     len(ds.Hashtags),
		Poems:        len(ds.Poems),
		PoemHashtags: len(ds.PoemHashtags),
		Blocks:       len(ds.Blocks),
		Follows:      len(ds.Follows),
		PoemLikes:    len(ds.PoemLikes),
		Reposts:      len(ds.Reposts),
		Comments:     len(ds.TopComments) + len(ds.Replies),
		ElapsedMs:    time.Since(started).Milliseconds(),
	}

	if logger != nil {
		logger.Info("synthetic seed completed",
			"users", summary.Users,
			"hashtags", summary.Hashtags,
			"poems", summary.Poems,
			"poemHashtags", summary.PoemHashtags,
			"blocks", summary.Blocks,
			"follows", summary.Follows,
			"poemLikes", summary.PoemLikes,
			"reposts", summary.Reposts,
			"comments", summary.Comments,
			"elapsedMs", summary.ElapsedMs,
			"seed", cfg.Seed,
			"anchor", cfg.Anchor.UTC().Format(time.RFC3339),
			"reset", cfg.Reset,
		)
	}

	return summary, nil
}

type rowCounter interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func ensureDatabaseEmpty(ctx context.Context, q rowCounter) error {
	var usersCount, poemsCount int64
	err := q.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM users), (SELECT COUNT(*) FROM poems)`).Scan(&usersCount, &poemsCount)
	if err != nil {
		return fmt.Errorf("check existing rows: %w", err)
	}
	if usersCount > 0 || poemsCount > 0 {
		return fmt.Errorf("database is not empty (users=%d, poems=%d); re-run with --reset to truncate before seeding", usersCount, poemsCount)
	}
	return nil
}

func copyInChunks[T any](ctx context.Context, tx pgx.Tx, table string, cols []string, rows []T, mapRow func(T) []any) error {
	for start := 0; start < len(rows); start += copyBatchSize {
		end := start + copyBatchSize
		if end > len(rows) {
			end = len(rows)
		}
		batch := rows[start:end]
		idx := 0
		src := pgx.CopyFromFunc(func() ([]any, error) {
			if idx >= len(batch) {
				return nil, nil
			}
			row := mapRow(batch[idx])
			idx++
			return row, nil
		})
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{table}, cols, src); err != nil {
			return fmt.Errorf("copy into %s [%d:%d]: %w", table, start, end, err)
		}
	}
	return nil
}

func copyAllTables(ctx context.Context, tx pgx.Tx, ds *seedDataset) error {
	if err := copyInChunks(ctx, tx, "users", []string{
		"id", "email", "username", "display_name", "password_hash",
		"role", "status", "email_verified", "age_confirmed_at", "terms_accepted_at",
		"bio", "location", "influences", "theme", "interface_language",
		"primary_language", "selected_languages", "followers_count", "following_count",
		"poems_count", "token_version", "created_at", "updated_at",
	}, ds.Users, func(u seedUser) []any {
		return []any{
			u.ID, u.Email, u.Username, u.DisplayName, u.PasswordHash,
			u.Role, u.Status, u.EmailVerified, u.AgeConfirmedAt, u.TermsAcceptedAt,
			u.Bio, u.Location, u.Influences, u.Theme, u.InterfaceLanguage,
			u.PrimaryLanguage, u.SelectedLanguages, u.FollowersCount, u.FollowingCount,
			u.PoemsCount, u.TokenVersion, u.CreatedAt, u.UpdatedAt,
		}
	}); err != nil {
		return err
	}

	if err := copyInChunks(ctx, tx, "hashtags", []string{
		"id", "normalized_tag", "display_tag", "created_at",
	}, ds.Hashtags, func(h seedHashtag) []any {
		return []any{h.ID, h.NormalizedTag, h.DisplayTag, h.CreatedAt}
	}); err != nil {
		return err
	}

	if err := copyInChunks(ctx, tx, "poems", []string{
		"id", "author_id", "title", "content", "language",
		"secondary_languages", "status", "is_hidden", "prosody_result", "search_text",
		"likes_count", "comments_count", "reposts_count", "published_at",
		"created_at", "updated_at",
	}, ds.Poems, func(p seedPoem) []any {
		return []any{
			p.ID, p.AuthorID, p.Title, p.Content, p.Language,
			p.SecondaryLanguages, p.Status, p.IsHidden, json.RawMessage(p.ProsodyResult), p.SearchText,
			p.LikesCount, p.CommentsCount, p.RepostsCount, p.PublishedAt,
			p.CreatedAt, p.UpdatedAt,
		}
	}); err != nil {
		return err
	}

	if err := copyInChunks(ctx, tx, "poem_hashtags", []string{
		"poem_id", "hashtag_id",
	}, ds.PoemHashtags, func(ph seedPoemHashtag) []any {
		return []any{ph.PoemID, ph.HashtagID}
	}); err != nil {
		return err
	}

	if err := copyInChunks(ctx, tx, "blocks", []string{
		"blocker_id", "blocked_id", "created_at",
	}, ds.Blocks, func(b seedBlock) []any {
		return []any{b.BlockerID, b.BlockedID, b.CreatedAt}
	}); err != nil {
		return err
	}

	if err := copyInChunks(ctx, tx, "follows", []string{
		"follower_id", "following_id", "created_at",
	}, ds.Follows, func(f seedFollow) []any {
		return []any{f.FollowerID, f.FollowingID, f.CreatedAt}
	}); err != nil {
		return err
	}

	if err := copyInChunks(ctx, tx, "poem_likes", []string{
		"user_id", "poem_id", "created_at",
	}, ds.PoemLikes, func(l seedPoemLike) []any {
		return []any{l.UserID, l.PoemID, l.CreatedAt}
	}); err != nil {
		return err
	}

	if err := copyInChunks(ctx, tx, "reposts", []string{
		"id", "user_id", "poem_id", "created_at",
	}, ds.Reposts, func(r seedRepost) []any {
		return []any{r.ID, r.UserID, r.PoemID, r.CreatedAt}
	}); err != nil {
		return err
	}

	commentCols := []string{
		"id", "poem_id", "author_id", "parent_id", "reply_to_user_id",
		"content", "likes_count", "replies_count", "created_at", "updated_at",
	}
	mapComment := func(c seedComment) []any {
		return []any{
			c.ID, c.PoemID, c.AuthorID, c.ParentID, c.ReplyToUserID,
			c.Content, c.LikesCount, c.RepliesCount, c.CreatedAt, c.UpdatedAt,
		}
	}
	if err := copyInChunks(ctx, tx, "comments", commentCols, ds.TopComments, mapComment); err != nil {
		return err
	}
	return copyInChunks(ctx, tx, "comments", commentCols, ds.Replies, mapComment)
}

var _ = (*pgxpool.Pool)(nil)
