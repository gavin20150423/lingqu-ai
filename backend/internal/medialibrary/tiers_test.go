package medialibrary

import (
	"errors"
	"testing"
)

func TestMediaSpendLevels(t *testing.T) {
	l := pgLibrary(t)
	ctx := t.Context()
	// Pre-existing spend, no member row or library visit.
	var tier string
	var total float64
	if err := l.DB.QueryRowContext(ctx, `SELECT tier,lifetime_spend FROM media_user_tiers WHERE user_id=2`).Scan(&tier, &total); err != nil || tier != "svip" || total != 500 {
		t.Fatalf("initial tier %s, %v: %v", tier, total, err)
	}
	check := func(spend float64, tier, mode, next string, threshold float64) Usage {
		t.Helper()
		u := settings(t, l, nil)
		if u.Tier != tier || u.LifetimeSpend != spend || u.TierMode != mode || u.NextTier != next || u.NextMinSpend != threshold {
			t.Fatalf("expected %s %s at %v: %+v", mode, tier, spend, u)
		}
		return u
	}
	mustSQL(t, l.DB, `UPDATE users SET balance=10000 WHERE id=1;
	 INSERT INTO usage_logs VALUES (1,0,0),(1,99.9999,0)`)
	check(99.9999, "normal", "auto", "vip", 100)
	mustSQL(t, l.DB, `INSERT INTO usage_logs VALUES(1,0.0001,1)`)
	check(100, "vip", "auto", "svip", 500)
	mustSQL(t, l.DB, `DELETE FROM usage_logs WHERE user_id=1`)
	check(100, "vip", "auto", "svip", 500)
	if _, err := l.Settings(ctx, 1, "normal", nil); err != nil {
		t.Fatal(err)
	}
	mustSQL(t, l.DB, `INSERT INTO usage_logs VALUES (1,400,0)`)
	check(500, "normal", "manual", "", 0)
	if _, err := l.Settings(ctx, 1, "auto", nil); err != nil {
		t.Fatal(err)
	}
	u := check(500, "svip", "auto", "", 0)
	if u.Storage != 100*GB || u.Traffic != 200*GB {
		t.Fatalf("wrong limits %+v", u)
	}
	mustSQL(t, l.DB, `DELETE FROM usage_logs; DELETE FROM usage_logs`)
	check(500, "svip", "auto", "", 0)
	plans, err := l.Plans(ctx)
	if err != nil {
		t.Fatal(err)
	}
	plans[2].MinSpend = 600.01
	if err = l.SavePlans(ctx, plans); err != nil {
		t.Fatal(err)
	}
	check(500, "vip", "auto", "svip", 600.01)
	for _, threshold := range []float64{0, -1, 0.001, 600.01, 601} {
		plans[1].MinSpend = threshold
		if err = l.SavePlans(ctx, plans); !errors.Is(err, ErrInput) {
			t.Fatalf("threshold %v: %v", threshold, err)
		}
	}
	check(500, "vip", "auto", "svip", 600.01)
}

func TestMediaAutomaticLevelDoesNotInheritOverageConsent(t *testing.T) {
	l := pgLibrary(t)
	plans, err := l.Plans(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for i := range plans {
		plans[i].Allow = true
		plans[i].Rate = 1
	}
	if err = l.SavePlans(t.Context(), plans); err != nil {
		t.Fatal(err)
	}
	consent := &Consent{Enabled: true, Rate: 1, Cap: 3}
	if !settings(t, l, consent).Enabled {
		t.Fatal("expected consent")
	}
	mustSQL(t, l.DB, `INSERT INTO usage_logs VALUES(1,100,0)`)
	if u := settings(t, l, nil); u.Tier != "vip" || u.Enabled || u.Cap != 0 {
		t.Fatalf("automatic upgrade reused consent %+v", u)
	}
	if !settings(t, l, consent).Enabled {
		t.Fatal("expected fresh consent")
	}
	plans[1].MinSpend = 101
	if err = l.SavePlans(t.Context(), plans); err != nil {
		t.Fatal(err)
	}
	if u := settings(t, l, nil); u.Tier != "normal" || u.Enabled || u.Cap != 0 {
		t.Fatalf("changed thresholds reactivated consent %+v", u)
	}
}
