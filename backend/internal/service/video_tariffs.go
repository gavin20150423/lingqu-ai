package service

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

// VideoTariff is a public selling price shared by all accounts serving this
// exact model and resolution. Zero is a valid, explicitly configured price.
type VideoTariff struct {
	Model                    string  `json:"model"`
	Resolution               string  `json:"resolution"`
	BillingUnit              string  `json:"billing_unit"`
	UnitPrice                float64 `json:"unit_price"`
	ReferenceVideoMultiplier float64 `json:"reference_video_multiplier"`
}

type VideoStability struct {
	AccountID int64  `json:"account_id"`
	Model     string `json:"model"`
	Successes int    `json:"successes"`
	Failures  int    `json:"failures"`
}

type VideoTariffRepository interface {
	ListVideoTariffs(context.Context) ([]VideoTariff, error)
	UpsertVideoTariff(context.Context, VideoTariff) error
	DeleteVideoTariff(context.Context, string, string) error
	VideoStabilityStats(context.Context, []int64) ([]VideoStability, error)
}

const MaxVideoStabilityAccounts = 100

var ErrVideoStabilityIDsInvalid = infraerrors.BadRequest("VIDEO_STABILITY_IDS_INVALID", "请提供 1 至 100 个有效的视频账号 ID")

func (s *XiaoVideoService) ListVideoTariffs(ctx context.Context) ([]VideoTariff, error) {
	if s == nil || s.repo == nil {
		return nil, ErrVideoExecutionDisabled
	}
	return s.repo.ListVideoTariffs(ctx)
}

func videoTariffKey(model, resolution string) (string, string, error) {
	model, resolution = strings.TrimSpace(model), strings.TrimSpace(resolution)
	if model == "" || utf8.RuneCountInString(model) > 128 || strings.IndexFunc(model, unicode.IsControl) >= 0 {
		return "", "", infraerrors.BadRequest("VIDEO_TARIFF_MODEL_INVALID", "公开模型名称应为 1 至 128 个字符，不能包含控制字符")
	}
	if resolution == "" || utf8.RuneCountInString(resolution) > 32 || strings.IndexFunc(resolution, unicode.IsControl) >= 0 {
		return "", "", infraerrors.BadRequest("VIDEO_TARIFF_RESOLUTION_INVALID", "分辨率应为 1 至 32 个字符，不能包含控制字符")
	}
	return model, resolution, nil
}

// Match NUMERIC(20, 8) without silently rounding a small positive price to zero.
func validVideoTariffNumber(value, minimum float64) bool {
	return value >= minimum && value < 1e12 && decimal.NewFromFloat(value).Exponent() >= -8
}

func (s *XiaoVideoService) SaveVideoTariff(ctx context.Context, t VideoTariff) (VideoTariff, error) {
	if s == nil || s.repo == nil {
		return VideoTariff{}, ErrVideoExecutionDisabled
	}
	var err error
	t.Model, t.Resolution, err = videoTariffKey(t.Model, t.Resolution)
	if err != nil {
		return VideoTariff{}, err
	}
	t.BillingUnit = strings.TrimSpace(t.BillingUnit)
	if t.BillingUnit != "per_second" && t.BillingUnit != "per_request" {
		return VideoTariff{}, infraerrors.BadRequest("VIDEO_TARIFF_UNIT_INVALID", "计费单位必须为 per_second 或 per_request")
	}
	if !validVideoTariffNumber(t.UnitPrice, 0) {
		return VideoTariff{}, infraerrors.BadRequest("VIDEO_TARIFF_PRICE_INVALID", "单价须大于等于 0，最多 12 位整数和 8 位小数")
	}
	if !validVideoTariffNumber(t.ReferenceVideoMultiplier, 1) {
		return VideoTariff{}, infraerrors.BadRequest("VIDEO_TARIFF_MULTIPLIER_INVALID", "参考视频倍率须大于等于 1，最多 12 位整数和 8 位小数")
	}
	if err := s.repo.UpsertVideoTariff(ctx, t); err != nil {
		return VideoTariff{}, err
	}
	return t, nil
}

func (s *XiaoVideoService) DeleteVideoTariff(ctx context.Context, model, resolution string) error {
	if s == nil || s.repo == nil {
		return ErrVideoExecutionDisabled
	}
	model, resolution, err := videoTariffKey(model, resolution)
	if err != nil {
		return err
	}
	return s.repo.DeleteVideoTariff(ctx, model, resolution)
}

func (s *XiaoVideoService) VideoStabilityStats(ctx context.Context, accountIDs []int64) ([]VideoStability, error) {
	if s == nil || s.repo == nil {
		return nil, ErrVideoExecutionDisabled
	}
	if len(accountIDs) == 0 || len(accountIDs) > MaxVideoStabilityAccounts {
		return nil, ErrVideoStabilityIDsInvalid
	}
	for _, id := range accountIDs {
		if id <= 0 {
			return nil, ErrVideoStabilityIDsInvalid
		}
	}
	return s.repo.VideoStabilityStats(ctx, accountIDs)
}
