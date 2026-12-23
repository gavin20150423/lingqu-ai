package medialibrary

import (
	"database/sql"
	"errors"
	"testing"
	"time"
)

func quote(t *testing.T, l *Library, a Asset, purpose string) AccessQuote {
	t.Helper()
	q, err := l.Quote(t.Context(), 1, a.ID, purpose)
	if err != nil {
		t.Fatal(err)
	}
	if len(q.ID) != 32 || q.Size != a.Size || q.Purpose != purpose || q.Expires.IsZero() {
		t.Fatalf("unexpected offer %+v", q)
	}
	return q
}
func confirm(t *testing.T, l *Library, a Asset, q AccessQuote) {
	t.Helper()
	cost, err := l.Confirm(t.Context(), 1, a.ID, q.Purpose, q.ID)
	if err != nil || cost != q.Cost {
		t.Fatalf("confirm: %v cost %v, expected %v", err, cost, q.Cost)
	}
}

// No large fixture files are needed for testing the billing ledger.
func uploadForQuote(t *testing.T, l *Library, id string, size int64) Asset {
	t.Helper()
	settings(t, l, nil)
	mustSQL(t, l.DB, `INSERT INTO media_assets(id,user_id,backend,name,kind,mime,size_bytes)
 VALUES($1,1,'local','example.mp4','video','video/mp4',$2)`, id, size)
	return Asset{ID: id, Size: size}
}

func expireQuote(t *testing.T, l *Library, id string) {
	t.Helper()
	mustSQL(t, l.DB, `UPDATE media_access_quotes SET expires_at=now()-interval '1 second' WHERE access_id=$1`, id)
}

func TestMediaPGAccessScopeAndExpiration(t *testing.T) {
	l := pgLibrary(t)
	ctx := t.Context()
	a := uploadForQuote(t, l, "a", 450)
	b := uploadForQuote(t, l, "b", 120)
	q := quote(t, l, a, "play")
	if q.Confirmed || q.Traffic != 450 || q.Remaining != 5*GB-450 || q.Cost != 0 {
		t.Fatalf("quote %+v", q)
	}
	if u := settings(t, l, nil); u.Transferred != 0 || u.Free != 0 || u.Cost != 0 {
		t.Fatalf("quote charged %+v", u)
	}
	if q2 := quote(t, l, a, "play"); q2 != q {
		t.Fatal("pending quote changed")
	}
	if _, err := l.Quote(ctx, 2, a.ID, "play"); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("cross user: %v", err)
	}
	if _, err := l.Quote(ctx, 1, a.ID, "other"); !errors.Is(err, ErrInput) {
		t.Errorf("unknown purpose: %v", err)
	}
	for _, c := range []struct {
		uid                 int64
		id, purpose, access string
		post                bool
	}{
		{1, a.ID, "play", q.ID, false}, {2, a.ID, "play", q.ID, true}, {1, b.ID, "play", q.ID, true},
		{1, a.ID, "reference", q.ID, true}, {1, a.ID, "download", q.ID, true}, {1, a.ID, "play", "", true},
	} {
		if err := l.CheckAccess(ctx, c.uid, c.id, c.purpose, c.access, c.post); !errors.Is(err, ErrAccess) {
			t.Fatalf("allowed %+v %v", c, err)
		}
	}
	if err := l.CheckAccess(ctx, 1, a.ID, "play", q.ID, true); err != nil {
		t.Fatal(err)
	}
	expireQuote(t, l, q.ID)
	if _, err := l.Confirm(ctx, 1, a.ID, "play", q.ID); !errors.Is(err, ErrAccess) {
		t.Fatalf("expired: %v", err)
	}
	q2 := quote(t, l, a, "play")
	if q.ID == q2.ID {
		t.Fatal("expired offer reused")
	}
	confirm(t, l, a, q2)
	if err := l.CheckAccess(ctx, 1, a.ID, "play", q2.ID, false); err != nil {
		t.Fatal(err)
	}
	retry := quote(t, l, a, "play")
	if !retry.Confirmed || retry.ID != q2.ID || retry.Traffic != 0 || retry.Cost != 0 || retry.Remaining != 5*GB-450 {
		t.Fatalf("retry %+v", retry)
	}
	confirm(t, l, a, retry)
	if after := quote(t, l, a, "play"); !after.Expires.Equal(retry.Expires) || time.Until(after.Expires) > 5*time.Minute+time.Second {
		t.Fatal("retry extended grant")
	}
	expireQuote(t, l, q2.ID)
	if err := l.CheckAccess(ctx, 1, a.ID, "play", q2.ID, false); !errors.Is(err, ErrAccess) {
		t.Fatal("expired confirmed access")
	}
	next := quote(t, l, a, "play")
	if next.Confirmed || next.ID == retry.ID || next.Traffic != 450 {
		t.Fatal("new confirmation required")
	}
	confirm(t, l, a, next)
	if u := settings(t, l, nil); u.Transferred != 900 {
		t.Fatalf("unexpected usage %+v", u)
	}
}

func TestMediaPGPaidTraffic(t *testing.T) {
	l := pgLibrary(t)
	ctx := t.Context()
	setNormalPlan(t, l, Plan{Storage: 10 * GB, Traffic: GB, Allow: true, Rate: 2})
	a := uploadForQuote(t, l, "a", GB+GB/4)
	b := uploadForQuote(t, l, "b", GB/2)
	if _, err := l.Quote(ctx, 1, a.ID, "play"); !errors.Is(err, ErrTraffic) {
		t.Fatalf("missing consent: %v", err)
	}
	settings(t, l, &Consent{Enabled: true, Rate: 2, Cap: 2})
	q := quote(t, l, a, "play")
	if q.Cost != 0.5 || q.Paid != GB/4 || q.Remaining != 0 {
		t.Fatalf("price %+v", q)
	}
	stale := quote(t, l, b, "download")
	assertBalance(t, l, 10)
	start := make(chan struct{})
	done := make(chan error, 2)
	for range 2 {
		go func() { <-start; _, err := l.Confirm(ctx, 1, a.ID, "play", q.ID); done <- err }()
	}
	close(start)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	assertBalance(t, l, 9.5)
	if u := settings(t, l, nil); u.Transferred != a.Size || u.Cost != 0.5 {
		t.Fatalf("duplicated %+v", u)
	}
	if _, err := l.Confirm(ctx, 1, b.ID, "download", stale.ID); !errors.Is(err, ErrAccess) {
		t.Fatalf("stale quote: %v", err)
	}
	revised := quote(t, l, b, "download")
	if revised.ID == stale.ID || revised.Cost != 1 {
		t.Fatalf("revised %+v", revised)
	}
	if _, err := l.Quote(ctx, 1, a.ID, "download"); !errors.Is(err, ErrCap) {
		t.Fatalf("cap: %v", err)
	}
	mustSQL(t, l.DB, `UPDATE users SET balance=0.1 WHERE id=1`)
	if _, err := l.Confirm(ctx, 1, b.ID, "download", revised.ID); !errors.Is(err, ErrCap) {
		t.Fatalf("insufficient: %v", err)
	}
	if _, err := l.Quote(ctx, 1, b.ID, "download"); !errors.Is(err, ErrCap) {
		t.Fatalf("insufficient quote: %v", err)
	}
	assertBalance(t, l, 0.1)
	if u := settings(t, l, nil); u.Transferred != a.Size || u.Cost != 0.5 {
		t.Fatalf("failed charge %+v", u)
	}
}

func TestMediaPGRoundingAndExpiry(t *testing.T) {
	l := pgLibrary(t)
	setNormalPlan(t, l, Plan{Storage: GB, Traffic: 0, Rate: 0.25, Allow: true})
	settings(t, l, &Consent{Enabled: true, Rate: 0.25, Cap: 1})
	a := uploadForQuote(t, l, "tiny", 4)
	for i := 0; i < 10; i++ {
		q := quote(t, l, a, "download")
		confirm(t, l, a, q)
		expireQuote(t, l, q.ID)
	}
	if u := settings(t, l, nil); u.Transferred != 40 || u.Cost != 1e-8 {
		t.Fatalf("precision: %+v", u)
	}
	assertBalance(t, l, 10-1e-8)
}

func TestMediaPGLegacyTransfersAndRepricing(t *testing.T) {
	l := pgLibrary(t)
	a := saveVideo(t, l, pgStore(t))
	mustSQL(t, l.DB, `INSERT INTO media_transfers(user_id,period,identity_key,purpose,free_bytes,traffic_bytes,paid_bytes,rate,cost,finalized_at)
 VALUES(1,'2025-08','video:video-123','play',3,0,0,0,0,now()),
 (1,'2025-08','video:video-123','play',7,0,0,0,0,NULL)`)
	if _, err := l.Quote(t.Context(), 1, a.ID, "play"); !errors.Is(err, ErrBusy) {
		t.Fatalf("pending reservation %v", err)
	}
	mustSQL(t, l.DB, `UPDATE media_transfers SET created_at=now()-interval '1 hour' WHERE finalized_at IS NULL`)
	q := quote(t, l, a, "play")
	if q.Free != 7 || q.Traffic != 3 {
		t.Fatalf("legacy %+v", q)
	}
	setNormalPlan(t, l, Plan{Storage: GB, Traffic: GB})
	if _, err := l.Confirm(t.Context(), 1, a.ID, q.Purpose, q.ID); !errors.Is(err, ErrAccess) {
		t.Fatalf("plan change: %v", err)
	}
	q = quote(t, l, a, "play")
	confirm(t, l, a, q)
	if u := settings(t, l, nil); u.Free != 7 || u.Transferred != 3 {
		t.Fatalf("legacy free %+v", u)
	}
}
