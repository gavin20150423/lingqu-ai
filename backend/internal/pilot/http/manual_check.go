package httpapi

import (
	"context"
	"errors"
	"net/http"
)

// The embedded engine claims the matching scheduled job before running these
// synchronous admin operations. Standalone handlers use the same worker.
type ManualCheckFunc func(context.Context, string, int64) (CheckResult, error)

// Recheck destinations after fetching the current row. A manual task may run
// after its admin request finishes. Scheduled checks do not use this context.
type ManualBalancePolicy struct {
	AllowAccount func(int64, string) bool
	AllowAlerts  func(NotificationConfigDTO) bool
}

type manualBalanceKey struct{}

func WithManualBalancePolicy(ctx context.Context, policy *ManualBalancePolicy) context.Context {
	return context.WithValue(ctx, manualBalanceKey{}, policy)
}

type CheckResult struct {
	Checked  int
	Balances []ChannelBalanceRefreshResultDTO
	Review   ReviewStats
}

var ErrCheckBusy = errors.New("check already running")
var errBalanceNotFound = errors.New("channel balance account not found")

func (s *Server) checkNow(w http.ResponseWriter, r *http.Request, id string, balanceID int64) (CheckResult, bool) {
	check := s.manualCheck
	if check == nil {
		check = s.RunCheck
	}
	result, err := check(r.Context(), id, balanceID)
	switch {
	case err == nil:
		return result, true
	case errors.Is(err, ErrCheckBusy):
		writeError(w, http.StatusConflict, "check already running")
	case errors.Is(err, errBalanceNotFound):
		writeError(w, http.StatusNotFound, "channel balance account not found")
	default:
		writeError(w, http.StatusServiceUnavailable, "check failed")
	}
	return result, false
}

func (s *Server) RunCheck(ctx context.Context, id string, balanceID int64) (CheckResult, error) {
	var result CheckResult
	if s.adminStore == nil || balanceID < 0 || (balanceID > 0 && id == "video") {
		return result, errors.New("invalid check")
	}
	switch id {
	case "cost", "video":
		kind := id
		if id == "cost" {
			kind = "costs"
		}
		err := s.runReview(ctx, kind, balanceID, &result.Review)
		result.Checked = result.Review.Observed
		return result, err
	case "balance":
		if balanceID > 0 {
			account, err := s.adminStore.GetChannelBalanceAccount(ctx, balanceID)
			if err != nil || account.ID != balanceID || !account.Enabled {
				return result, errBalanceNotFound
			}
			result.Checked = 1
			result.Balances = []ChannelBalanceRefreshResultDTO{s.refreshChannelBalanceAccountContext(ctx, account)}
			if result.Balances[0].Skipped {
				return result, errors.New("balance destination changed")
			}
			return result, nil
		}
		view, err := s.adminStore.ChannelBalanceOverview(ctx)
		if err != nil {
			return result, err
		}
		result.Checked = len(view.Items)
		result.Balances, err = s.RefreshBalanceTargets(ctx, view)
		return result, err
	default:
		return result, errors.New("unknown check")
	}
}
