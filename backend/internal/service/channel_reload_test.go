package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

type reloadChannelRepo struct {
	ChannelRepository
	price        float64
	fail         bool
	groupMissing bool
	started      chan struct{}
	release      chan struct{}
}

func (r *reloadChannelRepo) ReadChannelSnapshot(context.Context) ([]Channel, map[int64]string, error) {
	if r.fail {
		return nil, nil, errors.New("database error")
	}
	price := r.price
	platforms := map[int64]string{7: PlatformOpenAI}
	if r.groupMissing {
		delete(platforms, 7)
	}
	return []Channel{{
		ID: 14, GroupIDs: []int64{7}, Status: StatusActive,
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformOpenAI, Models: []string{"reload-model"},
			BillingMode: BillingModePerRequest, PerRequestPrice: &price,
		}},
	}}, platforms, nil
}

func (r *reloadChannelRepo) ListAll(ctx context.Context) ([]Channel, error) {
	rows, _, err := r.ReadChannelSnapshot(ctx)
	if r.started != nil {
		close(r.started)
		<-r.release
	}
	return rows, err
}

func (r *reloadChannelRepo) GetGroupPlatforms(context.Context, []int64) (map[int64]string, error) {
	return map[int64]string{7: PlatformOpenAI}, nil
}

func TestChannelReloadPreservesInFlightBilling(t *testing.T) {
	ctx := context.Background()
	repo := &reloadChannelRepo{price: 2}
	s := NewChannelService(repo, nil, nil, nil, nil)
	billing := &BillingService{}
	resolver := NewModelPricingResolver(s, billing)
	gid := int64(7)
	charge := func(c context.Context) float64 {
		cost, err := billing.CalculateCostUnified(CostInput{
			Ctx: c, Model: "reload-model", GroupID: &gid,
			RateMultiplier: 1.5, RequestCount: 1, Resolver: resolver,
		})
		require.NoError(t, err)
		return cost.ActualCost
	}
	reload := func(price float64) {
		repo.price = price
		next, err := s.PrepareChannelReload(ctx)
		require.NoError(t, err)
		require.NoError(t, next.Publish(ctx, nil))
	}
	// The first read is lazy on a cold server. Resolve the price only after
	// switching versions, using the same detached context as the usage pool.
	var usage, secondTurn context.Context
	handler := s.ProtectPriceSnapshot(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		require.NotNil(t, s.GetChannelModelPricing(r.Context(), gid, "reload-model"))
		turn := ChannelPriceTurns(r.Context())
		reload(4)
		usage = CopyChannelSnapshot(r.Context(), ctx)
		require.Equal(t, 6.0, charge(turn(r.Context(), 2, false)))
		reload(6)
		secondTurn = CopyChannelSnapshot(turn(r.Context(), 2, true), ctx)
		require.Equal(t, 9.0, charge(turn(r.Context(), 3, true)))
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/responses", nil))
	require.Equal(t, 3.0, charge(usage))
	require.Equal(t, 6.0, charge(secondTurn))
	require.Equal(t, 9.0, charge(ctx))
	// With a warm snapshot a reload can even precede the first lookup.
	s.ProtectPriceSnapshot(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		reload(8)
		require.Equal(t, 9.0, charge(r.Context()))
	})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/messages", nil))
	require.Equal(t, 12.0, charge(ctx))
}

func TestChannelReloadRetainsGoodSnapshot(t *testing.T) {
	ctx := context.Background()
	repo := &reloadChannelRepo{price: 2}
	s := NewChannelService(repo, nil, nil, nil, nil)
	old, err := s.loadCache(ctx)
	require.NoError(t, err)
	repo.fail = true
	_, err = s.PrepareChannelReload(ctx)
	require.Error(t, err)
	repo.fail, repo.price = false, -1
	_, err = s.PrepareChannelReload(ctx)
	require.Error(t, err)
	repo.price, repo.groupMissing = 5, true
	_, err = s.PrepareChannelReload(ctx)
	require.Error(t, err)
	repo.groupMissing = false
	candidate, err := s.PrepareChannelReload(ctx)
	require.NoError(t, err)
	require.Error(t, candidate.Publish(ctx, func() error { return errors.New("routing conflict") }))
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, candidate.Publish(cancelled, nil), context.Canceled)
	require.Same(t, old, s.cache.Load())
	// A newer normal refresh wins. The stale candidate must not publish
	// either its own channel cache or its accompanying Pilot snapshot.
	repo.price = 7
	current, err := s.buildCache(ctx)
	require.NoError(t, err)
	require.Error(t, candidate.Publish(ctx, func() error {
		t.Fatal("must not commit routing snapshot on channel version mismatch")
		return nil
	}))
	require.Same(t, current, s.cache.Load())
}

func TestChannelReloadWinsAgainstDelayedTTLRebuild(t *testing.T) {
	ctx := context.Background()
	repo := &reloadChannelRepo{price: 2, started: make(chan struct{}), release: make(chan struct{})}
	s := NewChannelService(repo, nil, nil, nil, nil)
	done := make(chan error, 1)
	go func() {
		_, err := s.buildCache(ctx)
		done <- err
	}()
	<-repo.started
	repo.price = 9
	candidate, err := s.PrepareChannelReload(ctx)
	require.NoError(t, err)
	require.NoError(t, candidate.Publish(ctx, nil))
	close(repo.release)
	require.NoError(t, <-done)
	require.Same(t, candidate.candidate, s.cache.Load())
	require.Equal(t, 9.0, *s.GetChannelModelPricing(ctx, 7, "reload-model").PerRequestPrice)
}
