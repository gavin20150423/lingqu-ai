package handler

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/service/qualitysvg"
	"github.com/gin-gonic/gin"
)

func qualityError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrQualityBusy), errors.Is(err, service.ErrQualityConflict):
		response.Error(c, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrQualityPreview):
		response.Error(c, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrQualityKey), errors.Is(err, service.ErrQualityJudge), errors.Is(err, service.ErrQualityScope), errors.Is(err, service.ErrQualityInput), errors.Is(err, service.ErrQualityCost), errors.Is(err, service.ErrQualityExcluded):
		response.BadRequest(c, err.Error())
	case errors.Is(err, service.ErrChannelMonitorDisabled):
		response.ErrorFrom(c, err)
	default:
		response.InternalError(c, "巡检服务暂不可用")
	}
}

func sendQualityPreview(c *gin.Context, q *service.QualityMonitor, groups []int64, public bool) {
	group, _ := strconv.ParseInt(c.Query("group_id"), 10, 64)
	if c.Query("frames") == "1" {
		png, err := q.Frames(c.Request.Context(), group, c.Query("model"), c.Query("preview_id"), groups, public)
		if err != nil {
			qualityError(c, err)
			return
		}
		c.Header("X-Content-Type-Options", "nosniff")
		response.Success(c, gin.H{"png_base64": png})
		return
	}
	artifact, err := q.Preview(c.Request.Context(), group, c.Query("model"), c.Query("preview_id"), groups, public)
	if err != nil {
		qualityError(c, err)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	if doc, ok := strings.CutPrefix(artifact, qualitysvg.HTMLPrefix); ok {
		response.Success(c, gin.H{"html_base64": base64.StdEncoding.EncodeToString([]byte(doc))})
		return
	}
	response.Success(c, gin.H{"svg_base64": base64.StdEncoding.EncodeToString([]byte(artifact))})
}

func (h *ChannelMonitorV2Handler) QualityReports(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	var filter service.ChannelMonitorV2Filter
	// This user endpoint must stay scoped even for an administrator in user mode.
	if !h.scopeFilter(c, &filter, false) {
		return
	}
	if h.service == nil || h.service.Quality == nil {
		response.InternalError(c, "巡检服务未连接")
		return
	}
	if strings.HasSuffix(c.FullPath(), "/preview") {
		sendQualityPreview(c, h.service.Quality, filter.AllowedGroupIDs, true)
		return
	}
	reports, err := h.service.Quality.PublicReports(c.Request.Context(), filter.AllowedGroupIDs)
	if err != nil {
		qualityError(c, err)
		return
	}
	response.Success(c, gin.H{"items": reports})
}

// Spend-authorizing changes are restricted to the signed-in admin. No backend
// admin API key may spend against its creator's personal billing keys.
func (h *ChannelMonitorV2Handler) AdminQuality(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 || !channelMonitorV2IsAdmin(c) || c.GetString("auth_method") != "jwt" {
		response.Forbidden(c, "请使用管理员账号登录")
		return
	}
	if h.service == nil || h.service.Quality == nil {
		response.InternalError(c, "巡检服务未连接")
		return
	}
	q := h.service.Quality
	ctx := c.Request.Context()
	owner := subject.UserID
	if c.Param("group") != "" {
		group, err := strconv.ParseInt(c.Param("group"), 10, 64)
		var input struct {
			Participating *bool `json:"participating"`
			Confirm       bool  `json:"confirm_cost"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		if err != nil || group <= 0 || c.ShouldBindJSON(&input) != nil || input.Participating == nil {
			response.BadRequest(c, "请指定参与巡检的分组及勾选状态")
			return
		}
		if err = q.SetParticipation(ctx, owner, group, *input.Participating, input.Confirm); err != nil {
			qualityError(c, err)
			return
		}
		response.Success(c, gin.H{"saved": true})
		return
	}
	if c.Request.Method == http.MethodGet {
		if strings.HasSuffix(c.FullPath(), "/preview") {
			sendQualityPreview(c, q, nil, false)
			return
		}
		plans, err := q.Plans(ctx, owner, nil, false)
		if err != nil {
			qualityError(c, err)
			return
		}
		response.Success(c, gin.H{"items": plans})
		return
	}
	var id int64
	var err error
	if c.Param("id") != "" {
		id, err = strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id <= 0 {
			response.BadRequest(c, "无效的计划编号")
			return
		}
	}
	if c.Request.Method == http.MethodDelete {
		if err = q.Delete(ctx, id); err != nil {
			qualityError(c, err)
			return
		}
		response.Success(c, gin.H{"deleted": true})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	var in service.QualitySettings
	if err = c.ShouldBindJSON(&in); err != nil {
		response.BadRequest(c, "请检查巡检参数")
		return
	}
	if c.Request.Method == http.MethodPost && id > 0 {
		if err = q.Queue(ctx, owner, id, in.Confirm); err != nil {
			qualityError(c, err)
			return
		}
		response.Accepted(c, gin.H{"queued": true})
		return
	}
	if err = q.Save(ctx, owner, id, in); err != nil {
		qualityError(c, err)
		return
	}
	response.Success(c, gin.H{"saved": true})
}

// TaskPlans uses the same monitor availability check as the V2 runner.
func (h *ChannelMonitorV2Handler) TaskPlans(ctx context.Context, owner int64) ([]service.QualityPlan, error) {
	if h == nil || h.service == nil || h.service.Quality == nil {
		return nil, service.ErrChannelMonitorDisabled
	}
	return h.service.Quality.TaskPlans(ctx, owner)
}
