//go:build integration

package handler

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/gin-gonic/gin"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

type loginIPMissingUser struct{ service.UserRepository }

func (loginIPMissingUser) GetByEmail(context.Context, string) (*service.User, error) {
	return nil, service.ErrUserNotFound
}

// Set LOGIN_IP_TEST_DATABASE_URL to a disposable PostgreSQL instance.
// Use a dedicated schema even there, since concurrent requests need separate connections.
func TestLoginIPPostgres(t *testing.T) {
	dsn := os.Getenv("LOGIN_IP_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("LOGIN_IP_TEST_DATABASE_URL not set")
	}
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer admin.Close()
	schema := fmt.Sprintf("test_guard_%d", time.Now().UnixNano())
	_, err = admin.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	defer admin.Exec("DROP SCHEMA " + schema + " CASCADE")
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	params := u.Query()
	params.Set("search_path", schema)
	u.RawQuery = params.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(2)
	migration, err := migrations.FS.ReadFile("257_login_ip_protection.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(migration))
	require.NoError(t, err)
	repo := repository.NewLoginIPRepository(db)
	cfg := &config.Config{}
	auth := service.NewAuthService(nil, loginIPMissingUser{}, nil, nil, cfg, nil, nil, nil, nil, nil, nil, nil, nil)
	h := &AuthHandler{cfg: cfg, authService: auth, loginIPs: repo}
	r := gin.New()
	require.NoError(t, r.SetTrustedProxies(nil))
	r.POST("/api/v1/auth/login", h.CheckLoginIP, h.Login)
	const addr = "203.0.113.13"
	login := func() int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"none@example.test","password":"test-only"}`))
		req.RemoteAddr = addr + ":5050"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("CF-Connecting-IP", "198.51.100.23")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	ctx := context.Background()
	_, err = db.Exec("INSERT INTO login_ip_failures(ip,failed_at) VALUES($1,now()-interval '11 minutes')", addr)
	require.NoError(t, err)
	for i := 0; i < service.LoginIPThreshold; i++ {
		require.Equal(t, 401, login())
	}
	require.Equal(t, 403, login())
	list, err := repo.List(ctx, "blocked", "203.0.113", 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, list.Total)
	require.Len(t, list.Items, 1)
	entry := list.Items[0]
	require.Equal(t, addr, entry.IP)
	require.Equal(t, "automatic", entry.Source)
	require.NotEmpty(t, entry.Reason)
	require.Equal(t, service.LoginIPThreshold, entry.Failures)
	require.NotNil(t, entry.BlockedAt)
	change := func(action string) service.LoginIPEntry {
		entry, err := repo.Change(ctx, service.LoginIPChange{IP: addr, Action: action, Note: "test"}, 3)
		require.NoError(t, err)
		return entry
	}
	require.Equal(t, entry.Reason, change("unblock").Reason)
	require.Equal(t, 401, login())
	change("allow")
	for i := 0; i <= service.LoginIPThreshold; i++ {
		require.Equal(t, 401, login())
	}
	_, err = repo.Change(ctx, service.LoginIPChange{IP: addr, Action: "block", Note: "conflict"}, 3)
	require.ErrorIs(t, err, service.ErrLoginIPConflict)
	change("remove_allow")
	var wg sync.WaitGroup
	failures := make(chan error, service.LoginIPThreshold)
	for i := 0; i < service.LoginIPThreshold; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := repo.RecordFailure(ctx, addr); failures <- err }()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		require.NoError(t, err)
	}
	require.Equal(t, 403, login())
	require.Equal(t, entry.Reason, change("allow").Reason)
	require.Equal(t, 401, login())
	change("remove_allow")
	require.Equal(t, 401, login())
	change("block")
	require.Equal(t, 403, login())
	require.Equal(t, "test", change("unblock").Reason)
}
