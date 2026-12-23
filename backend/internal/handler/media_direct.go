package handler

import (
	"context"
	"net/http"
	"slices"
	"time"

	lib "github.com/Wei-Shaw/sub2api/internal/medialibrary"
	"github.com/Wei-Shaw/sub2api/internal/mediastore"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func (h *MediaLibraryHandler) directDestination(c *gin.Context) (storageDestination, bool) {
	s, err := h.mediaDestination(c.Request.Context(), false)
	if err != nil || s.tos == nil || !s.status.Enabled {
		response.Error(c, http.StatusServiceUnavailable, "素材暂时无法读取，请稍后再试")
		return storageDestination{}, false
	}
	origins := c.Request.Header.Values("Origin")
	fetchSite := c.GetHeader("Sec-Fetch-Site")
	if len(origins) != 1 || !slices.Contains(s.status.Origins, origins[0]) || fetchSite == "cross-site" {
		response.Error(c, http.StatusForbidden, "请在授权站点内读取素材")
		return storageDestination{}, false
	}
	return s, true
}

// Direct signs one exact object. Only the metadata request goes through the
// application. Never return or log a ticket until the debit and limits commit.
func (h *MediaLibraryHandler) Direct(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Content-Type-Options", "nosniff")
	s, ok := h.directDestination(c)
	if !ok {
		return
	}
	uid, id, purpose := mediaUser(c), c.Param("id"), c.Query("purpose")
	access := c.GetHeader("X-Media-Access")
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	if err := h.db.CheckAccess(ctx, uid, id, purpose, access, true); err != nil {
		mediaError(c, err)
		return
	}
	a, err := h.db.Get(ctx, uid, id)
	if err != nil || a.Backend != "tos" {
		mediaError(c, lib.ErrAccess)
		return
	}
	addr := c.RemoteIP()
	if h.storage.trustProxy {
		addr = ip.GetTrustedClientIP(c)
	}
	st := s.status
	limits := lib.DirectLimits{UserPerMinute: st.UserPerMinute, IPPerMinute: st.IPPerMinute, UserDailyGB: st.UserDailyGB, Revision: st.Revision}
	if err = h.db.CheckDirectLimits(ctx, uid, addr, a.Size, limits); err != nil {
		mediaError(c, err)
		return
	}
	ticket, err := h.storage.sign(ctx, s.tos, lib.Key(uid, a.ID), a.Size, time.Duration(st.TTL)*time.Second)
	if err != nil {
		mediaError(c, mediastore.ErrStorage)
		return
	}
	cost, err := h.db.ConfirmDirect(ctx, uid, id, purpose, access, addr, limits)
	if err != nil {
		mediaError(c, err)
		return
	}
	h.refreshMediaBalance(uid, cost)
	mediaResult(c, ticket, nil)
}

func (h *MediaLibraryHandler) refreshMediaBalance(uid int64, cost float64) {
	if cost > 0 && h.cache != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = h.cache.InvalidateUserBalance(ctx, uid)
	}
}
