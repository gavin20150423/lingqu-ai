package service

import (
	"context"
	"strings"
)

// User identity is always supplied separately by the authenticated workbench.
type VideoHistoryFilter struct {
	APIKeyID int64
	Search   string
	Status   string
	Page     int
	PageSize int
}

type VideoHistoryItem struct {
	Job        VideoJob
	Accessible bool
	Cancelable bool
}

type VideoHistoryCounts struct {
	All       int64 `json:"all"`
	Active    int64 `json:"active"`
	Completed int64 `json:"completed"`
	Failed    int64 `json:"failed"`
	Canceled  int64 `json:"canceled"`
}

type VideoHistoryPage struct {
	Items  []VideoHistoryItem
	Counts VideoHistoryCounts
}

// History reads recorded jobs only. Polling a list must never submit, refresh
// or settle a job, even when the original key or account has been retired.
func (s *XiaoVideoService) History(ctx context.Context, userID int64, filter VideoHistoryFilter) (VideoHistoryPage, error) {
	if s == nil || s.repo == nil {
		return VideoHistoryPage{}, ErrVideoExecutionDisabled
	}
	if userID <= 0 {
		return VideoHistoryPage{}, ErrVideoRequestInvalid
	}
	page, err := s.repo.ListVideoHistory(ctx, userID, filter)
	if err != nil {
		return VideoHistoryPage{}, err
	}
	s.markCancelableHistory(ctx, page.Items)
	return page, nil
}

// Cancellation is optional. Resolve adapters in one batch and fail closed
// without making the history unavailable if account metadata cannot be read.
func (s *XiaoVideoService) markCancelableHistory(ctx context.Context, items []VideoHistoryItem) {
	if s.accountRepo == nil {
		return
	}
	var candidates []*VideoHistoryItem
	var ids []int64
	for i := range items {
		item := &items[i]
		job := &item.Job
		if !item.Accessible || (job.Status != "pending" && job.Status != "running") ||
			job.UpstreamJobID == "" || strings.HasPrefix(job.UpstreamJobID, videoCreatingUpstreamPrefix) ||
			strings.HasPrefix(job.UpstreamJobID, videoRetryableUpstreamPrefix) {
			continue
		}
		candidates = append(candidates, item)
		ids = append(ids, job.AccountID)
	}
	if len(ids) == 0 {
		return
	}
	accounts, err := s.accountRepo.GetByIDs(ctx, ids)
	if err != nil {
		return
	}
	adapters := make(map[int64]videoProviderAdapter, len(accounts))
	for _, account := range accounts {
		if account == nil || account.Platform != PlatformXiaoAPI || account.Type != AccountTypeAPIKey ||
			strings.TrimSpace(account.GetCredential("api_key")) == "" || strings.TrimSpace(account.GetCredential("base_url")) == "" {
			continue
		}
		if adapter, err := videoProviderAdapterForAccount(account); err == nil {
			adapters[account.ID] = adapter
		}
	}
	for _, item := range candidates {
		if adapter := adapters[item.Job.AccountID]; adapter != nil {
			_, item.Cancelable = adapter.Endpoint(videoOperationCancel, item.Job.UpstreamJobID)
		}
	}
}
