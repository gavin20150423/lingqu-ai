package medialibrary

import (
	"errors"
	"testing"
)

const directTestIP = "192.0.2.15"

func assertDirectStats(t *testing.T, l *Library, wantIssued, wantBlocked int64) {
	t.Helper()
	issued, blocked, err := l.DirectStats(t.Context())
	if err != nil || issued != wantIssued || blocked != wantBlocked {
		t.Fatalf("direct issued=%d blocked=%d want %d/%d err=%v", issued, blocked, wantIssued, wantBlocked, err)
	}
}

func TestMediaDirectInvalidSettings(t *testing.T) {
	l := &Library{}
	for _, d := range []DirectLimits{
		{}, {UserPerMinute: 121, IPPerMinute: 1, UserDailyGB: 1},
		{UserPerMinute: 1, IPPerMinute: 1001, UserDailyGB: 1},
		{UserPerMinute: 1, IPPerMinute: 1, UserDailyGB: 10001},
	} {
		if err := l.CheckDirectLimits(t.Context(), 1, directTestIP, 1, d); !errors.Is(err, ErrInput) {
			t.Errorf("accepted invalid limits %+v", d)
		}
	}
	d := DirectLimits{UserPerMinute: 1, IPPerMinute: 1, UserDailyGB: 1}
	for _, ip := range []string{"", "bad", "127.0.0.1:123", "2001:db8::1%test"} {
		if _, err := l.ConfirmDirect(t.Context(), 1, "a", "play", "q", ip, d); !errors.Is(err, ErrInput) {
			t.Errorf("accepted invalid client IP")
		}
	}
}

func TestMediaPGDirectAttempts(t *testing.T) {
	l := pgLibrary(t)
	ctx := t.Context()
	d := DirectLimits{UserPerMinute: 1, IPPerMinute: 1, UserDailyGB: 1}
	assertDirectStats(t, l, 0, 0)
	// Even if no signature is issued (e.g. storage is down), the attempts
	// from this IP and user must count. IPv4 and its mapped form share a key.
	if err := l.CheckDirectLimits(ctx, 1, directTestIP, 10, d); err != nil {
		t.Fatal(err)
	}
	if err := l.CheckDirectLimits(ctx, 2, "::ffff:"+directTestIP, 10, d); !errors.Is(err, ErrDirectLimit) {
		t.Fatalf("IP limit: %v", err)
	}
	if err := l.CheckDirectLimits(ctx, 1, "2001:db8::7", 10, d); !errors.Is(err, ErrDirectLimit) {
		t.Fatalf("per-user limit: %v", err)
	}
	assertDirectStats(t, l, 0, 2)
	var rows, clearIPs int
	err := l.DB.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER (WHERE bucket LIKE '%192.0.2.%')
 FROM media_direct_windows`).Scan(&rows, &clearIPs)
	if err != nil || rows != 3 || clearIPs != 0 {
		t.Fatalf("expected two members and one IP digest: rows=%d clear=%d err=%v", rows, clearIPs, err)
	}
	mustSQL(t, l.DB, `UPDATE media_direct_windows SET attempts=ARRAY[now()-interval '61 seconds'];
 INSERT INTO media_direct_windows VALUES('expired',ARRAY[now()-interval '3 minutes'],now()-interval '3 minutes')`)
	if err := l.CheckDirectLimits(ctx, 1, directTestIP, 10, d); err != nil {
		t.Fatal(err)
	}
	err = l.DB.QueryRowContext(ctx, `SELECT count(*) FROM media_direct_windows WHERE bucket='expired' OR cardinality(attempts)<>1`).Scan(&rows)
	if err != nil || rows != 0 {
		t.Fatalf("stale keys or attempts: %d %v", rows, err)
	}
	if settings(t, l, nil).Transferred != 0 {
		t.Fatal("attempts touched the ledger")
	}
}

func TestMediaPGDirectConcurrentIP(t *testing.T) {
	l := pgLibrary(t)
	ctx := t.Context()
	d := DirectLimits{UserPerMinute: 2, IPPerMinute: 1, UserDailyGB: 1}
	start := make(chan struct{})
	done := make(chan error, 2)
	for _, uid := range []int64{1, 2} {
		go func() {
			<-start
			done <- l.CheckDirectLimits(ctx, uid, directTestIP, 1, d)
		}()
	}
	close(start)
	first, second := <-done, <-done
	if (first != nil || !errors.Is(second, ErrDirectLimit)) && (second != nil || !errors.Is(first, ErrDirectLimit)) {
		t.Fatalf("concurrent requests from one IP: %v %v", first, second)
	}
	assertDirectStats(t, l, 0, 1)
}

func TestMediaPGDirectIssueAndDebit(t *testing.T) {
	l := pgLibrary(t)
	ctx := t.Context()
	d := DirectLimits{UserPerMinute: 12, IPPerMinute: 60, UserDailyGB: 1, Revision: 2}
	setNormalPlan(t, l, Plan{Storage: 10 * GB, Traffic: 0, Allow: true, Rate: 2})
	settings(t, l, &Consent{Enabled: true, Rate: 2, Cap: 5})
	a := uploadForQuote(t, l, "a", GB/2)
	local := quote(t, l, a, "download")
	if local.Direct {
		t.Fatal("local object marked direct")
	}
	if _, err := l.ConfirmDirect(ctx, 1, a.ID, "download", local.ID, directTestIP, d); !errors.Is(err, ErrAccess) {
		t.Fatalf("local object could be signed: %v", err)
	}
	mustSQL(t, l.DB, `UPDATE media_assets SET backend='tos';
 CREATE TABLE media_storage_settings(singleton boolean PRIMARY KEY, revision bigint)`)
	q := quote(t, l, a, "play")
	if !q.Direct || q.Cost != 1 {
		t.Fatalf("quote: %+v", q)
	}
	if _, err := l.Confirm(ctx, 1, a.ID, q.Purpose, q.ID); !errors.Is(err, ErrAccess) {
		t.Fatalf("TOS proxy bypass: %v", err)
	}
	issue := func() (float64, error) {
		return l.ConfirmDirect(ctx, 1, a.ID, q.Purpose, q.ID, directTestIP, d)
	}
	if _, err := issue(); !errors.Is(err, ErrAccess) {
		t.Fatalf("missing storage revision: %v", err)
	}
	mustSQL(t, l.DB, "INSERT INTO media_storage_settings VALUES (TRUE,1)")
	if _, err := issue(); !errors.Is(err, ErrAccess) {
		t.Fatalf("stale storage revision: %v", err)
	}
	mustSQL(t, l.DB, "UPDATE media_storage_settings SET revision=2")
	mustSQL(t, l.DB, "UPDATE users SET balance=0 WHERE id=1")
	if _, err := issue(); !errors.Is(err, ErrCap) {
		t.Fatalf("insufficient balance: %v", err)
	}
	assertDirectStats(t, l, 0, 0)
	mustSQL(t, l.DB, "UPDATE users SET balance=10 WHERE id=1")
	for range 3 {
		if err := l.CheckDirectLimits(ctx, 1, directTestIP, a.Size, d); err != nil {
			t.Fatal(err)
		}
	}
	if cost, err := issue(); err != nil || cost != 1 {
		t.Fatalf("first signature: cost=%v %v", cost, err)
	}
	if retry := quote(t, l, a, q.Purpose); !retry.Direct || !retry.Confirmed || retry.Cost != 0 {
		t.Fatalf("retry: %+v", retry)
	}
	// Both retries passed preflight but only one fits in today's byte budget.
	start := make(chan struct{})
	done := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			_, err := issue()
			done <- err
		}()
	}
	close(start)
	success := 0
	for range 2 {
		if err := <-done; err == nil {
			success++
		} else if !errors.Is(err, ErrDirectLimit) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatalf("%d retry signatures", success)
	}
	if err := l.CheckDirectLimits(ctx, 1, directTestIP, 1, d); !errors.Is(err, ErrDirectLimit) {
		t.Fatalf("daily limit before storage call: %v", err)
	}
	assertDirectStats(t, l, 2, 2)
	assertBalance(t, l, 9)
	if u := settings(t, l, nil); u.Transferred != a.Size || u.Cost != 1 {
		t.Fatalf("unexpected debit %+v", u)
	}
	mustSQL(t, l.DB, "UPDATE media_direct_daily SET day=day-1")
	assertDirectStats(t, l, 0, 0)
	if err := l.CheckDirectLimits(ctx, 1, directTestIP, a.Size, d); err != nil {
		t.Fatal(err)
	}
	if cost, err := issue(); err != nil || cost != 0 {
		t.Fatalf("daily reset: cost=%v %v", cost, err)
	}
	assertDirectStats(t, l, 1, 0)
	assertBalance(t, l, 9)
}

func TestMediaPGDirectFreeGrantBudget(t *testing.T) {
	l := pgLibrary(t)
	ctx := t.Context()
	d := DirectLimits{UserPerMinute: 12, IPPerMinute: 60, UserDailyGB: 1}
	a := uploadForQuote(t, l, "v", GB)
	mustSQL(t, l.DB, "UPDATE media_assets SET backend='tos',job_id='job'")
	for _, purpose := range []string{"play", "download"} {
		q := quote(t, l, a, purpose)
		if q.Free != GB {
			t.Fatalf("expected grant, got %+v", q)
		}
		cost, err := l.ConfirmDirect(ctx, 1, a.ID, purpose, q.ID, directTestIP, d)
		if purpose == "play" && (err != nil || cost != 0) {
			t.Fatalf("free signature: %v %v", err, cost)
		}
		if purpose == "download" && !errors.Is(err, ErrDirectLimit) {
			t.Fatalf("daily cap bypass by free signature: %v", err)
		}
	}
	assertDirectStats(t, l, 1, 1)
	if q := quote(t, l, a, "download"); q.Confirmed || q.Free != GB {
		t.Fatal("blocked download consumed first free grant")
	}
	if u := settings(t, l, nil); u.Transferred != 0 || u.Free != a.Size {
		t.Fatalf("unexpected grants: %+v", u)
	}
}
