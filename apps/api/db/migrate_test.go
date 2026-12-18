package db_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/umarshahzad-dev/qafia/apps/api/db"
	internaldb "github.com/umarshahzad-dev/qafia/apps/api/internal/db"
)

func startPostgres(t *testing.T) (context.Context, string, *pgxpool.Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)

	pgContainer, err := postgres.Run(ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("qafia_test"),
		postgres.WithUsername("qafia"),
		postgres.WithPassword("qafia"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start postgres container: %v", err)
	}
	t.Cleanup(func() {
		if termErr := testcontainers.TerminateContainer(pgContainer); termErr != nil {
			t.Errorf("terminate postgres container: %v", termErr)
		}
	})

	connStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("get connection string: %v", err)
	}

	pool, err := pgxpool.New(ctx, connStr)
	if err != nil {
		t.Fatalf("create pgx pool: %v", err)
	}
	t.Cleanup(pool.Close)

	return ctx, connStr, pool
}

func withRollbackTx(ctx context.Context, t *testing.T, pool *pgxpool.Pool, fn func(pgx.Tx)) {
	t.Helper()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	defer func() {
		if rbErr := tx.Rollback(ctx); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) {
			t.Errorf("rollback tx: %v", rbErr)
		}
	}()
	fn(tx)
}

func expectSQLState(ctx context.Context, t *testing.T, tx pgx.Tx, spName string, expectedCode string, query string, args ...any) {
	t.Helper()
	if _, err := tx.Exec(ctx, "SAVEPOINT "+spName); err != nil {
		t.Fatalf("create savepoint %s: %v", spName, err)
	}
	_, execErr := tx.Exec(ctx, query, args...)
	if _, rbErr := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT "+spName); rbErr != nil {
		t.Fatalf("rollback to savepoint %s: %v", spName, rbErr)
	}
	if execErr == nil {
		t.Fatalf("expected SQLSTATE %s for query %q, but succeeded", expectedCode, query)
	}
	var pgErr *pgconn.PgError
	if !errors.As(execErr, &pgErr) {
		t.Fatalf("expected PgError (SQLSTATE %s), got %T: %v", expectedCode, execErr, execErr)
	}
	if pgErr.Code != expectedCode {
		t.Fatalf("expected SQLSTATE %s, got %s (%s)", expectedCode, pgErr.Code, pgErr.Message)
	}
}

func mustNewUUIDv7(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("uuid.NewV7: %v", err)
	}
	return id
}

func TestMigrationsAndSchema(t *testing.T) {
	ctx, connStr, pool := startPostgres(t)

	t.Run("R4a_MigrateUp_Idempotent", func(t *testing.T) {
		if err := db.MigrateUp(ctx, ""); err == nil {
			t.Fatal("expected error for empty databaseURL")
		}
		if err := db.MigrateUp(ctx, connStr); err != nil {
			t.Fatalf("first MigrateUp failed: %v", err)
		}
		if err := db.MigrateUp(ctx, connStr); err != nil {
			t.Fatalf("second MigrateUp (idempotent) failed: %v", err)
		}
	})

	t.Run("R4b_Extensions", func(t *testing.T) {
		for _, ext := range []string{"pgcrypto", "pg_trgm"} {
			var exists bool
			err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = $1)`, ext).Scan(&exists)
			if err != nil {
				t.Fatalf("check extension %s: %v", ext, err)
			}
			if !exists {
				t.Fatalf("expected extension %s to exist", ext)
			}
		}
	})

	t.Run("R4c_TablesAndIndexes", func(t *testing.T) {
		expectedTables := []string{
			"languages",
			"users",
			"media_assets",
			"refresh_tokens",
			"auth_tokens",
			"poems",
			"hashtags",
			"poem_hashtags",
			"collections",
			"collection_poems",
			"follows",
			"blocks",
			"poem_likes",
			"reposts",
			"comments",
			"comment_likes",
			"notifications",
			"notification_preferences",
			"ai_jobs",
			"poem_ai_analyses",
			"reports",
			"admin_audit_logs",
		}
		rows, err := pool.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = 'public'`)
		if err != nil {
			t.Fatalf("query pg_tables: %v", err)
		}
		defer rows.Close()

		foundTables := make(map[string]bool)
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatalf("scan table name: %v", err)
			}
			foundTables[name] = true
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("iterate tables: %v", err)
		}

		for _, tbl := range expectedTables {
			if !foundTables[tbl] {
				t.Errorf("missing expected table: %s", tbl)
			}
		}
		// 22 domain tables + schema_migrations managed by golang-migrate
		if len(foundTables) != len(expectedTables)+1 {
			t.Errorf("expected %d tables (22 domain + schema_migrations), got %d: %v", len(expectedTables)+1, len(foundTables), foundTables)
		}

		expectedIndexes := []string{
			"idx_users_email_unique",
			"idx_users_username_unique",
			"idx_users_username_trgm",
			"idx_users_display_name_trgm",
			"idx_users_selected_langs_gin",
			"idx_users_active_id",
			"idx_users_suspended_id",
			"idx_media_assets_pending_cleanup",
			"idx_media_assets_deleted_cleanup",
			"idx_media_assets_owner",
			"idx_refresh_tokens_user",
			"idx_refresh_tokens_family",
			"idx_refresh_tokens_expiry",
			"idx_auth_tokens_user_purpose",
			"idx_poems_published_lang_recent",
			"idx_poems_published_recent",
			"idx_poems_for_you_hot_cover",
			"idx_poems_for_you_lang_cover",
			"idx_poems_for_you_eng20_cover",
			"idx_poems_for_you_eng80_cover",
			"idx_poems_author_status",
			"idx_poems_author_updated",
			"idx_poems_search_vector",
			"idx_poems_search_text_trgm",
			"idx_poems_title_trgm",
			"idx_poem_hashtags_hashtag",
			"idx_collections_owner",
			"idx_collection_poems_added",
			"idx_collection_poems_poem",
			"idx_follows_following",
			"idx_follows_follower_recent",
			"idx_blocks_blocked",
			"idx_blocks_blocker_recent",
			"idx_poem_likes_poem",
			"idx_reposts_user_recent",
			"idx_reposts_poem",
			"idx_comments_poem_top",
			"idx_comments_parent_replies",
			"idx_comments_author",
			"idx_comment_likes_comment",
			"idx_notifications_recipient_feed",
			"idx_notifications_recipient_unread",
			"idx_notifications_retention",
			"idx_ai_jobs_user_recent",
			"idx_ai_jobs_active_lock",
			"idx_reports_open_queue",
			"idx_reports_target",
			"idx_admin_audit_logs_recent",
		}
		idxRows, err := pool.Query(ctx, `SELECT indexname FROM pg_indexes WHERE schemaname = 'public' AND indexname LIKE 'idx_%'`)
		if err != nil {
			t.Fatalf("query pg_indexes: %v", err)
		}
		defer idxRows.Close()

		foundIndexes := make(map[string]bool)
		for idxRows.Next() {
			var name string
			if err := idxRows.Scan(&name); err != nil {
				t.Fatalf("scan index name: %v", err)
			}
			foundIndexes[name] = true
		}
		if err := idxRows.Err(); err != nil {
			t.Fatalf("iterate indexes: %v", err)
		}

		for _, idx := range expectedIndexes {
			if !foundIndexes[idx] {
				t.Errorf("missing expected index: %s", idx)
			}
		}
		if len(foundIndexes) != len(expectedIndexes) {
			t.Errorf("expected %d custom idx_* indexes, got %d", len(expectedIndexes), len(foundIndexes))
		}
	})

	t.Run("R4d_Sqlc_Languages", func(t *testing.T) {
		q := internaldb.New(pool)
		langs, err := q.ListActiveLanguages(ctx)
		if err != nil {
			t.Fatalf("ListActiveLanguages: %v", err)
		}
		expected := []internaldb.Language{
			{Code: "en", Name: "English", NativeName: "English", Direction: "ltr", IsActive: true, SortOrder: 1},
			{Code: "ur", Name: "Urdu", NativeName: "اردو", Direction: "rtl", IsActive: true, SortOrder: 2},
			{Code: "tr", Name: "Turkish", NativeName: "Türkçe", Direction: "ltr", IsActive: true, SortOrder: 3},
			{Code: "bn", Name: "Bengali", NativeName: "বাংলা", Direction: "ltr", IsActive: true, SortOrder: 4},
			{Code: "ar", Name: "Arabic", NativeName: "العربية", Direction: "rtl", IsActive: true, SortOrder: 5},
		}
		if len(langs) != len(expected) {
			t.Fatalf("expected %d languages, got %d", len(expected), len(langs))
		}
		for i, want := range expected {
			if langs[i] != want {
				t.Errorf("language[%d]: got %+v, want %+v", i, langs[i], want)
			}
		}

		gotUr, err := q.GetLanguageByCode(ctx, "ur")
		if err != nil {
			t.Fatalf("GetLanguageByCode(ur): %v", err)
		}
		if gotUr != expected[1] {
			t.Errorf("GetLanguageByCode(ur): got %+v, want %+v", gotUr, expected[1])
		}

		if _, err := q.GetLanguageByCode(ctx, "xx"); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("GetLanguageByCode(xx): expected pgx.ErrNoRows, got %v", err)
		}
	})

	t.Run("R4e_Constraints_And_Search", func(t *testing.T) {
		const sqlCheckViolation = "23514"

		withRollbackTx(ctx, t, pool, func(tx pgx.Tx) {
			userA := mustNewUUIDv7(t)
			userB := mustNewUUIDv7(t)
			now := time.Now().UTC()

			insertUserSQL := `
				INSERT INTO users (id, email, username, display_name, age_confirmed_at, terms_accepted_at, primary_language, selected_languages)
				VALUES ($1, $2, $3, $4, $5, $5, $6, $7)`

			// Lowercase email check
			expectSQLState(ctx, t, tx, "sp_email_upper", sqlCheckViolation,
				insertUserSQL, userA, "Poet@Example.com", "poet_one", "Poet One", now, "en", []string{"en"})

			// Username regex check
			expectSQLState(ctx, t, tx, "sp_username_bad", sqlCheckViolation,
				insertUserSQL, userA, "poet@example.com", "Bad-Name", "Poet One", now, "en", []string{"en"})

			// primary_language = ANY(selected_languages)
			expectSQLState(ctx, t, tx, "sp_primary_not_selected", sqlCheckViolation,
				insertUserSQL, userA, "poet@example.com", "poet_one", "Poet One", now, "ur", []string{"en"})

			// Valid users A and B
			if _, err := tx.Exec(ctx, insertUserSQL, userA, "poeta@example.com", "poet_a", "Poet A", now, "en", []string{"en", "ur"}); err != nil {
				t.Fatalf("insert userA: %v", err)
			}
			if _, err := tx.Exec(ctx, insertUserSQL, userB, "poetb@example.com", "poet_b", "Poet B", now, "ur", []string{"ur"}); err != nil {
				t.Fatalf("insert userB: %v", err)
			}

			// Media size limits: avatar <= 2MB (2097152), cover <= 5MB (5242880)
			avatarID := mustNewUUIDv7(t)
			coverID := mustNewUUIDv7(t)
			insertMediaSQL := `
				INSERT INTO media_assets (id, owner_id, purpose, storage_key, mime_type, size_bytes)
				VALUES ($1, $2, $3, $4, 'image/webp', $5)`

			expectSQLState(ctx, t, tx, "sp_avatar_too_big", sqlCheckViolation,
				insertMediaSQL, avatarID, userA, "avatar", "avatars/too-big.webp", 2097153)
			expectSQLState(ctx, t, tx, "sp_cover_too_big", sqlCheckViolation,
				insertMediaSQL, coverID, userA, "cover", "covers/too-big.webp", 5242881)

			if _, err := tx.Exec(ctx, insertMediaSQL, avatarID, userA, "avatar", "avatars/ok.webp", 2097152); err != nil {
				t.Fatalf("insert valid avatar: %v", err)
			}
			if _, err := tx.Exec(ctx, insertMediaSQL, coverID, userA, "cover", "covers/ok.webp", 5242880); err != nil {
				t.Fatalf("insert valid cover: %v", err)
			}

			// users.avatar_media_id ON DELETE SET NULL
			if _, err := tx.Exec(ctx, `UPDATE users SET avatar_media_id = $1 WHERE id = $2`, avatarID, userA); err != nil {
				t.Fatalf("attach avatar: %v", err)
			}
			if _, err := tx.Exec(ctx, `DELETE FROM media_assets WHERE id = $1`, avatarID); err != nil {
				t.Fatalf("delete avatar: %v", err)
			}
			var gotAvatar uuid.NullUUID
			if err := tx.QueryRow(ctx, `SELECT avatar_media_id FROM users WHERE id = $1`, userA).Scan(&gotAvatar); err != nil {
				t.Fatalf("query avatar_media_id: %v", err)
			}
			if gotAvatar.Valid {
				t.Fatalf("expected avatar_media_id to be NULL after media deletion, got %s", gotAvatar.UUID)
			}

			// Poem constraints: published_at required when published; primary language not in secondary_languages
			poemID := mustNewUUIDv7(t)
			insertPoemSQL := `
				INSERT INTO poems (id, author_id, title, content, language, secondary_languages, status, search_text, published_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`

			expectSQLState(ctx, t, tx, "sp_poem_pub_no_ts", sqlCheckViolation,
				insertPoemSQL, poemID, userA, "Moonlit Verse", "Lines under silver stars tonight.", "en", []string{}, "published", "moonlit verse", nil)
			expectSQLState(ctx, t, tx, "sp_poem_sec_dup", sqlCheckViolation,
				insertPoemSQL, poemID, userA, "Moonlit Verse", "Lines under silver stars tonight.", "en", []string{"en"}, "draft", "moonlit verse", nil)

			if _, err := tx.Exec(ctx, insertPoemSQL, poemID, userA, "Ghazal Moonlight", "Shadows drift across quiet courtyards.", "en", []string{"ur"}, "published", "ghazal moonlight", now); err != nil {
				t.Fatalf("insert valid published poem: %v", err)
			}

			// Self-follow and self-block rejection
			expectSQLState(ctx, t, tx, "sp_self_follow", sqlCheckViolation,
				`INSERT INTO follows (follower_id, following_id) VALUES ($1, $1)`, userA)
			expectSQLState(ctx, t, tx, "sp_self_block", sqlCheckViolation,
				`INSERT INTO blocks (blocker_id, blocked_id) VALUES ($1, $1)`, userA)

			// comments.author_id ON DELETE SET NULL
			commentID := mustNewUUIDv7(t)
			if _, err := tx.Exec(ctx, `INSERT INTO comments (id, poem_id, author_id, content) VALUES ($1, $2, $3, $4)`,
				commentID, poemID, userB, "Beautiful meter."); err != nil {
				t.Fatalf("insert comment: %v", err)
			}
			if _, err := tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, userB); err != nil {
				t.Fatalf("delete commenter userB: %v", err)
			}
			var gotCommentAuthor uuid.NullUUID
			if err := tx.QueryRow(ctx, `SELECT author_id FROM comments WHERE id = $1`, commentID).Scan(&gotCommentAuthor); err != nil {
				t.Fatalf("query comment author_id: %v", err)
			}
			if gotCommentAuthor.Valid {
				t.Fatalf("expected comments.author_id to be NULL after user deletion, got %s", gotCommentAuthor.UUID)
			}

			// poems.search_vector FTS + pg_trgm % matching
			var ftsMatched uuid.UUID
			if err := tx.QueryRow(ctx, `
				SELECT id FROM poems
				WHERE status = 'published' AND is_hidden = FALSE
				  AND search_vector @@ plainto_tsquery('simple', 'moonlight')`,
			).Scan(&ftsMatched); err != nil {
				t.Fatalf("FTS search query: %v", err)
			}
			if ftsMatched != poemID {
				t.Fatalf("FTS matched %s, want %s", ftsMatched, poemID)
			}

			var trgmMatched uuid.UUID
			if err := tx.QueryRow(ctx, `
				SELECT id FROM poems
				WHERE status = 'published' AND is_hidden = FALSE
				  AND search_text % 'ghazal moonliht'`,
			).Scan(&trgmMatched); err != nil {
				t.Fatalf("pg_trgm search query: %v", err)
			}
			if trgmMatched != poemID {
				t.Fatalf("pg_trgm matched %s, want %s", trgmMatched, poemID)
			}
		})
	})
}
