package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// WritePriceCenterTx 只写入价格中心生成的两个定价快照。版本校验、历史记录和事务生命周期由调用方负责。
func (r *channelRepository) WritePriceCenterTx(ctx context.Context, tx *sql.Tx, ch *service.Channel) error {
	if tx == nil || ch == nil || ch.ID <= 0 {
		return errors.New("price center requires a transaction and an existing channel")
	}
	if err := replaceModelPricingTx(ctx, tx, ch.ID, ch.ModelPricing); err != nil {
		return err
	}
	return replaceAccountStatsPricingRulesTx(ctx, tx, ch.ID, ch.AccountStatsPricingRules)
}
