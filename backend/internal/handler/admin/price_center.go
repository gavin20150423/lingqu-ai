package admin

import (
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func priceInput(c *gin.Context, v any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
	if err := c.ShouldBindJSON(v); err != nil {
		response.BadRequest(c, "请检查价格参数和提交数量")
		return false
	}
	return true
}
func priceResult(c *gin.Context, data any, err error) {
	if !response.ErrorFrom(c, err) {
		response.Success(c, data)
	}
}
func (h *ChannelHandler) PriceSummary(c *gin.Context) {
	data, err := h.center.Summary(c.Request.Context())
	priceResult(c, data, err)
}
func (h *ChannelHandler) PriceState(c *gin.Context) {
	id, err := strconv.ParseInt(c.Query("channel_id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "请选择渠道")
		return
	}
	data, err := h.center.State(c.Request.Context(), id)
	priceResult(c, data, err)
}
func (h *ChannelHandler) PriceCatalog(c *gin.Context) {
	var req service.PriceCatalogRequest
	if !priceInput(c, &req) {
		return
	}
	data, err := h.center.Catalog(c.Request.Context(), req)
	priceResult(c, data, err)
}
func (h *ChannelHandler) PriceCheck(c *gin.Context) {
	var req struct {
		ID int64 `json:"channel_id"`
	}
	if !priceInput(c, &req) {
		return
	}
	priceResult(c, true, h.center.Check(c.Request.Context(), req.ID))
}
func (h *ChannelHandler) PricePreview(c *gin.Context) {
	var req service.ReviewRequest
	if !priceInput(c, &req) {
		return
	}
	actor, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || actor.UserID <= 0 {
		response.Unauthorized(c, "请登录管理账号")
		return
	}
	data, err := h.center.Preview(c.Request.Context(), actor.UserID, req)
	priceResult(c, data, err)
}
func (h *ChannelHandler) PriceConfirm(c *gin.Context) {
	var req struct {
		ID string `json:"id" binding:"required"`
	}
	if !priceInput(c, &req) {
		return
	}
	actor, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || actor.UserID <= 0 {
		response.Unauthorized(c, "请登录管理账号")
		return
	}
	priceResult(c, true, h.center.Confirm(c.Request.Context(), actor.UserID, req.ID))
}
func (h *ChannelHandler) PriceSimulate(c *gin.Context) {
	var req service.PriceSample
	if !priceInput(c, &req) {
		return
	}
	data, err := h.center.Simulate(c.Request.Context(), req)
	priceResult(c, data, err)
}
