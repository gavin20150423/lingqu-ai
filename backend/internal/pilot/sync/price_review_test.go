package sync

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
)

func TestPriceReviewStagePreservesManualQuotesAndOldCosts(t *testing.T) {
	old := 0.5
	targets := []httpapi.PriceTarget{{ID: "active", AccountID: "9", Cost: &old}, {ID: "locked", AccountID: "10", Locked: true}}
	upstream := httpapi.PriceProposal{Source: "upstream", Target: targets[0], After: 0.6, BalanceID: 1}
	var doc reviewDocument
	if got := doc.stage(targets, []httpapi.PriceProposal{
		{Source: "manual", Target: targets[1], After: 1}, upstream,
	}, 10); len(got) != 1 || got[0].Status != "pending" || old != 0.5 {
		t.Fatalf("unexpected proposals %#v", got)
	}
	if got := doc.stage(targets, []httpapi.PriceProposal{upstream}, 11); len(got) != 0 {
		t.Fatal("duplicated pending candidate")
	}
	doc.Items[0].Status = "rejected"
	if got := doc.stage(targets, []httpapi.PriceProposal{upstream}, 12); len(got) != 0 {
		t.Fatal("replayed rejected candidate")
	}
	doc.stage(targets, []httpapi.PriceProposal{{Source: "manual", Target: targets[0], After: 0.7}}, 13)
	upstream.After = 0.8
	if got := doc.stage(targets, []httpapi.PriceProposal{upstream}, 14); len(got) != 0 || doc.Items[0].After != 0.7 || doc.Items[0].Status != "pending" {
		t.Fatal("upstream overrode a manual quote")
	}
}

func TestTargetedReviewPreservesOtherSuppliersAndManualOffers(t *testing.T) {
	targets := []httpapi.PriceTarget{{ID: "a", AccountID: "1"}, {ID: "b", AccountID: "2"}, {ID: "c", AccountID: "3"}}
	doc := reviewDocument{Checked: 100}
	source := int64(7)
	a := httpapi.PriceProposal{Source: "upstream", Target: targets[0], BalanceID: source, After: 0.1}
	b := httpapi.PriceProposal{Source: "upstream", Target: targets[1], BalanceID: 8, After: 0.2}
	c := httpapi.PriceProposal{Source: "manual", Target: targets[2], After: 0.3}
	doc.stage(targets, []httpapi.PriceProposal{a, b, c}, 100)
	a.After = 0.4
	b.BalanceID = source
	c.BalanceID, c.Source = source, "upstream"
	scanned := doc.recordScan(&source, targets, []httpapi.PriceProposal{a, b, c}, 0, 3, 200)
	added := doc.stage(targets, scanned, 200)
	if doc.lastFullCheck() != 100 || doc.Checked != 200 || doc.Failures != 1 || doc.BalanceID != 7 {
		t.Fatal("targeted check lost the previous full run or did not report the ambiguous supplier")
	}
	if len(added) != 1 || added[0].After != 0.4 || doc.Items[1].Status != "superseded" || doc.Items[2].Status != "pending" || doc.Items[3].Status != "pending" {
		t.Fatal("targeted scan incorrectly replaced unrelated or manual proposals")
	}
	doc.recordScan(&source, targets, nil, 1, 1, 230)
	if doc.Items[0].Status != "superseded" || doc.Items[2].Status != "pending" || doc.Items[3].Status != "pending" {
		t.Fatal("failed targeted scan invalidated unrelated proposals")
	}
	doc.recordScan(nil, targets, nil, 0, 0, 300)
	if doc.lastFullCheck() != 300 || doc.BalanceID != 0 || doc.Items[2].Status != "superseded" || doc.Items[3].Status != "pending" {
		t.Fatal("subsequent full scan did not restore normal reconciliation")
	}
}

func TestPriceReviewScanSupersedesAmbiguousAndMissingUpstreams(t *testing.T) {
	targets := []httpapi.PriceTarget{{ID: "a", AccountID: "9"}, {ID: "b", AccountID: "10"}, {ID: "c", AccountID: "11"}}
	q := httpapi.PriceProposal{Source: "upstream", Target: targets[0], After: 0.6, BalanceID: 1}
	dup := q
	dup.BalanceID = 2
	var doc reviewDocument
	doc.stage(targets, []httpapi.PriceProposal{q, {Source: "upstream", Target: targets[1], After: 1}, {Source: "manual", Target: targets[2], After: 1}}, 10)
	got, failures := doc.reconcileScan(targets, []httpapi.PriceProposal{q, dup}, 1, 11)
	if len(got) != 0 || failures != 3 || doc.Items[0].Status != "superseded" || doc.Items[1].Status != "superseded" || doc.Items[2].Status != "pending" {
		t.Fatal("unverified candidates remained available or manual quote was lost")
	}
}

func TestPriceReviewVideoRuleIdentityAndPurchaseCost(t *testing.T) {
	a := httpapi.PriceTarget{AccountID: "9"}
	rules := []byte(`[{"model":"m","resolution":"720p","billing_unit":"task","price_per_second":9},{"model":"m","resolution":"1080p","cost_per_unit":1},{"model":"z","resolution":"4k","billing_unit":"minutes"}]`)
	rows := reviewVideoTargets(a, "binding", rules)
	if len(rows) != 2 || rows[0].Cost != nil || rows[0].Unit != "per_request" || rows[1].RuleIndex != 1 || *rows[1].Cost != 1 {
		t.Fatalf("bad targets %#v", rows)
	}
	next := reviewVideoTargets(a, "binding", []byte(`[{"model":"m","resolution":"720p","billing_unit":"task","price_per_second":9},{"model":"m","resolution":"1080p","cost_per_unit":2}]`))
	if rows[0].ID != next[0].ID || rows[1].ID == next[1].ID {
		t.Fatal("editing one rule must invalidate only that rule")
	}
	if got := reviewVideoTargets(a, "binding", []byte(`[{"model":"m","resolution":"4k"},{"model":"m","resolution":"4k"}]`)); len(got) > 0 {
		t.Fatal("ambiguous rules are ineligible")
	}
}

func TestApplyReviewedVideoOnlyMutatesMatchingCost(t *testing.T) {
	db, mock := newMockDB(t)
	ctx := context.Background()
	rules := []byte(`[{"model":"m","resolution":"720p","price_per_second":9,"extra":"keep"}]`)
	target := reviewVideoTargets(httpapi.PriceTarget{AccountID: "9", Name: "clip"}, "before", rules)[0]
	item := httpapi.PriceProposal{Target: target, After: 0.3}
	item.Source = "example"
	if !errors.Is(applyReviewedCost(ctx, nil, "video", item, false), httpapi.ErrPriceReviewConflict) {
		t.Fatal("example should be rejected outside preview")
	}
	item.Source = "manual"
	for i, binding := range []string{"after", "before", "before"} {
		isolated := i == 1
		mock.ExpectBegin()
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		mock.ExpectQuery("SELECT a.id::text,a.name,md5.*FOR UPDATE OF a").WithArgs("9").
			WillReturnRows(sqlmock.NewRows([]string{"id", "name", "binding", "cost", "locked", "rules"}).
				AddRow("9", "clip", binding, nil, false, rules))
		if binding == "before" {
			mock.ExpectExec("UPDATE accounts SET credentials=jsonb_set.*'video_pricing'.*'cost_per_unit'.*WHERE id::text").WithArgs("9", "0", 0.3).WillReturnResult(sqlmock.NewResult(0, 1))
		}
		if binding == "before" && !isolated {
			mock.ExpectExec("INSERT INTO scheduler_outbox .*account_changed").WithArgs("9").WillReturnResult(sqlmock.NewResult(0, 1))
		}
		err = applyReviewedCost(ctx, tx, "video", item, isolated)
		if (binding == "after" && !errors.Is(err, httpapi.ErrPriceReviewConflict)) || (binding == "before" && err != nil) {
			t.Fatalf("binding %s: %v", binding, err)
		}
		mock.ExpectRollback()
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
