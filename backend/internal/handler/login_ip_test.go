package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type loginIPFake struct {
	service.LoginIPRepository
	status          string
	err             error
	checked, failed []string
	last            service.LoginIPChange
}

func (r *loginIPFake) Status(_ context.Context, addr string) (string, error) {
	r.checked = append(r.checked, addr)
	return r.status, r.err
}
func (r *loginIPFake) RecordFailure(_ context.Context, addr string) (bool, error) {
	r.failed = append(r.failed, addr)
	return false, nil
}
func (r *loginIPFake) Change(_ context.Context, change service.LoginIPChange, _ int64) (service.LoginIPEntry, error) {
	r.last = change
	return service.LoginIPEntry{IP: change.IP}, nil
}

func TestLoginIPGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const userIP = "203.0.113.52"
	config := &config.Config{}
	config.Server.TrustedProxiesConfigured = true
	config.Server.TrustedProxies = []string{"10.2.0.0/16"}
	repo := &loginIPFake{}
	h := &AuthHandler{cfg: config, loginIPs: repo}
	engine := gin.New()
	require.NoError(t, engine.SetTrustedProxies(config.Server.TrustedProxies))
	engine.Use(func(c *gin.Context) { ip.SetLegacyForwardedIPTrust(c, true) }, h.CheckLoginIP)
	var failure error = service.ErrInvalidCredentials
	for _, path := range []string{"register", "login", "login/2fa", "passkey/login/begin", "oauth/pending/bind-login", "refresh", "logout", "forgot-password", "oauth/wechat/payment/start"} {
		engine.POST("/api/v1/auth/"+path, func(c *gin.Context) {
			h.recordLoginFailure(c, failure)
			c.Status(http.StatusUnauthorized)
		})
	}
	send := func(path, peer string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/"+path, nil)
		req.RemoteAddr = peer
		req.Header.Set("CF-Connecting-IP", "192.0.2.11")
		req.Header.Set("X-Forwarded-For", "192.0.2.12, "+userIP)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w.Code
	}
	// Neither forged legacy headers nor the leftmost XFF from an untrusted peer wins.
	require.Equal(t, 401, send("login", "198.51.100.42:5000"))
	require.Equal(t, 401, send("login", "10.2.0.3:5000"))
	require.Equal(t, 401, send("login", "[::ffff:203.0.113.52]:5000"))
	require.Equal(t, 401, send("login", "172.20.0.2:5000"))
	require.Equal(t, 401, send("login", "127.0.0.1:5000"))
	require.Equal(t, 401, send("login", "100.64.2.1:5000"))
	require.Equal(t, []string{"198.51.100.42", userIP, userIP}, repo.failed)
	repo.status = service.LoginIPAllowed
	require.Equal(t, 401, send("login", userIP+":5000"))
	repo.status = ""
	failure = errors.New("unrelated")
	require.Equal(t, 401, send("login", userIP+":5000"))
	require.Len(t, repo.failed, 3)
	failure = service.ErrTotpInvalidCode
	require.Equal(t, 401, send("login/2fa", userIP+":5000"))
	require.Len(t, repo.failed, 4)
	repo.status = service.LoginIPBlocked
	require.Equal(t, 401, send("login", "127.0.0.1:5000"))
	config.Server.TrustedProxies = append(config.Server.TrustedProxies, "::ffff:203.0.113.0/120")
	require.Equal(t, 401, send("login", userIP+":5000"))
	config.Server.TrustedProxies = config.Server.TrustedProxies[:1]
	for _, path := range []string{"register", "login", "login/2fa", "passkey/login/begin", "oauth/pending/bind-login"} {
		require.Equal(t, 403, send(path, userIP+":5000"))
	}
	for _, path := range []string{"logout", "refresh", "forgot-password", "oauth/wechat/payment/start"} {
		require.Equal(t, 401, send(path, userIP+":5000"))
	}
	require.Len(t, repo.failed, 4)
	repo.err = errors.New("storage unavailable")
	require.Equal(t, 503, send("login", userIP+":5000"))
}

func TestLoginIPRejectsUntrustedBrowserOriginBeforeCounting(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{}
	cfg.CORS.AllowedOrigins = []string{"*", "https://trusted.example"}
	repo := &loginIPFake{}
	h := &AuthHandler{cfg: cfg, loginIPs: repo}
	engine := gin.New()
	engine.POST("/api/v1/auth/login", h.CheckLoginIP, func(c *gin.Context) {
		h.recordLoginFailure(c, service.ErrInvalidCredentials)
		c.Status(http.StatusUnauthorized)
	})
	for _, tc := range []struct {
		origin, site string
		want         int
	}{
		{"https://other.example", "cross-site", 403},
		{"https://other.example", "", 403},
		{"null", "cross-site", 403},
		{"https://trusted.example", "cross-site", 401},
		{"https://app.example", "same-origin", 401},
		{"", "", 401},
	} {
		req := httptest.NewRequest(http.MethodPost, "https://app.example/api/v1/auth/login", nil)
		req.RemoteAddr = "203.0.113.52:5000"
		req.Header.Set("Sec-Fetch-Site", tc.site)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Content-Type", "text/plain")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, tc.want, w.Code)
	}
	require.Len(t, repo.failed, 3)
}

func TestLoginIPAdminChanges(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &loginIPFake{}
	h := &AuthHandler{loginIPs: repo}
	change := func(input, role, method string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/login-ips", strings.NewReader(input))
		c.Request.RemoteAddr = "192.0.2.10:443"
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 10})
		c.Set(string(middleware.ContextKeyUserRole), role)
		c.Set("auth_method", method)
		h.ChangeLoginIP(c)
		return w.Code
	}
	const valid = `{"ip":"::ffff:198.51.100.72","action":"allow"}`
	require.Equal(t, 403, change(valid, "user", "jwt"))
	require.Equal(t, 403, change(valid, "admin", "api_key"))
	for _, bad := range []string{
		`{"ip":"192.0.2.1/24","action":"allow"}`,
		`{"ip":"::ffff:192.0.2.10","action":"block","note":"test"}`,
		`{"ip":"127.0.0.1","action":"block","note":"test"}`,
		`{"ip":"::1","action":"block","note":"test"}`,
		`{"ip":"198.51.100.72","action":"block","note":"  "}`,
		`{"ip":"198.51.100.72","action":"noop"}`,
	} {
		require.Equal(t, 400, change(bad, "admin", "jwt"))
	}
	require.Empty(t, repo.last.IP)
	require.Equal(t, 200, change(valid, "admin", "jwt"))
	require.Equal(t, "198.51.100.72", repo.last.IP)
}
