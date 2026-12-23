package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	gocache "github.com/patrickmn/go-cache"
	"golang.org/x/sync/singleflight"
)

const ChatModelWindowHours = 24

type ChatModelMetric struct {
	Model       string   `json:"model"`
	SuccessRate *float64 `json:"success_rate"`
	AvgMS       *float64 `json:"avg_ms"`
	TTFTMS      *float64 `json:"ttft_ms"`
}

type chatModelMetricsReader interface {
	GetChatModelMetrics(context.Context, int64, []string, time.Time, time.Time, bool) ([]ChatModelMetric, error)
}

type chatModelMetricsCache struct {
	byGroup *gocache.Cache
	flight  singleflight.Group
}

type chatModelMetricsEntry struct {
	key     string
	metrics []ChatModelMetric
}

func newChatModelMetricsCache() chatModelMetricsCache {
	return chatModelMetricsCache{byGroup: gocache.New(30*time.Second, time.Minute)}
}

// ChatModelMetrics caches one authorized model selection per group, never the
// caller's credentials or an unbounded collection of user-selected subsets.
func (s *UsageService) ChatModelMetrics(ctx context.Context, groupID int64, models []string, errorsEnabled bool) ([]ChatModelMetric, error) {
	if len(models) == 0 {
		return []ChatModelMetric{}, nil
	}
	reader, ok := s.usageRepo.(chatModelMetricsReader)
	if !ok || groupID <= 0 {
		return nil, errors.New("chat model metrics unavailable")
	}

	groupKey := strconv.FormatInt(groupID, 10)
	key := groupKey + ":" + strconv.FormatBool(errorsEnabled) + ":" + strings.Join(models, "\x00")
	cache := s.chatMetrics.byGroup
	result := s.chatMetrics.flight.DoChan(key, func() (any, error) {
		if cache != nil {
			if item, ok := cache.Get(groupKey); ok {
				if entry, valid := item.(chatModelMetricsEntry); valid && entry.key == key {
					return entry.metrics, nil
				}
			}
		}

		// A client disconnect should not cancel a query shared by other users.
		queryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		end := time.Now().UTC()
		metrics, err := reader.GetChatModelMetrics(queryCtx, groupID, models, end.Add(-ChatModelWindowHours*time.Hour), end, errorsEnabled)
		if err != nil {
			return nil, err
		}
		if cache != nil {
			cache.SetDefault(groupKey, chatModelMetricsEntry{key: key, metrics: metrics})
		}
		return metrics, nil
	})

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return nil, r.Err
		}
		metrics, valid := r.Val.([]ChatModelMetric)
		if !valid {
			return nil, errors.New("invalid chat model metrics result")
		}
		return metrics, nil
	}
}
