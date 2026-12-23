//go:build unit

package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPilotPricesValidatesAndForwardsScanScope(t *testing.T) {
	calls := make(chan httpapi.PriceReviewCommand, 2)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var cmd httpapi.PriceReviewCommand
		if r.URL.Path != "/v1/admin/price-review" || json.NewDecoder(r.Body).Decode(&cmd) != nil {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		calls <- cmd
		w.WriteHeader(http.StatusConflict)
	}))
	defer s.Close()
	p := pilotClient(pilotSettings{URL: s.URL}, "fixture")
	p.manage = true
	r := gin.New()
	r.POST("/review", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 13})
		p.Prices(c)
	})
	check := func(body string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/review", strings.NewReader(body)))
		require.Equal(t, status, w.Code)
	}
	const scoped = `{"action":"scan","kind":"costs","balance_account_id":7}`
	check(scoped, 403)
	p.checks = true
	check(`{"action":"scan","kind":"costs","balance_account_id":null}`, 400)
	check(`{"action":"scan","kind":"costs","balance_account_id":-1}`, 400)
	check(`{"action":"scan","kind":"video","balance_account_id":7}`, 400)
	require.Empty(t, calls)
	check(scoped, 409)
	require.Len(t, calls, 1)
	cmd := <-calls
	require.NotNil(t, cmd.BalanceID)
	require.Equal(t, int64(7), *cmd.BalanceID)
	require.Equal(t, int64(13), cmd.Actor)
	check(`{"action":"scan","kind":"costs"}`, 409)
	require.Len(t, calls, 1)
	require.Nil(t, (<-calls).BalanceID)
}
