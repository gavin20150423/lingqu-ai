package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *XiaoVideoHandler) ListVideoTariffs(c *gin.Context) {
	tariffs, err := h.service.ListVideoTariffs(c.Request.Context())
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, tariffs)
}

func (h *XiaoVideoHandler) UpsertVideoTariff(c *gin.Context) {
	// A missing or null price must never turn into a free tariff.
	var input struct {
		Model                    string   `json:"model"`
		Resolution               string   `json:"resolution"`
		BillingUnit              string   `json:"billing_unit"`
		UnitPrice                *float64 `json:"unit_price"`
		ReferenceVideoMultiplier float64  `json:"reference_video_multiplier"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 8192))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "请提交单条完整的视频售价规则")
		return
	}
	if input.UnitPrice == nil {
		response.BadRequest(c, "请填写视频单价，免费时请显式填写 0")
		return
	}
	tariff, err := h.service.SaveVideoTariff(c.Request.Context(), service.VideoTariff{
		Model:                    input.Model,
		Resolution:               input.Resolution,
		BillingUnit:              input.BillingUnit,
		UnitPrice:                *input.UnitPrice,
		ReferenceVideoMultiplier: input.ReferenceVideoMultiplier,
	})
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, tariff)
}

func (h *XiaoVideoHandler) DeleteVideoTariff(c *gin.Context) {
	err := h.service.DeleteVideoTariff(c.Request.Context(), c.Query("model"), c.Query("resolution"))
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

func (h *XiaoVideoHandler) VideoStabilityStats(c *gin.Context) {
	parts := strings.SplitN(c.Query("ids"), ",", service.MaxVideoStabilityAccounts+1)
	ids := make([]int64, len(parts))
	for i, part := range parts {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil {
			response.ErrorFrom(c, service.ErrVideoStabilityIDsInvalid)
			return
		}
		ids[i] = id
	}
	stats, err := h.service.VideoStabilityStats(c.Request.Context(), ids)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, stats)
}
