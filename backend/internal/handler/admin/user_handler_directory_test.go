package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type directoryService struct {
	service.AdminService
	filters service.UserListFilters
	calls   int
}

func (d *directoryService) ListUsers(_ context.Context, _, _ int, f service.UserListFilters, _, _ string) ([]service.User, int64, error) {
	d.filters = f
	d.calls++
	return []service.User{
		{ID: 5, MediaTier: "vip", LifetimeSpend: 53.75, ExclusiveGroups: []service.UserExclusiveGroup{{ID: 4, Name: "Group"}}},
		{ID: 6, MediaTier: "normal"},
	}, 2, nil
}

func TestAdminUserList_Directory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &directoryService{}
	h := NewUserHandler(svc, nil, nil, nil, nil, nil, nil)
	r := gin.New()
	r.GET("/users", h.List)
	get := func(path string, scoped bool, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/users"+path, nil)
		if scoped {
			req = req.WithContext(adminaccess.WithPrincipal(req.Context(), &adminaccess.Principal{KeyID: "test", Policy: adminaccess.Policy{GlobalPermissions: []string{"users.read"}}}))
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.Bytes()
	}
	data := get("", false, http.StatusOK)
	require.True(t, svc.filters.IncludeAdminDetails)
	var result struct {
		Data struct {
			Items []map[string]json.RawMessage `json:"items"`
			Total int64                        `json:"total"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(data, &result))
	require.EqualValues(t, 2, result.Data.Total)
	items := result.Data.Items
	require.Len(t, items, 2)
	require.JSONEq(t, `"vip"`, string(items[0]["media_tier"]))
	require.JSONEq(t, `53.75`, string(items[0]["lifetime_spend"]))
	require.JSONEq(t, `[{"id":4,"name":"Group"}]`, string(items[0]["exclusive_groups"]))
	require.JSONEq(t, `[]`, string(items[1]["exclusive_groups"]))
	require.JSONEq(t, `0`, string(items[1]["lifetime_spend"]))
	get("?media_tier=vip&exclusive_group=9&api_key_group_id=42&include_subscriptions=false", false, http.StatusOK)
	require.Equal(t, "vip", svc.filters.MediaTier)
	require.EqualValues(t, 9, svc.filters.ExclusiveGroupID)
	require.EqualValues(t, 42, svc.filters.APIKeyGroupID)
	require.Nil(t, svc.filters.HasExclusiveGroup)
	require.False(t, *svc.filters.IncludeSubscriptions)
	for group, want := range map[string]bool{"any": true, "none": false} {
		get("?exclusive_group="+group, false, http.StatusOK)
		require.NotNil(t, svc.filters.HasExclusiveGroup)
		require.Equal(t, want, *svc.filters.HasExclusiveGroup)
		require.Zero(t, svc.filters.ExclusiveGroupID)
	}
	data = get("", true, http.StatusOK)
	require.False(t, svc.filters.IncludeAdminDetails)
	for _, field := range []string{"media_tier", "lifetime_spend", "exclusive_groups"} {
		require.NotContains(t, string(data), field)
	}
	calls := svc.calls
	for _, q := range []string{"?media_tier=vip", "?exclusive_group=any"} {
		get(q, true, http.StatusForbidden)
	}
	for _, q := range []string{"?media_tier=other", "?exclusive_group=0", "?exclusive_group=-1", "?exclusive_group=hello", "?exclusive_group=9223372036854775808"} {
		get(q, false, http.StatusBadRequest)
	}
	require.Equal(t, calls, svc.calls)
}
