package medialibrary

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/mediastore"
	"github.com/lib/pq"
)

// Opt in with MEDIA_LIBRARY_TEST_DSN pointing at a disposable PostgreSQL
// database. A unique schema per test keeps every pooled connection isolated;
// the application's ordinary database configuration is never consulted.
func pgLibrary(t *testing.T) *Library {
	t.Helper()
	dsn := os.Getenv("MEDIA_LIBRARY_TEST_DSN")
	if dsn == "" {
		t.Skip("set MEDIA_LIBRARY_TEST_DSN to run PostgreSQL integration tests")
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Host == "" || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("expected a PostgreSQL URL in MEDIA_LIBRARY_TEST_DSN")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal("cannot initialize PostgreSQL integration database")
	}
	t.Cleanup(func() { _ = admin.Close() })
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		t.Fatal(err)
	}
	schema := "media_test_" + hex.EncodeToString(id[:])
	if _, err = admin.ExecContext(t.Context(), "CREATE SCHEMA "+pq.QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, "DROP SCHEMA "+pq.QuoteIdentifier(schema)+" CASCADE"); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	q := u.Query()
	q.Set("search_path", schema)
	q.Set("statement_timeout", "10000")
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal("cannot initialize PostgreSQL integration schema")
	}
	t.Cleanup(func() { _ = db.Close() })
	var got string
	if err := db.QueryRowContext(t.Context(), "SELECT current_schema()").Scan(&got); err != nil || got != schema {
		t.Fatalf("invalid schema search_path: %v", err)
	}
	mustSQL(t, db, `CREATE TABLE users (
 id BIGINT PRIMARY KEY, balance NUMERIC(20,8) NOT NULL DEFAULT 0,
 frozen_balance NUMERIC(20,8) NOT NULL DEFAULT 0,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),deleted_at TIMESTAMPTZ);
 INSERT INTO users (id,balance) VALUES (1,10),(2,10),(3,10);
 UPDATE users SET deleted_at=now() WHERE id=3`)
	mustSQL(t, db, `CREATE TABLE usage_logs (user_id BIGINT NOT NULL, actual_cost NUMERIC(20,10) NOT NULL, billing_type SMALLINT DEFAULT 0);
  INSERT INTO usage_logs VALUES(2,500,1)`)
	for _, migrationName := range []string{"264_media_library.sql", "265_media_spend_tiers.sql", "266_media_spend_index_notx.sql", "267_media_access_quotes.sql", "269_media_direct_access.sql"} {
		migration, err := os.ReadFile("../../migrations/" + migrationName)
		if err != nil {
			t.Fatal(err)
		}
		mustSQL(t, db, string(migration))
	}
	return &Library{DB: db, Backend: "local", MaxUpload: GB}
}

func mustSQL(t *testing.T, db *sql.DB, stmt string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), stmt, args...); err != nil {
		t.Fatal(err)
	}
}

func pgStore(t *testing.T) mediastore.Store {
	t.Helper()
	t.Setenv("MEDIA_LOCAL_DIR", t.TempDir())
	s, err := mediastore.NewLocalFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func setNormalPlan(t *testing.T, l *Library, p Plan) {
	t.Helper()
	plans, err := l.Plans(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 3 || plans[0].Tier != "normal" || plans[1].Tier != "vip" || plans[2].Tier != "svip" {
		t.Fatalf("plans: %+v", plans)
	}
	p.Tier = "normal"
	plans[0] = p
	if err := l.SavePlans(t.Context(), plans); err != nil {
		t.Fatal(err)
	}
}

func settings(t *testing.T, l *Library, consent *Consent) Usage {
	t.Helper()
	u, err := l.Settings(t.Context(), 1, "", consent)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func assertBalance(t *testing.T, l *Library, want float64) {
	t.Helper()
	var got float64
	if err := l.DB.QueryRowContext(t.Context(), "SELECT balance FROM users WHERE id=1").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if math.Abs(want-got) > 1e-9 {
		t.Errorf("balance=%v want %v", got, want)
	}
}

func saveVideo(t *testing.T, l *Library, s mediastore.Store) Asset {
	t.Helper()
	a, err := l.Save(t.Context(), 1, Asset{Name: "test.mp4", Kind: "video", Size: 10, MIME: "video/mp4", Job: "video-123"}, []byte("poster"), s, strings.NewReader("1234567890"))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestMediaPGListReturnsPageQueryFailure(t *testing.T) {
	l := pgLibrary(t)
	// Keep the folder and count queries valid, but fail the page SELECT.
	mustSQL(t, l.DB, "ALTER TABLE media_assets RENAME COLUMN thumbnail TO missing_thumbnail")
	_, err := l.List(t.Context(), 1, Query{Page: 1, Size: 20})
	var pgErr *pq.Error
	if !errors.As(err, &pgErr) || pgErr.Code != "42703" {
		t.Fatalf("expected undefined column error from list, got %v", err)
	}
}

func TestMediaPGPlansAndAccess(t *testing.T) {
	l, s := pgLibrary(t), pgStore(t)
	ctx := t.Context()
	for _, uid := range []int64{3, 42} {
		if _, err := l.Settings(ctx, uid, "", nil); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("invalid user: %v", err)
		}
	}
	p := Plan{Storage: 100, Traffic: 80, Rate: 0.7, Allow: true}
	setNormalPlan(t, l, p)
	if _, err := l.Settings(ctx, 1, "", &Consent{Enabled: true, Rate: 0.8, Cap: 1}); !errors.Is(err, ErrConsent) {
		t.Errorf("stale price: %v", err)
	}
	consent := &Consent{Enabled: true, Rate: 0.7, Cap: 1}
	if !settings(t, l, consent).Enabled {
		t.Fatal("missing consent")
	}
	p.Storage++
	setNormalPlan(t, l, p)
	if !settings(t, l, nil).Enabled {
		t.Error("storage-only change revoked consent")
	}
	p.Traffic++
	setNormalPlan(t, l, p)
	if settings(t, l, nil).Enabled {
		t.Error("traffic change must require consent")
	}
	settings(t, l, consent)
	p.Rate = 1
	setNormalPlan(t, l, p)
	if settings(t, l, nil).Enabled {
		t.Error("rate change must require consent")
	}
	settings(t, l, &Consent{Enabled: true, Rate: 1, Cap: 1})
	if u, err := l.Settings(ctx, 1, "vip", nil); err != nil || u.Enabled || u.Tier != "vip" || u.Cap != 0 {
		t.Fatalf("tier: %+v %v", u, err)
	}
	a := saveVideo(t, l, s)
	if _, err := l.Get(ctx, 2, a.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("foreign asset: %v", err)
	}
	if _, err := l.ByJob(ctx, 2, a.Job); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("foreign job: %v", err)
	}
	if _, err := l.Thumbnail(ctx, 2, a.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("foreign thumbnail: %v", err)
	}
	if _, err := l.Poster(ctx, 2, a.ID, []byte("other")); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("foreign poster: %v", err)
	}
	if _, err := l.Edit(ctx, 2, a.ID, Changes{}); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("foreign edit: %v", err)
	}
	if err := l.Delete(ctx, 2, a.ID, s); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("foreign delete: %v", err)
	}
	if p, err := l.List(ctx, 2, Query{Page: 1, Size: 20}); err != nil || p.Total != 0 || p.Usage.Used != 0 {
		t.Errorf("foreign list: %+v %v", p, err)
	}
	folder, name, fav := "clips", "New clip", true
	if _, err := l.Edit(ctx, 1, a.ID, Changes{Name: &name, Folder: &folder, Favorite: &fav}); err != nil {
		t.Fatal(err)
	}
	q := Query{Page: 1, Size: 20, Kind: "video", Favorite: true, Text: "CLIP", Folder: folder}
	if p, err := l.List(ctx, 1, q); err != nil || p.Total != 1 || len(p.Items) != 1 || p.Items[0].ID != a.ID || p.Usage.Used != 10 {
		t.Errorf("list: %+v %v", p, err)
	}
	if b, err := l.Thumbnail(ctx, 1, a.ID); err != nil || string(b) != "poster" {
		t.Errorf("poster: %v", err)
	}
}

func TestMediaPGConcurrentQuota(t *testing.T) {
	l, s := pgLibrary(t), pgStore(t)
	ctx := t.Context()
	setNormalPlan(t, l, Plan{Storage: 10, Traffic: 100})
	start := make(chan struct{})
	const workers = 2
	done := make(chan error, workers)
	for range workers {
		go func() {
			<-start
			_, err := l.Save(ctx, 1, Asset{Name: "sample.png", Kind: "image", MIME: "image/png", Size: 6}, nil, s, bytes.NewReader(make([]byte, 6)))
			done <- err
		}()
	}
	close(start)
	successes := 0
	for range workers {
		if err := <-done; err == nil {
			successes++
		} else if !errors.Is(err, ErrCapacity) {
			t.Error(err)
		}
	}
	files, err := os.ReadDir(filepath.Join(os.Getenv("MEDIA_LOCAL_DIR"), "u1"))
	if err != nil || len(files) != 1 || successes != 1 || settings(t, l, nil).Used != 6 {
		t.Fatalf("successes=%d files=%d err=%v", successes, len(files), err)
	}
}

func TestMediaPGFreeGrants(t *testing.T) {
	l, s := pgLibrary(t), pgStore(t)
	ctx := t.Context()
	a := saveVideo(t, l, s)
	for _, uid := range []int64{1, 2} {
		saved, e := l.SavedJobs(ctx, uid, []string{a.Job, "unknown"})
		if e != nil || uid == 1 && saved[a.Job] != a.ID || uid == 2 && len(saved) != 0 {
			t.Fatalf("history association user %d: %v %v", uid, saved, e)
		}
	}
	for _, purpose := range []string{"play", "download", "reference"} {
		q := quote(t, l, a, purpose)
		if (purpose == "reference" && q.Free != 0) || (purpose != "reference" && q.Free != a.Size) {
			t.Fatalf("bad grant %+v", q)
		}
		confirm(t, l, a, q)
	}
	if u := settings(t, l, nil); u.Free != 20 || u.Transferred != 10 || u.Cost != 0 {
		t.Fatalf("grants %+v", u)
	}
	mustSQL(t, l.DB, "UPDATE media_transfers SET period='2000-01'")
	if err := l.Delete(ctx, 1, a.ID, s); err != nil {
		t.Fatal(err)
	}
	if u := settings(t, l, nil); u.Free != 0 || u.Transferred != 0 || u.Used != 0 {
		t.Fatalf("reset %+v", u)
	}
	firstID := a.ID
	a = saveVideo(t, l, s)
	if firstID == a.ID {
		t.Fatal("expected new asset ID")
	}
	for _, purpose := range []string{"play", "download"} {
		q := quote(t, l, a, purpose)
		if q.Free != 0 {
			t.Fatalf("grant reset %+v", q)
		}
		confirm(t, l, a, q)
	}
	if u := settings(t, l, nil); u.Free != 0 || u.Transferred != 20 {
		t.Fatalf("grant reset after reimport %+v", u)
	}
	assertBalance(t, l, 10)
}
