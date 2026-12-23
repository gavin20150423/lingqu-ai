package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type videoBusySlots struct {
	ConcurrencyCache
	full map[int64]bool
}

func (c videoBusySlots) AcquireAccountSlot(_ context.Context, id int64, _ int, _ string) (bool, error) {
	return !c.full[id], nil
}
func (videoBusySlots) ReleaseAccountSlot(context.Context, int64, string) error { return nil }

func videoCostAccount(id int64, cost float64, unit string) Account {
	a := videoTestAccount(id, 7, "https://upstream.example.test")
	a.Credentials[XiaoVideoPricingCredentialKey] = []XiaoVideoPricingRule{{
		Model: "video-public", Resolution: "720p", DefaultDuration: 5, BillingUnit: unit, CostPerUnit: &cost, PricePerSecond: 12,
	}}
	return a
}

func TestVideoStableCostDispatchAndReservation(t *testing.T) {
	for _, tc := range []struct {
		name         string
		rateA, rateB int
		busy         []int64
		want         int64
	}{
		{"less expensive stable route", 99, 97, nil, 2},
		{"threshold inclusive", 100, 95, nil, 2},
		{"avoid degraded even when cheaper", 99, 94, nil, 1},
		{"full best route", 99, 97, []int64{2}, 1},
		{"full stable routes", 99, 97, []int64{1, 2}, 3},
		{"all degraded", 93, 85, nil, 1},
		{"capacity exhausted", 99, 97, []int64{1, 2, 3}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newVideoRepositoryStub()
			repo.tariffs[0].UnitPrice = 0.15
			repo.stats = []VideoStability{{1, "video-public", tc.rateA, 100 - tc.rateA}, {2, "video-public", tc.rateB, 100 - tc.rateB}, {3, "video-public", 78, 22}, {3, "other", 100, 0}}
			accounts := &videoAccountRepoStub{accounts: []Account{
				videoCostAccount(1, 0.08, "per_second"), videoCostAccount(2, 0.05, "per_second"), videoCostAccount(3, 0.15, "per_request"),
			}}
			accounts.accounts[1].Priority = 100
			calls := 0
			svc := newVideoServiceForTest(repo, accounts, &videoHTTPUpstreamStub{do: func(_ *http.Request, _ string, id int64, _ int) (*http.Response, error) {
				calls++
				require.Equal(t, tc.want, id)
				return &http.Response{StatusCode: 202, Body: io.NopCloser(strings.NewReader(`{"id":"accepted","status":"queued","amount":"25"}`))}, nil
			}})
			slots := videoBusySlots{full: map[int64]bool{}}
			for _, id := range tc.busy {
				slots.full[id] = true
			}
			svc.openAIGateway.concurrencyService = NewConcurrencyService(slots)
			ctx := context.Background()
			owner := VideoOwner{UserID: 11, APIKeyID: 22, GroupID: videoInt64Ptr(7)}
			body := []byte(`{"model":"video-public","prompt":"waves","max_amount":0.75}`)
			job, err := svc.Create(ctx, owner, body, "first")
			if tc.want == 0 {
				require.ErrorIs(t, err, ErrVideoCapacityExhausted)
				require.Zero(t, repo.reserveCalls)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, job.AccountID)
			require.Equal(t, 0.75, job.Amount)
			require.Equal(t, 0.75, repo.frozen)
			repo.tariffs = nil
			replay, err := svc.Create(ctx, owner, body, "first")
			require.NoError(t, err)
			require.Equal(t, job.JobID, replay.JobID)
			_, err = svc.Create(ctx, owner, body, "different")
			require.ErrorIs(t, err, ErrVideoPricingUnavailable)
			require.Equal(t, 1, calls)
			require.Equal(t, 1, repo.reserveCalls)
		})
	}
}

func TestVideoCostPerJobAndModelCooldown(t *testing.T) {
	repo := newVideoRepositoryStub()
	repo.tariffs[0] = VideoTariff{"video-public", "720p", "per_request", 0.12345678, 1.5}
	a, b := videoCostAccount(1, 0.08, "per_second"), videoCostAccount(2, 0.45, "per_request")
	a.Credentials[XiaoVideoReferenceVideoMultiplierCredentialKey] = 2.0
	unknown := videoTestAccount(3, 7, "https://unknown.example.test")
	repo.stats = []VideoStability{{1, "video-public", 95, 5}, {2, "video-public", 10, 0}, {3, "video-public", 100, 0}, {4, "video-public", 9, 0}}
	svc := newVideoServiceForTest(repo, &videoAccountRepoStub{accounts: []Account{unknown, b, a, videoCostAccount(4, 0, "per_second")}}, nil)
	wantOrder := func(seconds int, ref bool, want ...int64) {
		routes, _, price, err := svc.videoGenerationRoutes(context.Background(), VideoOwner{GroupID: videoInt64Ptr(7)}, videoGenerationMeta{Model: "video-public", Duration: seconds, ReferenceVideo: ref}, 0)
		require.NoError(t, err)
		if ref {
			require.Equal(t, 0.18518517, price)
		} else {
			require.Equal(t, 0.12345678, price)
		}
		var got []int64
		for _, r := range routes {
			got = append(got, r.account.ID)
		}
		require.Equal(t, want, got)
	}
	wantOrder(5, false, 1, 2, 3, 4)
	wantOrder(10, false, 2, 1, 3, 4)
	wantOrder(5, true, 2, 1, 3, 4)
	svc.routeHealth.record(2, "other", true)
	wantOrder(10, false, 2, 1, 3, 4)
	svc.routeHealth.record(2, "video-public", true)
	wantOrder(10, false, 1, 3, 4, 2)
	svc.routeHealth.record(2, "video-public", false)
	wantOrder(10, false, 2, 1, 3, 4)
	repo.stats[3].Successes = 10
	wantOrder(10, false, 4, 2, 1, 3)
}
