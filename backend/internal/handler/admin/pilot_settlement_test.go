//go:build unit

package admin

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func newPilotSettlementTest(t *testing.T) (*sql.DB, func(string) *httptest.ResponseRecorder) {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_time_format=sqlite")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE usage_logs(
		created_at TIMESTAMP, requested_model TEXT, model TEXT, actual_cost NUMERIC,
		billing_type INTEGER, account_stats_cost NUMERIC, account_rate_multiplier NUMERIC)`)
	require.NoError(t, err)
	h := &ChannelHandler{pilotDB: db}
	r := gin.New()
	r.GET("/settlement", h.PilotSettlement)
	return db, func(date string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/settlement?date="+date, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
}

func TestPilotSettlement(t *testing.T) {
	db, call := newPilotSettlementTest(t)
	first := time.Date(2024, 3, 1, 16, 0, 0, 0, time.UTC)
	put := func(at time.Time, requested string, usage float64, billing int, cost, factor any) {
		t.Helper()
		_, err := db.Exec("INSERT INTO usage_logs VALUES (?, ?, 'legacy-model', ?, ?, ?, ?)", at, requested, usage, billing, cost, factor)
		require.NoError(t, err)
	}
	put(first.Add(-time.Second), "previous-day", 10, 0, 12, 1)
	put(first, " public ", 4, 1, 1, 0.5)
	put(first.Add(time.Minute), "public", 3, 0, nil, 2)
	put(first.Add(time.Hour), "", 1, 0, 0, 4)
	put(first.Add(2*time.Hour), "  ", 1, 1, 7, 0)
	put(first.Add(24*time.Hour-time.Second), "public", 2, 0, 2.5, nil)
	put(first.Add(24*time.Hour), "next-day", 20, 0, 123, 1)

	rec := call("2024-03-02")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Cache-Control"), "no-store")
	var body struct {
		Data pilotSettlement `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, pilotSettlement{
		Requests: 5, Usage: 11, SubscriptionRequests: 2, SubscriptionUsage: 5,
		KnownCost: 3, KnownRequests: 4, KnownUsage: 8,
		ByModel: []pilotModelUsage{
			{Model: "public", Requests: 3, Usage: 9, KnownCost: 3, KnownRequests: 2},
			{Model: "legacy-model", Requests: 2, Usage: 2, KnownRequests: 2},
		},
	}, body.Data)

	rec = call("2024-03-04")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"latestDate":"2024-03-03"`)
	require.Contains(t, rec.Body.String(), `"byModel":[]`)
	rec = call("2024-03-03&trend=7")
	require.Equal(t, 200, rec.Code)
	var week struct {
		Data []pilotUsageDay `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &week))
	require.Len(t, week.Data, 7)
	require.Zero(t, week.Data[0].Requests)
	require.Equal(t, float64(10), week.Data[4].Usage)
	require.Equal(t, pilotUsageDay{Date: "2024-03-02", Requests: 5, Usage: 11, KnownRequests: 4, KnownCost: 3}, week.Data[5])
	require.Equal(t, float64(20), week.Data[6].Usage)
}

func TestPilotSettlementValidation(t *testing.T) {
	db, call := newPilotSettlementTest(t)
	for _, date := range []string{"", "2021-02-29", "9999-10-10", "2024-01-01%27"} {
		require.Equal(t, http.StatusBadRequest, call(date).Code)
	}
	rec := call("2024-03-01")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotContains(t, rec.Body.String(), "latestDate")
	require.NoError(t, db.Close())
	rec = call("2024-03-01")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.NotContains(t, rec.Body.String(), "closed")
}
