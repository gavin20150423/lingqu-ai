package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type videoTariffRouteUsers struct{ service.UserRepository }

func (videoTariffRouteUsers) GetByID(_ context.Context, id int64) (*service.User, error) {
	role := service.RoleUser
	if id == 2 {
		role = service.RoleAdmin
	}
	return &service.User{ID: id, Role: role, Status: service.StatusActive}, nil
}

func (videoTariffRouteUsers) GetUserAvatar(context.Context, int64) (*service.UserAvatar, error) {
	return nil, nil
}

type videoTariffRouteStore struct {
	service.VideoRepository
	saved   []service.VideoTariff
	deleted []string
	ids     []int64
}

func (r *videoTariffRouteStore) ListVideoTariffs(context.Context) ([]service.VideoTariff, error) {
	return r.saved, nil
}

func (r *videoTariffRouteStore) UpsertVideoTariff(_ context.Context, price service.VideoTariff) error {
	r.saved = append(r.saved, price)
	return nil
}

func (r *videoTariffRouteStore) DeleteVideoTariff(_ context.Context, model, resolution string) error {
	r.deleted = []string{model, resolution}
	return nil
}

func (r *videoTariffRouteStore) VideoStabilityStats(_ context.Context, ids []int64) ([]service.VideoStability, error) {
	r.ids = ids
	return []service.VideoStability{{AccountID: ids[0], Model: "public", Successes: 3, Failures: 1}}, nil
}

func TestVideoTariffAdminRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	store := &videoTariffRouteStore{}
	video := service.NewXiaoVideoService(store, nil, nil, nil, nil, nil, nil)
	handlers := &handler.Handlers{Admin: &handler.AdminHandlers{}, XiaoVideo: handler.NewXiaoVideoHandler(video, nil)}
	users := videoTariffRouteUsers{}
	cfg := &config.Config{JWT: config.JWTConfig{Secret: t.Name(), ExpireHour: 1}}
	auth := service.NewAuthService(nil, nil, nil, nil, cfg, nil, nil, nil, nil, nil, nil, nil, nil)
	adminAuth := middleware.NewAdminAuthMiddleware(auth, service.NewUserService(users, nil, nil, nil), nil, nil)
	audit := middleware.AuditLogMiddleware(func(c *gin.Context) { c.Header("X-Test-Audited", "yes"); c.Next() })
	verified := false
	stepUp := middleware.StepUpAuthMiddleware(func(c *gin.Context) {
		if !verified {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Next()
	})
	RegisterAdminRoutes(router.Group("/api/v1"), handlers, adminAuth, audit, stepUp, nil, nil)
	token := func(id int64) string {
		u, err := users.GetByID(context.Background(), id)
		require.NoError(t, err)
		value, err := auth.GenerateToken(context.Background(), u)
		require.NoError(t, err)
		return value
	}
	user, admin := token(1), token(2)
	send := func(method, suffix, jwt, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/admin/video-tariffs"+suffix, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if jwt != "" {
			req.Header.Set("Authorization", "Bearer "+jwt)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, "%s %s", method, suffix)
		if jwt == admin {
			require.Equal(t, "yes", rec.Header().Get("X-Test-Audited"))
		}
		return rec
	}
	const fields = `"model":"public","resolution":"720p","billing_unit":"per_request","reference_video_multiplier":1`
	const free = `{` + fields + `,"unit_price":0}`
	const key = "?model=public&resolution=720p"
	const stats = "/stability?ids=7,9"
	for _, route := range []struct{ method, suffix string }{
		{"GET", ""}, {"GET", stats}, {"PUT", ""}, {"DELETE", key},
	} {
		send(route.method, route.suffix, "", "", http.StatusUnauthorized)
		send(route.method, route.suffix, user, "", http.StatusForbidden)
	}
	send("PUT", "", admin, free, http.StatusForbidden)
	send("DELETE", key, admin, "", http.StatusForbidden)
	require.Empty(t, store.saved)
	require.Empty(t, store.deleted)

	for _, invalid := range []string{"/stability", "/stability?ids=1,", "/stability?ids=-1", "/stability?ids=1,a"} {
		send("GET", invalid, admin, "", http.StatusBadRequest)
	}
	require.Nil(t, store.ids)
	got := send("GET", stats, admin, "", http.StatusOK)
	require.Equal(t, []int64{7, 9}, store.ids)
	require.JSONEq(t, `{"code":0,"message":"success","data":[{"account_id":7,"model":"public","successes":3,"failures":1}]}`, got.Body.String())

	verified = true
	for _, invalid := range []string{
		`{` + fields + `}`, `{` + fields + `,"unit_price":null}`,
		`{` + fields + `,"unit_price":0,"account_id":7}`,
		`{` + fields + `,"unit_price":0,"upstream_amount":1}`,
		free + free,
	} {
		send("PUT", "", admin, invalid, http.StatusBadRequest)
	}
	require.Empty(t, store.saved)
	got = send("PUT", "", admin, free, http.StatusOK)
	require.JSONEq(t, `{"code":0,"message":"success","data":`+free+`}`, got.Body.String())
	require.Len(t, store.saved, 1)
	require.Zero(t, store.saved[0].UnitPrice)
	verified = false
	got = send("GET", "", admin, "", http.StatusOK)
	require.JSONEq(t, `{"code":0,"message":"success","data":[`+free+`]}`, got.Body.String())
	verified = true
	send("DELETE", "?model=public", admin, "", http.StatusBadRequest)
	require.Empty(t, store.deleted)
	send("DELETE", key, admin, "", http.StatusOK)
	require.Equal(t, []string{"public", "720p"}, store.deleted)
}
