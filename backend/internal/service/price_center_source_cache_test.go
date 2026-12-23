package service

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestPriceSourceCacheSingleFlightAndCallerCancellation(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	cache := PriceCatalogCache{fetch: func(ctx context.Context, _ PriceSource) ([]SourceQuote, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		if _, ok := ctx.Deadline(); !ok {
			return nil, errors.New("missing shared fetch timeout")
		}
		select {
		case <-release:
			return []SourceQuote{{Model: "a"}}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := make(chan error, 1)
	go func() {
		_, _, err := cache.Read(ctx, PriceSource{Kind: "newapi", URL: "https://Example.com/"}, false)
		first <- err
	}()
	<-started
	cancel()
	select {
	case err := <-first:
		require.Equal(t, "PRICE_SOURCE_CANCELED", infraerrors.Reason(err))
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("canceled reader still waiting for shared fetch")
	}

	const workers = 8
	results := make(chan error, workers)
	for range workers {
		go func() {
			src := PriceSource{Kind: "newapi", URL: "https://example.com:443/api/pricing"}
			rows, when, err := cache.Read(context.Background(), src, true)
			if err == nil && (len(rows) != 1 || rows[0].Model != "a" || when.IsZero()) {
				err = errors.New("missing quote or timestamp")
			}
			results <- err
		}()
	}
	close(release)
	for range workers {
		require.NoError(t, <-results)
	}
	require.EqualValues(t, 1, calls.Load())
}

func TestPriceSourceCacheExpiryAndFailedRefresh(t *testing.T) {
	var calls atomic.Int32
	cache := PriceCatalogCache{fetch: func(context.Context, PriceSource) ([]SourceQuote, error) {
		if calls.Add(1) == 2 {
			return nil, context.DeadlineExceeded
		}
		return []SourceQuote{{Model: "model"}}, nil
	}}
	src := PriceSource{Kind: "models"}
	ctx := context.Background()
	_, initial, err := cache.Read(ctx, src, false)
	require.NoError(t, err)
	_, fetched, err := cache.Read(ctx, src, true)
	require.NoError(t, err)
	require.Equal(t, initial, fetched)
	require.EqualValues(t, 1, calls.Load())

	age := func(d time.Duration) {
		cache.mu.Lock()
		defer cache.mu.Unlock()
		for _, entry := range cache.entries {
			entry.lastAttempt = time.Now().Add(-priceCatalogCooldown)
			if d != 0 {
				entry.fetchedAt = time.Now().Add(-d)
			}
		}
	}
	age(0)
	for range 2 {
		rows, _, err := cache.Read(ctx, src, true)
		require.Nil(t, rows)
		require.Equal(t, "PRICE_SOURCE_TIMEOUT", infraerrors.Reason(err))
	}
	_, fetched, err = cache.Read(ctx, src, false)
	require.NoError(t, err)
	require.Equal(t, initial, fetched)
	require.EqualValues(t, 2, calls.Load())
	age(priceCatalogTTL)
	rows, _, err := cache.Read(ctx, src, false)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.EqualValues(t, 3, calls.Load())
}

func TestPriceSourceCacheBoundedCustomOrigins(t *testing.T) {
	var calls atomic.Int32
	cache := PriceCatalogCache{fetch: func(_ context.Context, src PriceSource) ([]SourceQuote, error) {
		calls.Add(1)
		return []SourceQuote{{Model: src.Kind}}, nil
	}}
	ctx := context.Background()
	_, _, err := cache.Read(ctx, PriceSource{Kind: "ratio", URL: "http://localhost"}, false)
	require.Equal(t, "PRICE_SOURCE_INVALID", infraerrors.Reason(err))
	require.Zero(t, calls.Load())
	builtin := PriceSource{Kind: "openrouter"}
	_, first, err := cache.Read(ctx, builtin, false)
	require.NoError(t, err)
	for i := range priceCatalogCustomLimit {
		_, _, err = cache.Read(ctx, PriceSource{Kind: "ratio", URL: fmt.Sprintf("https://p%d.example.com", i)}, false)
		require.NoError(t, err)
	}
	next := PriceSource{Kind: "newapi", URL: "https://p0.example.com"}
	_, _, err = cache.Read(ctx, next, false)
	require.Equal(t, "PRICE_SOURCE_BUSY", infraerrors.Reason(err))
	cache.mu.Lock()
	for _, entry := range cache.entries {
		entry.lastAttempt = time.Now().Add(-priceCatalogCooldown)
	}
	cache.mu.Unlock()
	_, _, err = cache.Read(ctx, next, false)
	require.NoError(t, err)
	_, again, err := cache.Read(ctx, builtin, false)
	require.NoError(t, err)
	require.Equal(t, first, again)
	require.Len(t, cache.entries, 1+priceCatalogCustomLimit)
	require.EqualValues(t, 2+priceCatalogCustomLimit, calls.Load())
}

func TestPriceSourceCachePageFilteringAndBoundaries(t *testing.T) {
	rows := []SourceQuote{{Provider: "alpha", Model: "irrelevant"}}
	for i := range 32 {
		rows = append(rows, SourceQuote{Provider: "deepseek", Model: fmt.Sprintf("DeepSeek-Flash-%02d", i)})
	}
	cache := PriceCatalogCache{fetch: func(context.Context, PriceSource) ([]SourceQuote, error) {
		return rows, nil
	}}
	ctx := context.Background()
	req := PriceCatalogRequest{Source: PriceSource{Kind: "basellm"}, Search: "  FlASh- "}
	first, err := cache.Page(ctx, req)
	require.NoError(t, err)
	require.Equal(t, []string{"alpha", "deepseek"}, first.Providers)
	require.Equal(t, "deepseek", first.Provider)
	require.Equal(t, 32, first.Total)
	require.Len(t, first.Items, 30)

	req.Provider, req.Page = "unknown", 2
	second, err := cache.Page(ctx, req)
	require.NoError(t, err)
	require.Equal(t, first.FetchedAt, second.FetchedAt)
	require.Len(t, second.Items, 2)
	require.Equal(t, "DeepSeek-Flash-30", second.Items[0].Model)

	req.Page = 1 << 30
	empty, err := cache.Page(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, empty.Items)
	require.Empty(t, empty.Items)
	require.Equal(t, 32, empty.Total)

	req.Provider, req.Page, req.Search = "ALPHA", -1, ""
	other, err := cache.Page(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "alpha", other.Provider)
	require.Len(t, other.Items, 1)
	require.Equal(t, "irrelevant", other.Items[0].Model)
}
