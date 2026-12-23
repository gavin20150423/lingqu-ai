package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type usageReloadReader struct {
	service.ChannelRepository
	price float64
}

func (r *usageReloadReader) ReadChannelSnapshot(context.Context) ([]service.Channel, map[int64]string, error) {
	price := r.price
	return []service.Channel{{
		ID: 1, Status: service.StatusActive, GroupIDs: []int64{7},
		ModelPricing: []service.ChannelModelPricing{{
			Platform: service.PlatformOpenAI, Models: []string{"reload-test"},
			BillingMode: service.BillingModePerRequest, PerRequestPrice: &price,
		}},
	}}, map[int64]string{7: service.PlatformOpenAI}, nil
}

func TestChannelReloadPendingUsageRecordTaskContext(t *testing.T) {
	ctx := context.Background()
	repo := &usageReloadReader{}
	channels := service.NewChannelService(repo, nil, nil, nil, nil)
	billing := &service.BillingService{}
	resolver := service.NewModelPricingResolver(channels, billing)
	group := int64(7)
	apply := func(price float64) {
		repo.price = price
		next, err := channels.PrepareChannelReload(ctx)
		require.NoError(t, err)
		require.NoError(t, next.Publish(ctx, nil))
	}
	apply(3)
	var queued service.UsageRecordTask
	handler := channels.ProtectPriceSnapshot(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		apply(5)
		queued, _ = wrapUsageRecordTaskContext(req.Context(), func(taskCtx context.Context) {
			require.NoError(t, taskCtx.Err())
			cost, err := billing.CalculateCostUnified(service.CostInput{
				Ctx: taskCtx, Model: "reload-test", GroupID: &group, RequestCount: 1,
				RateMultiplier: 2, Resolver: resolver,
			})
			require.NoError(t, err)
			require.Equal(t, 6.0, cost.ActualCost)
		})
	}))
	parent, cancel := context.WithCancel(ctx)
	defer cancel()
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/responses", nil).WithContext(parent))
	cancel()
	apply(7)
	require.NotNil(t, queued)
	queued(ctx)
	require.Equal(t, 7.0, *channels.GetChannelModelPricing(ctx, group, "reload-test").PerRequestPrice)
}
