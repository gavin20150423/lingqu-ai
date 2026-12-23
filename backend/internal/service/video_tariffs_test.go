package service

import (
	"context"
	"math"
	"strings"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type videoTariffStoreStub struct {
	VideoRepository
	saved   []VideoTariff
	deleted []string
	ids     []int64
}

func (r *videoTariffStoreStub) UpsertVideoTariff(_ context.Context, price VideoTariff) error {
	r.saved = append(r.saved, price)
	return nil
}

func (r *videoTariffStoreStub) DeleteVideoTariff(_ context.Context, model, resolution string) error {
	r.deleted = []string{model, resolution}
	return nil
}

func (r *videoTariffStoreStub) VideoStabilityStats(_ context.Context, ids []int64) ([]VideoStability, error) {
	r.ids = ids
	return []VideoStability{}, nil
}

func TestVideoTariffUsesExactPublicKey(t *testing.T) {
	ctx := context.Background()
	store := &videoTariffStoreStub{}
	svc := &XiaoVideoService{repo: store}
	price := VideoTariff{
		Model: "  Public/A  ", Resolution: " 720p ", BillingUnit: "per_second",
		UnitPrice: 0.00000001, ReferenceVideoMultiplier: 1.25,
	}
	saved, err := svc.SaveVideoTariff(ctx, price)
	require.NoError(t, err)
	price.Model, price.Resolution = "Public/A", "720p"
	require.Equal(t, price, saved)
	require.Equal(t, []VideoTariff{price}, store.saved)
	require.True(t, infraerrors.IsBadRequest(svc.DeleteVideoTariff(ctx, price.Model, " ")))
	require.Nil(t, store.deleted)
	require.NoError(t, svc.DeleteVideoTariff(ctx, " Public/A ", " 720p "))
	require.Equal(t, []string{"Public/A", "720p"}, store.deleted)
}

func TestVideoTariffRejectsInvalidValuesBeforeWriting(t *testing.T) {
	store := &videoTariffStoreStub{}
	svc := &XiaoVideoService{repo: store}
	for name, change := range map[string]func(*VideoTariff){
		"missing model":   func(p *VideoTariff) { p.Model = " " },
		"long model":      func(p *VideoTariff) { p.Model = strings.Repeat("x", 129) },
		"control":         func(p *VideoTariff) { p.Model = "a\x00b" },
		"missing size":    func(p *VideoTariff) { p.Resolution = "" },
		"long size":       func(p *VideoTariff) { p.Resolution = strings.Repeat("x", 33) },
		"missing unit":    func(p *VideoTariff) { p.BillingUnit = "" },
		"unknown unit":    func(p *VideoTariff) { p.BillingUnit = "per_token" },
		"negative":        func(p *VideoTariff) { p.UnitPrice = -1 },
		"tiny":            func(p *VideoTariff) { p.UnitPrice = 1e-9 },
		"overflow":        func(p *VideoTariff) { p.UnitPrice = 1e12 },
		"NaN":             func(p *VideoTariff) { p.UnitPrice = math.NaN() },
		"infinite":        func(p *VideoTariff) { p.ReferenceVideoMultiplier = math.Inf(1) },
		"low multiplier":  func(p *VideoTariff) { p.ReferenceVideoMultiplier = 0.99 },
		"extra precision": func(p *VideoTariff) { p.ReferenceVideoMultiplier = 1.000000001 },
	} {
		t.Run(name, func(t *testing.T) {
			price := VideoTariff{
				Model: "public", Resolution: "720p", BillingUnit: "per_request",
				UnitPrice: 1, ReferenceVideoMultiplier: 1,
			}
			change(&price)
			_, err := svc.SaveVideoTariff(context.Background(), price)
			require.True(t, infraerrors.IsBadRequest(err))
		})
	}
	require.Empty(t, store.saved)
}

func TestVideoStabilityRequiresBoundedAccountList(t *testing.T) {
	store := &videoTariffStoreStub{}
	svc := &XiaoVideoService{repo: store}
	ids := make([]int64, 101)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	for _, invalid := range [][]int64{nil, {0}, {1, -1}, ids} {
		_, err := svc.VideoStabilityStats(context.Background(), invalid)
		require.ErrorIs(t, err, ErrVideoStabilityIDsInvalid)
	}
	require.Nil(t, store.ids)
	_, err := svc.VideoStabilityStats(context.Background(), ids[:100])
	require.NoError(t, err)
	require.Equal(t, ids[:100], store.ids)
}
