package sync

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

// accountsQuotaSuspensionSQL 必须与 adapters.go 中 SetChannelQuotaSuspension 的
// 第二条 UPDATE 逐字节一致。刻意用精确匹配（而非宽松的 "UPDATE accounts"）：
// 这条语句是安全关键——它绝不能顺手改 accounts.schedulable，否则会覆盖管理员的
// 手动开关。任何列变动都会让本测试失败，强制 review。
const accountsQuotaSuspensionSQL = `UPDATE accounts
SET temp_unschedulable_until = to_timestamp($2::double precision / 1000.0),
    temp_unschedulable_reason = 'quota exhausted (subpilot, auto-resume)',
    updated_at = now()
WHERE id::text = $1
  AND deleted_at IS NULL
  AND (temp_unschedulable_until IS NULL OR temp_unschedulable_until < to_timestamp($2::double precision / 1000.0))`

const subpilotSuspensionSQL = `UPDATE subpilot_channel_configs SET suspended_until_ms = $2, updated_at = now() WHERE account_id = $1`

func TestObservationsOnlyDoesNotSuspendGatewayAccount(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	store.ObservationsOnly()
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(subpilotSuspensionSQL)).WithArgs("921", int64(5000)).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := store.SetChannelQuotaSuspension(context.Background(), "921", 5000); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestSetChannelQuotaSuspensionMirrorsToSub2API 覆盖 2026-10-12 事故：
// SubPilot 的配额挂起只写了自己的表，Sub2API（cdn/api.gavinteam.online 直连入口）
// 仍在调度已耗尽配额的账号，持续 402。挂起必须同时落到 accounts.temp_unschedulable_until
// ——那是 Sub2API 原生的"到点自动恢复"字段，其调度查询会过滤它。
func TestSetChannelQuotaSuspensionMirrorsToSub2API(t *testing.T) {
	db, mock := newMockDB(t)
	store := &AdminStore{db: db}

	const untilMS = int64(1791820800000) // 2026-10-13 00:00 +08:00

	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(subpilotSuspensionSQL)).
		WithArgs("921", untilMS).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(accountsQuotaSuspensionSQL)).
		WithArgs("921", untilMS).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if err := store.SetChannelQuotaSuspension(context.Background(), "921", untilMS); err != nil {
		t.Fatalf("SetChannelQuotaSuspension: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestSetChannelQuotaSuspensionTrimsAccountID 账号 ID 前后空格应被裁剪后再落库。
func TestSetChannelQuotaSuspensionTrimsAccountID(t *testing.T) {
	db, mock := newMockDB(t)
	store := &AdminStore{db: db}

	const untilMS = int64(1791820800000)

	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(subpilotSuspensionSQL)).
		WithArgs("921", untilMS).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(accountsQuotaSuspensionSQL)).
		WithArgs("921", untilMS).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if err := store.SetChannelQuotaSuspension(context.Background(), "  921  ", untilMS); err != nil {
		t.Fatalf("SetChannelQuotaSuspension: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

// TestSetChannelQuotaSuspensionSkipsInvalidArgs 非法入参（空账号 / 非正时间戳）
// 必须直接返回 nil 且完全不碰数据库。给 sqlmock 不设任何期望即可证明这一点。
func TestSetChannelQuotaSuspensionSkipsInvalidArgs(t *testing.T) {
	db, mock := newMockDB(t)
	store := &AdminStore{db: db}

	cases := []struct {
		name      string
		accountID string
		untilMS   int64
	}{
		{"empty account id", "", 1791820800000},
		{"blank account id", "   ", 1791820800000},
		{"zero until", "921", 0},
		{"negative until", "921", -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := store.SetChannelQuotaSuspension(context.Background(), tc.accountID, tc.untilMS); err != nil {
				t.Fatalf("expected nil error, got %v", err)
			}
		})
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("no DB interaction expected, got: %v", err)
	}
}

// TestSetChannelQuotaSuspensionRollsBackOnAccountsFailure 第二条 UPDATE 失败时，
// 整个事务必须回滚——否则会出现"SubPilot 已挂起、Sub2API 未挂起"的不一致状态，
// 正是本改动要消除的问题。
func TestSetChannelQuotaSuspensionRollsBackOnAccountsFailure(t *testing.T) {
	db, mock := newMockDB(t)
	store := &AdminStore{db: db}

	const untilMS = int64(1791820800000)
	boom := errors.New("accounts update failed")

	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(subpilotSuspensionSQL)).
		WithArgs("921", untilMS).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(accountsQuotaSuspensionSQL)).
		WithArgs("921", untilMS).
		WillReturnError(boom)
	mock.ExpectRollback()

	err := store.SetChannelQuotaSuspension(context.Background(), "921", untilMS)
	if !errors.Is(err, boom) {
		t.Fatalf("expected wrapped %v, got %v", boom, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}
