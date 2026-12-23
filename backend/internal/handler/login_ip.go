package handler

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

var sharedLoginNetwork = netip.MustParsePrefix("100.64.0.0/10")

func parseLoginIP(raw string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil || addr.Zone() != "" {
		return netip.Addr{}, false
	}
	addr = addr.Unmap()
	return addr, addr.IsGlobalUnicast() || addr.IsLoopback()
}

// A raw CF-Connecting-IP or X-Forwarded-For is not evidence of identity.
// Only Gin's explicitly configured proxy chain can substitute for the peer.
func (h *AuthHandler) loginClient(c *gin.Context) (string, bool) {
	raw := c.RemoteIP()
	if h.cfg != nil && h.cfg.Server.TrustedProxiesConfigured && len(h.cfg.Server.TrustedProxies) > 0 {
		raw = ip.GetTrustedClientIP(c)
	}
	addr, ok := parseLoginIP(raw)
	if !ok {
		return "", false
	}
	return addr.String(), addr.IsGlobalUnicast() && !addr.IsPrivate() && !sharedLoginNetwork.Contains(addr) && !h.isLoginProxy(addr)
}

func (h *AuthHandler) isLoginProxy(addr netip.Addr) bool {
	if h.cfg == nil {
		return false
	}
	for _, raw := range h.cfg.Server.TrustedProxies {
		if _, cidr, err := net.ParseCIDR(raw); err == nil && cidr.Contains(net.IP(addr.AsSlice())) {
			return true
		}
		if proxy, err := netip.ParseAddr(raw); err == nil && proxy.Unmap() == addr {
			return true
		}
	}
	return false
}

func loginIPProtectedPath(path string) bool {
	const prefix = "/api/v1/auth/"
	rel, ok := strings.CutPrefix(path, prefix)
	if !ok {
		return false
	}
	// Registration also creates a signed-in session.
	return rel == "register" || rel == "login" || rel == "login/2fa" || strings.HasPrefix(rel, "passkey/login/") ||
		(strings.HasPrefix(rel, "oauth/") && !strings.HasPrefix(rel, "oauth/wechat/payment/"))
}

// Reject browser requests that could otherwise charge a visitor's address for
// failures caused by an unrelated site. A wildcard CORS policy is not consent.
func (h *AuthHandler) loginOriginAllowed(c *gin.Context) bool {
	if http.NewCrossOriginProtection().Check(c.Request) == nil {
		return true
	}
	origin := c.GetHeader("Origin")
	if h.cfg != nil && (strings.HasPrefix(origin, "https://") || strings.HasPrefix(origin, "http://")) {
		for _, allowed := range h.cfg.CORS.AllowedOrigins {
			if origin == allowed {
				return true
			}
		}
	}
	return false
}

// CheckLoginIP runs before credential verification. Session renewal, API calls,
// password recovery and the administration surface remain independent.
func (h *AuthHandler) CheckLoginIP(c *gin.Context) {
	if !loginIPProtectedPath(c.FullPath()) || h.loginIPs == nil {
		return
	}
	path := c.FullPath()
	if (path == "/api/v1/auth/register" || path == "/api/v1/auth/login" || path == "/api/v1/auth/login/2fa" ||
		strings.HasSuffix(path, "/bind-login")) && !h.loginOriginAllowed(c) {
		c.Abort()
		response.ErrorWithDetails(c, http.StatusForbidden, "请从本站发起登录", "LOGIN_ORIGIN_DENIED", nil)
		return
	}
	addr, auto := h.loginClient(c)
	if addr == "" {
		return
	}
	// A previously blocked IP might later become a trusted reverse proxy.
	client, _ := netip.ParseAddr(addr)
	if client.IsLoopback() || h.isLoginProxy(client) {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	status, err := h.loginIPs.Status(ctx, addr)
	if err != nil {
		slog.Error("login IP check unavailable", "error", err)
		c.Abort()
		response.ErrorWithDetails(c, http.StatusServiceUnavailable, "登录保护暂时不可用，请稍后重试", "LOGIN_IP_CHECK_UNAVAILABLE", nil)
		return
	}
	if status == service.LoginIPBlocked {
		c.Abort()
		response.ErrorWithDetails(c, http.StatusForbidden, "此 IP 已被限制登录，请联系管理员", "LOGIN_IP_BLOCKED", nil)
		return
	}
	if auto && status != service.LoginIPAllowed {
		c.Set("login_ip_candidate", addr)
	}
}

// Count only rejected credentials. A captcha failure, malformed body, expired
// challenge, rate limit or backend error is not a failed password attempt.
func (h *AuthHandler) recordLoginFailure(c *gin.Context, cause error) {
	addr := c.GetString("login_ip_candidate")
	if addr == "" || h.loginIPs == nil || (!errors.Is(cause, service.ErrInvalidCredentials) && !errors.Is(cause, service.ErrTotpInvalidCode)) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 3*time.Second)
	defer cancel()
	blocked, err := h.loginIPs.RecordFailure(ctx, addr)
	if err != nil {
		slog.Error("login failure evidence not saved", "error", err)
	} else if blocked {
		middleware.SetAuditExtra(c, map[string]any{"result": "auto_blocked", "login_ip": addr})
	}
}

func (h *AuthHandler) loginIPAdmin(c *gin.Context) (int64, bool) {
	actor, ok := middleware.GetAuthSubjectFromContext(c)
	role, _ := middleware.GetUserRoleFromContext(c)
	_, machine := middleware.MachineCredentialReason(c)
	if machine || !ok || actor.UserID <= 0 || role != service.RoleAdmin {
		response.Forbidden(c, "需要管理员登录会话")
		return 0, false
	}
	if h.loginIPs == nil {
		response.InternalError(c, "登录保护未初始化")
		return 0, false
	}
	return actor.UserID, true
}

func (h *AuthHandler) ListLoginIPs(c *gin.Context) {
	if _, ok := h.loginIPAdmin(c); !ok {
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	status := c.DefaultQuery("status", service.LoginIPBlocked)
	search := strings.TrimSpace(c.Query("search"))
	if page < 1 || page > 10000000 || size < 1 || size > 200 || len(search) > 45 ||
		(status != service.LoginIPBlocked && status != service.LoginIPAllowed && status != service.LoginIPReleased) {
		response.BadRequest(c, "筛选参数不正确")
		return
	}
	if addr, ok := parseLoginIP(search); ok {
		search = addr.String()
	}
	ctx := c.Request.Context()
	out, err := h.loginIPs.List(ctx, status, search, page, size)
	if err != nil {
		response.InternalError(c, "读取登录保护记录失败")
		return
	}
	out.Threshold = service.LoginIPThreshold
	out.WindowMinutes = service.LoginIPWindowMinutes
	out.ClientIP, out.AutoProtected = h.loginClient(c)
	if out.AutoProtected {
		state, err := h.loginIPs.Status(ctx, out.ClientIP)
		if err != nil {
			response.InternalError(c, "无法确认当前地址状态")
			return
		}
		out.AutoProtected = state != service.LoginIPAllowed
	}
	response.Success(c, out)
}

func (h *AuthHandler) ChangeLoginIP(c *gin.Context) {
	uid, ok := h.loginIPAdmin(c)
	if !ok {
		return
	}
	var change service.LoginIPChange
	if err := c.ShouldBindJSON(&change); err != nil {
		response.BadRequest(c, "请输入有效的 IP 地址与操作")
		return
	}
	addr, ok := parseLoginIP(change.IP)
	change.Note = strings.TrimSpace(change.Note)
	if !ok || utf8.RuneCountInString(change.Note) > 200 || strings.ContainsRune(change.Note, 0) {
		response.BadRequest(c, "请填写单个 IPv4 或 IPv6 地址，备注最多 200 个字符")
		return
	}
	change.IP = addr.String()
	switch change.Action {
	case "block":
		client, _ := h.loginClient(c)
		if change.IP == client || client == "" || h.isLoginProxy(addr) || addr.IsLoopback() || change.Note == "" {
			response.BadRequest(c, "请填写封禁原因，不能封禁当前地址、回环或可信代理")
			return
		}
	case "allow", "unblock", "remove_allow":
	default:
		response.BadRequest(c, "无效的登录保护操作")
		return
	}
	middleware.SetAuditAction(c, "login_ip."+change.Action)
	middleware.SetAuditExtra(c, map[string]any{"login_ip": change.IP})
	item, err := h.loginIPs.Change(c.Request.Context(), change, uid)
	if errors.Is(err, service.ErrLoginIPConflict) {
		response.Error(c, http.StatusConflict, "当前状态不支持此操作，请刷新列表后再试")
		return
	}
	if err != nil {
		response.InternalError(c, "更新登录保护失败")
		return
	}
	response.Success(c, item)
}
