package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
)

// This admin-only snapshot is for comparison by the embedded planner. Never
// call /select for previews: it reserves budget, consumes trials and takes leases.
func (s *Server) handleCandidatePreview(w http.ResponseWriter, r *http.Request) {
	gid := r.PathValue("group_id")
	platform := strings.TrimSpace(r.URL.Query().Get("platform"))
	if platform == "" || gid == "" {
		writeError(w, http.StatusBadRequest, "group and platform required")
		return
	}
	if s.snapshotProvider == nil {
		writeError(w, http.StatusServiceUnavailable, "snapshot unavailable")
		return
	}
	var status SnapshotStatusDTO
	if provider, ok := s.snapshotProvider.(SnapshotStatusProvider); ok {
		status = provider.SnapshotStatus()
		if !status.Ready {
			writeError(w, http.StatusServiceUnavailable, "snapshot not ready")
			return
		}
	}
	snap, err := s.snapshotProvider.Snapshot(r.Context(), SnapshotQuery{GroupID: gid, Platform: platform})
	if err != nil || snap.GroupID != gid {
		writeError(w, http.StatusServiceUnavailable, "snapshot unavailable")
		return
	}
	cfg := snap.GroupConfig
	items := append([]core.ChannelCandidate(nil), snap.Candidates...)
	// Both apply and observeRecovery prune state and advance recovery markers.
	// Use private copies containing only the requested group.
	overlay := newDispatchHealthOverlay()
	s.healthOverlay.mu.Lock()
	for _, item := range items {
		if entry, ok := s.healthOverlay.entries[item.AccountID]; ok {
			overlay.entries[item.AccountID] = entry
		}
	}
	s.healthOverlay.mu.Unlock()
	ledger := newDispatchSelectionLedger()
	s.selectionLedger.mu.Lock()
	for _, item := range items {
		key := selectionLedgerKey(gid, item.AccountID)
		if entry, ok := s.selectionLedger.entries[key]; ok {
			ledger.entries[key] = entry
		}
		if entry, ok := s.selectionLedger.recovery[key]; ok {
			ledger.recovery[key] = entry
		}
	}
	s.selectionLedger.mu.Unlock()
	for i := range items {
		if s.runtime != nil {
			items[i].Inflight += s.runtime.Inflight(items[i].AccountID)
		}
	}
	now := time.Now()
	overlay.apply(items)
	ledger.apply(gid, items, now)
	ttft := cfg.MaxAcceptableTTFTMS
	if ttft <= 0 {
		ttft = defaultMaxAcceptableTTFTMS
	}
	req := core.SelectRequest{
		Platform: platform, GroupID: gid, Candidates: items, MaxAcceptableTTFTMS: ttft,
		RecoveryTrialAccountIDs: ledger.observeRecovery(gid, items, now),
		Policy: core.SelectPolicy{
			ForcedAccountID: cfg.ForcedAccountID, PreferredAccountID: cfg.PreferredAccountID,
			ForcedFallback: fallbackOrSmart(cfg.ForcedFallback), StickyTTLMS: cfg.StickyTTLMS,
			DispatchStrategy: core.DispatchStrategy(cfg.DispatchStrategy), OAuthPreference: snap.OAuthPreference,
			Tuning: dispatchTuningFromDTO(cfg.DispatchTuning),
		},
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"schema": 1, "request": req, "stale": status.Stale, "observedAt": now,
		"dispatchEnabled": !snap.DispatchDisabled, "groupEnabled": cfg.GroupID == "" || cfg.Enabled,
	})
}
