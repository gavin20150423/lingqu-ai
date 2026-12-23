package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

func (s *Server) handleManualChannelProbe(w http.ResponseWriter, r *http.Request) {
	if s.manualProbe == nil {
		writeError(w, http.StatusServiceUnavailable, "manual probe is not configured")
		return
	}
	accountID := r.PathValue("account_id")
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	result, err := s.manualProbe(ctx, accountID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if result.Success {
		s.healthOverlay.markProbeSuccess(accountID)
	} else {
		s.healthOverlay.markProbeFailure(accountID, result.StatusCode, core.ErrorType(result.ErrorType), "", result.ErrorMessage)
	}
	s.dashboardCache.invalidate()
	writeJSON(w, http.StatusOK, result)
}
