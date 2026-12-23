package repository

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"io/fs"
	"net/url"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// The released migrations explicitly inspect public, so each scenario uses a
// brand-new database rather than a search_path in a shared database. Never
// select the server or database from ordinary application configuration.
func catalogTestDB(t *testing.T) *sql.DB {
	t.Helper()
	raw := os.Getenv("CATALOG_MIGRATION_TEST_DSN")
	if raw == "" {
		t.Skip("set CATALOG_MIGRATION_TEST_DSN to run against disposable local PostgreSQL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "postgres" || u.Hostname() != "127.0.0.1" || u.Path != "/postgres" || u.RawQuery != "sslmode=disable" {
		t.Fatal("expected a disposable local PostgreSQL URL on 127.0.0.1 using /postgres?sslmode=disable")
	}
	admin, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close()) })
	var b [10]byte
	_, err = rand.Read(b[:])
	require.NoError(t, err)
	name := "catalog_test_" + hex.EncodeToString(b[:])
	_, err = admin.ExecContext(t.Context(), "CREATE DATABASE "+pq.QuoteIdentifier(name))
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := admin.ExecContext(ctx, "DROP DATABASE "+pq.QuoteIdentifier(name))
		require.NoError(t, err)
	})
	u.Path = "/" + name
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	db.SetMaxOpenConns(1)
	return db
}

func TestApplyMigrationsSubscriptionCatalog(t *testing.T) {
	files, err := fs.Glob(migrations.FS, "*.sql")
	require.NoError(t, err)
	before := func(name string) fstest.MapFS {
		mapped := fstest.MapFS{}
		for _, file := range files {
			if file >= name {
				continue
			}
			data, err := migrations.FS.ReadFile(file)
			require.NoError(t, err)
			mapped[file] = &fstest.MapFile{Data: data}
		}
		return mapped
	}
	t.Run("clean install and repeat", func(t *testing.T) {
		db := catalogTestDB(t)
		for i := 0; i < 2; i++ {
			require.NoError(t, ApplyMigrations(t.Context(), db))
			var complete bool
			require.NoError(t, db.QueryRow(`SELECT
				(SELECT count(*) FROM schema_migrations)=$1
				AND NOT EXISTS(SELECT 1 FROM subscription_plans)
				AND to_regclass('gemini_cached_contents') IS NOT NULL
				AND to_regclass('media_user_tiers') IS NOT NULL`, len(files)).Scan(&complete))
			require.True(t, complete)
		}
	})
	t.Run("236 on existing install, incomplete sources without v2", func(t *testing.T) {
		db := catalogTestDB(t)
		require.NoError(t, applyMigrationsFS(t.Context(), db, before(catalogLegacy)))
		// Original 236 already committed before 239 rolled back.
		data, err := migrations.FS.ReadFile(catalogLegacy)
		require.NoError(t, err)
		_, err = db.Exec(string(data))
		require.NoError(t, err)
		_, err = db.Exec("INSERT INTO schema_migrations(filename,checksum) VALUES($1,$2)", catalogLegacy, migrationChecksum(string(data)))
		require.NoError(t, err)
		require.NoError(t, applyMigrationsFS(t.Context(), db, before(catalogSeed)))
		_, err = db.Exec(`INSERT INTO groups(name) VALUES ('国模 gm x0.35'),('Gemini'),('Grok');
			INSERT INTO accounts(name,platform,type) VALUES ('test','openai','apikey');
			INSERT INTO account_groups(account_id,group_id) SELECT a.id,g.id FROM accounts a,groups g WHERE g.name='国模 gm x0.35';
			CREATE TEMP TABLE original_plans AS TABLE subscription_plans`)
		require.NoError(t, err)
		require.NoError(t, ApplyMigrations(t.Context(), db))
		var intact bool
		require.NoError(t, db.QueryRow(`SELECT (SELECT count(*) FROM subscription_plans)=12 AND
			NOT EXISTS(TABLE original_plans EXCEPT TABLE subscription_plans) AND EXISTS(
				SELECT 1 FROM groups g JOIN account_groups ag ON ag.group_id=g.id WHERE g.name='国模 gm x0.35' AND g.deleted_at IS NULL)`).Scan(&intact))
		require.True(t, intact)
	})
	t.Run("40 formal and 4 retired GPT plans", func(t *testing.T) {
		db := catalogTestDB(t)
		require.NoError(t, applyMigrationsFS(t.Context(), db, before(catalogLegacy)))
		_, err := db.Exec(`INSERT INTO groups(name) VALUES ('下游-ccmax-claude'),('下游-kiro-claude-90%缓'),('openai-plus'),('Gemini'),
			('国模 gm x0.35'),('Grok'),('jp-image'),('jp-gemini-image');
			INSERT INTO accounts(name,platform,type) VALUES ('test','openai','apikey');
			INSERT INTO account_groups(account_id,group_id) SELECT a.id,g.id FROM accounts a,groups g WHERE a.name='test'`)
		require.NoError(t, err)
		require.NoError(t, applyMigrationsFS(t.Context(), db, before(catalogCurrency)))
		_, err = db.Exec(`CREATE TEMP TABLE retired AS SELECT * FROM subscription_plans WHERE product_name='GPT 订阅' AND NOT for_sale;
			UPDATE subscription_plans SET name='Pro' WHERE product_name='GPT 订阅' AND name='Basic'`)
		require.NoError(t, err)
		require.ErrorContains(t, ApplyMigrations(t.Context(), db), "incomplete subscription catalog")
		var unchanged bool
		require.NoError(t, db.QueryRow(`SELECT NOT EXISTS(SELECT 1 FROM schema_migrations WHERE filename=$1)
			AND NOT EXISTS(SELECT 1 FROM subscription_plans WHERE currency='CNY')`, catalogCurrency).Scan(&unchanged))
		require.True(t, unchanged)
		_, err = db.Exec(`UPDATE subscription_plans SET name='Basic' WHERE product_name='GPT 订阅' AND name='Pro' AND sort_order=3010`)
		require.NoError(t, err)
		require.NoError(t, ApplyMigrations(t.Context(), db))
		var intact bool
		require.NoError(t, db.QueryRow(`SELECT (SELECT count(*) FROM retired)=4 AND
			NOT EXISTS(TABLE retired EXCEPT TABLE subscription_plans)
			AND (SELECT count(*) FROM subscription_plans WHERE currency='CNY')=40
			AND EXISTS (SELECT 1 FROM groups g JOIN account_groups ag ON ag.group_id=g.id WHERE g.name='国模 gm x0.35' AND g.deleted_at IS NULL)
			AND to_regclass('pg_temp.subscription_plans') IS NULL AND to_regclass('pg_temp.groups') IS NULL`).Scan(&intact))
		require.True(t, intact)
		_, err = db.Exec(`UPDATE subscription_plans SET price=13.37 WHERE product_name='GPT 订阅' AND name='Basic'`)
		require.NoError(t, err)
		require.NoError(t, ApplyMigrations(t.Context(), db))
		require.NoError(t, db.QueryRow(`SELECT price=13.37 FROM subscription_plans WHERE product_name='GPT 订阅' AND name='Basic'`).Scan(&intact))
		require.True(t, intact)
	})
}
