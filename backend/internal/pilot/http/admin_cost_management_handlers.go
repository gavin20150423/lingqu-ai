package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) handleCostManagementOverview(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	overview, err := s.adminStore.CostManagementOverview(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "cost management overview unavailable")
		return
	}
	writeJSON(w, http.StatusOK, overview)
}

func (s *Server) handlePutCostManagementSettings(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	var settings CostManagementSettingsDTO
	if err := decodeJSON(r, &settings); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if settings.IntervalMinutes < 0 || settings.IntervalMinutes > maxUpstreamCostSyncIntervalMinutes {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("interval_minutes must be between 0 and %d", maxUpstreamCostSyncIntervalMinutes))
		return
	}
	if settings.AlertThresholdPercent <= 0 || settings.AlertThresholdPercent > 1000 {
		writeError(w, http.StatusBadRequest, "alert_threshold_percent must be between 1 and 1000")
		return
	}
	if err := s.adminStore.SaveCostManagementSettings(r.Context(), settings); err != nil {
		writeError(w, http.StatusServiceUnavailable, "cost management settings unavailable")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleCostManagementHistory(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	balanceAccountID, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("balance_account_id")), 10, 64)
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	history, err := s.adminStore.ListRecentCostSyncHistory(r.Context(), CostManagementHistoryQueryDTO{
		BalanceAccountID: balanceAccountID,
		AccountID:        r.URL.Query().Get("account_id"),
		Limit:            limit,
	})
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "cost management history unavailable")
		return
	}
	writeJSON(w, http.StatusOK, history)
}
