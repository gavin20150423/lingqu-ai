package sync

import (
	"context"
	"database/sql/driver"
	"regexp"
	"testing"
	"time"

	httpapi "github.com/Wei-Shaw/sub2api/internal/pilot/http"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAdminStoreChannelBalanceAccountLifecyclePreservesSecretKey(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	ctx := context.Background()

	mock.ExpectQuery("INSERT INTO subpilot_channel_balance_accounts").
		WithArgs(
			"Sub2API 主池", "sub2api", "https://sub2api.example.com", "https://pay.example.com", "secret-key", int64(0),
			true, 20.0, true, 6, "wechat", "ops-wechat", "主池", "", "", "", 1.0, 1.0, false, false,
		).
		WillReturnRows(sqlmock.NewRows(channelBalanceAccountColumns()).AddRow(channelBalanceAccountRow(
			int64(1), "Sub2API 主池", "sub2api", "https://sub2api.example.com", "https://pay.example.com", "secret-key", int64(0),
			true, 0.0, "USD", int64(0), 20.0, true, 6, int64(0), "wechat", "ops-wechat", "主池",
			time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC), time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC),
		)...))

	created, err := store.CreateChannelBalanceAccount(ctx, httpapi.ChannelBalanceAccountDTO{
		Name: "Sub2API 主池", Type: "sub2api", BaseURL: "https://sub2api.example.com/", RechargeURL: "https://pay.example.com",
		Key: "secret-key", Enabled: true, Threshold: 20, AlertEnabled: true, AlertCooldownHours: 6,
		ContactChannel: "wechat", ContactInfo: "ops-wechat", Remark: "主池",
	})
	if err != nil {
		t.Fatalf("CreateChannelBalanceAccount: %v", err)
	}
	if created.ID != 1 || !created.HasKey || created.Key != "" || created.ContactChannel != "wechat" {
		t.Fatalf("created = %+v", created)
	}

	mock.ExpectQuery(regexp.QuoteMeta(`
SELECT
id, name, type, base_url, recharge_url, key, upstream_user_id, enabled, balance, unit, balance_updated_time,
threshold, alert_enabled, alert_cooldown_hours, last_alert_time, contact_channel, contact_info, remark,
billing_identity, sub2api_email, sub2api_password, recharge_multiplier, cost_sync_enabled, cost_sync_locked,
cost_sync_last_time, cost_sync_last_success, cost_sync_last_message, balance_exchange_rate, created_at, updated_at
FROM subpilot_channel_balance_accounts
WHERE id = $1`)).
		WithArgs(int64(1)).
		WillReturnRows(sqlmock.NewRows(channelBalanceAccountColumns()).AddRow(channelBalanceAccountRow(
			int64(1), "Sub2API 主池", "sub2api", "https://sub2api.example.com", "https://pay.example.com", "secret-key", int64(0),
			true, 12.5, "USD", int64(1760000000), 20.0, true, 6, int64(0), "wechat", "ops-wechat", "主池",
			time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC), time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC),
		)...))
	got, err := store.GetChannelBalanceAccount(ctx, 1)
	if err != nil {
		t.Fatalf("GetChannelBalanceAccount: %v", err)
	}
	if got.Key != "secret-key" || got.HasKey {
		t.Fatalf("internal get should retain raw key and not sanitize: %+v", got)
	}

	mock.ExpectQuery("UPDATE subpilot_channel_balance_accounts").
		WithArgs(
			"Sub2API 主池 2", "sub2api", "https://sub2api.example.com", "", "secret-key", int64(0),
			false, 0.0, false, 24, "telegram", "@ops", "", "", "", "", 1.0, 1.0, false, false, int64(1),
		).
		WillReturnRows(sqlmock.NewRows(channelBalanceAccountColumns()).AddRow(channelBalanceAccountRow(
			int64(1), "Sub2API 主池 2", "sub2api", "https://sub2api.example.com", "", "secret-key", int64(0),
			false, 12.5, "USD", int64(1760000000), 0.0, false, 24, int64(0), "telegram", "@ops", "",
			time.Date(2026, 6, 19, 12, 0, 0, 0, time.UTC), time.Date(2026, 6, 19, 12, 30, 0, 0, time.UTC),
		)...))
	updated, err := store.UpdateChannelBalanceAccount(ctx, 1, httpapi.ChannelBalanceAccountDTO{
		Name: "Sub2API 主池 2", Type: "sub2api", BaseURL: "https://sub2api.example.com", Enabled: false,
		Key: "secret-key", AlertCooldownHours: 0, ContactChannel: "telegram", ContactInfo: "@ops",
	})
	if err != nil {
		t.Fatalf("UpdateChannelBalanceAccount: %v", err)
	}
	if updated.Key != "" || !updated.HasKey || updated.ContactChannel != "telegram" {
		t.Fatalf("updated = %+v", updated)
	}

	mock.ExpectExec("DELETE FROM subpilot_channel_balance_accounts").
		WithArgs(int64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := store.DeleteChannelBalanceAccount(ctx, 1); err != nil {
		t.Fatalf("DeleteChannelBalanceAccount: %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAdminStoreChannelBalanceOverviewAndSettings(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	ctx := context.Background()

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO subpilot_runtime_settings").
		WithArgs("channel_balance_auto_refresh_minutes", "30").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO subpilot_runtime_settings").
		WithArgs("upstream_cost_sync_interval_minutes", "12").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	if err := store.SaveChannelBalanceSettings(ctx, httpapi.ChannelBalanceSettingsDTO{AutoRefreshMinutes: 30, CostSyncIntervalMinutes: 12}); err != nil {
		t.Fatalf("SaveChannelBalanceSettings: %v", err)
	}

	mock.ExpectQuery("SELECT COALESCE").
		WillReturnRows(sqlmock.NewRows([]string{"auto_refresh_minutes", "cost_sync_interval_minutes"}).AddRow("30", "12"))
	mock.ExpectQuery("SELECT id, name, type, base_url").
		WillReturnRows(sqlmock.NewRows(channelBalanceAccountColumns()).
			AddRow(channelBalanceAccountRow(int64(2), "Low", "newapi", "https://newapi.example.com", "", "secret", int64(99), true, 3.0, "USD", int64(1760000001), 5.0, true, 24, int64(0), "qq", "10001", "低余额", time.Now(), time.Now())...).
			AddRow(channelBalanceAccountRow(int64(1), "Disabled", "sub2api", "https://sub2api.example.com", "", "", int64(0), false, 0.0, "USD", int64(0), 0.0, false, 24, int64(0), "", "", "", time.Now(), time.Now())...))

	overview, err := store.ChannelBalanceOverview(ctx)
	if err != nil {
		t.Fatalf("ChannelBalanceOverview: %v", err)
	}
	if overview.Settings.AutoRefreshMinutes != 30 || overview.Settings.CostSyncIntervalMinutes != 12 || overview.Summary.Total != 2 || overview.Summary.Monitored != 1 || overview.Summary.LowBalance != 1 || overview.Summary.AlertEnabled != 1 {
		t.Fatalf("overview = %+v", overview)
	}
	if len(overview.Items) != 2 || overview.Items[0].Key != "" || !overview.Items[0].HasKey || overview.Items[0].ContactChannel != "qq" {
		t.Fatalf("items = %+v", overview.Items)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAdminStoreUpdateChannelBalanceStoresRefreshResult(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	ctx := context.Background()

	mock.ExpectQuery("UPDATE subpilot_channel_balance_accounts").
		WithArgs(42.5, "USD", int64(1760000000), int64(1)).
		WillReturnRows(sqlmock.NewRows(channelBalanceAccountColumns()).AddRow(channelBalanceAccountRow(
			int64(1), "Sub2API", "sub2api", "https://sub2api.example.com", "", "secret", int64(0),
			true, 42.5, "USD", int64(1760000000), 20.0, true, 24, int64(0), "", "", "",
			time.Now(), time.Now(),
		)...))

	got, err := store.UpdateChannelBalance(ctx, 1, 42.5, "USD", 1760000000)
	if err != nil {
		t.Fatalf("UpdateChannelBalance: %v", err)
	}
	if got.Balance != 42.5 || got.BalanceUpdatedTime != 1760000000 || got.Key != "" || !got.HasKey {
		t.Fatalf("updated balance = %+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestCostCacheHourlyIncludesBothEdgesAndDailyRange(t *testing.T) {
	db, mock := newMockDB(t)
	zone := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 10, 9, 12, 30, 0, 0, zone)
	start := now.Add(-24 * time.Hour)
	hour := now.Truncate(time.Hour)
	mock.ExpectQuery("FROM usage_logs ul").WithArgs(sqlmock.AnyArg(), now).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "at", "requests", "hits", "input", "output", "created", "read", "max", "min"}).
			AddRow("5", "A", hour.Add(-24*time.Hour), 1, 1, 0, 1, 0, 10, 10, 10).
			AddRow("5", "A", hour.Add(-2*time.Hour), 1, 1, 10, 1, 0, 10, 10, 10).
			AddRow("5", "A", hour.Add(-time.Hour), 1, 0, 0, 2, 0, 0, nil, nil).
			AddRow("5", "A", hour, 1, 1, 20, 1, 10, 10, 10, 10))
	groups, err := NewAdminStore(db).costManagementCacheGroupsAt(context.Background(), now)
	if err != nil || len(groups) != 1 {
		t.Fatalf("hourly data: %v", err)
	}
	g := groups[0]
	if len(g.Hourly) != 25 || g.Hourly[0].At != start.Format(time.RFC3339) || g.Hourly[0].ReadTokens != 10 || g.Hourly[24].CacheHitRate != 25 ||
		g.MaxCacheHitRate24h != 100 || g.MinCacheHitRate24h != 25 || g.MaxCacheHitRateToday != 50 || g.MinCacheHitRateToday != 25 ||
		g.ReadTokens24h != 30 || g.ReadTokensToday != 20 || g.RequestsToday != 3 {
		t.Fatal("partial hour, today boundary or rate extrema missing")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAdminStoreCostManagementOverviewGroupsSnapshotsByBaseURL(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	ctx := context.Background()

	mock.ExpectQuery("SELECT COALESCE").
		WillReturnRows(sqlmock.NewRows([]string{"interval_minutes", "alert_enabled", "alert_threshold_percent"}).AddRow("15", "true", "25"))
	mock.ExpectQuery("SELECT id, balance_account_id").
		WillReturnRows(sqlmock.NewRows(costManagementHistoryColumns()).
			AddRow(costManagementHistoryRow(
				int64(10), int64(1), "上游A", "sub2api", "https://sub.example.com", "acct-1", "低价线路1", "sk-...abcd", "g1", "速度专线",
				0.1, nil, 0.1, "normal", 1.0, 0.1, 0.08, 0.08, 25.0, "cost_increased", "成本上升", false, int64(1760000000), true, true, time.Date(2026, 6, 21, 10, 0, 0, 0, time.UTC),
			)...))
	mock.ExpectQuery("JOIN subpilot_channel_balance_accounts b").
		WillReturnRows(sqlmock.NewRows(costManagementAccountColumns()).
			AddRow(costManagementAccountRow(
				int64(1), "上游A", "sub2api", "https://sub.example.com", "acct-1", "低价线路1", "sk-...abcd", "g1", "速度专线",
				0.1, nil, 0.1, "normal", 1.0, 0.1, 0.08, 0.08, 25.0, "cost_increased", "成本上升", false, int64(1760000000),
			)...).
			AddRow(costManagementAccountRow(
				int64(1), "上游A", "sub2api", "https://sub.example.com", "acct-2", "低价线路2", "sk-...efgh", "g2", "稳定专线",
				0.2, 0.15, 0.15, "dedicated", 1.0, 0.15, 0.15, 0.15, 0.0, "ok", "成本无需更新", false, int64(1760000001),
			)...))

	overview, err := store.CostManagementOverview(ctx)
	if err != nil {
		t.Fatalf("CostManagementOverview: %v", err)
	}
	if overview.Settings.IntervalMinutes != 15 || !overview.Settings.AlertEnabled || overview.Settings.AlertThresholdPercent != 25 {
		t.Fatalf("settings = %+v", overview.Settings)
	}
	if len(overview.Upstreams) != 1 || overview.Upstreams[0].BaseURL != "https://sub.example.com" || len(overview.Upstreams[0].Accounts) != 2 {
		t.Fatalf("upstreams = %+v", overview.Upstreams)
	}
	second := overview.Upstreams[0].Accounts[1]
	if second.MultiplierSource != "dedicated" || second.DedicatedMultiplier == nil || *second.DedicatedMultiplier != 0.15 {
		t.Fatalf("second account = %+v", second)
	}
	if len(overview.RecentChanges) != 1 || !overview.RecentChanges[0].Notified {
		t.Fatalf("recent changes = %+v", overview.RecentChanges)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAdminStoreCostManagementOverviewFiltersSoftDeletedAccounts(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	ctx := context.Background()

	mock.ExpectQuery("SELECT COALESCE").
		WillReturnRows(sqlmock.NewRows([]string{"interval_minutes", "alert_enabled", "alert_threshold_percent"}).AddRow("15", "true", "25"))
	mock.ExpectQuery("SELECT id, balance_account_id").
		WillReturnRows(sqlmock.NewRows(costManagementHistoryColumns()))
	mock.ExpectQuery("JOIN subpilot_channel_balance_accounts b").
		WillReturnRows(sqlmock.NewRows(costManagementAccountColumns()).
			AddRow(costManagementAccountRow(
				int64(1), "上游A", "sub2api", "https://sub.example.com", "acct-live", "当前账号", "sk-...live", "g1", "速度专线",
				0.1, nil, 0.1, "normal", 1.0, 0.1, 0.1, 0.1, 0.0, "ok", "成本无需更新", false, int64(1760000000),
			)...))

	overview, err := store.CostManagementOverview(ctx)
	if err != nil {
		t.Fatalf("CostManagementOverview: %v", err)
	}
	if len(overview.Upstreams) != 1 || len(overview.Upstreams[0].Accounts) != 1 || overview.Upstreams[0].Accounts[0].AccountID != "acct-live" {
		t.Fatalf("overview = %+v", overview.Upstreams)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAdminStoreCostManagementOverviewIncludesConfiguredAccountWithoutSnapshot(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	ctx := context.Background()

	mock.ExpectQuery("SELECT COALESCE").
		WillReturnRows(sqlmock.NewRows([]string{"interval_minutes", "alert_enabled", "alert_threshold_percent"}).AddRow("15", "true", "25"))
	mock.ExpectQuery("SELECT id, balance_account_id").
		WillReturnRows(sqlmock.NewRows(costManagementHistoryColumns()))
	mock.ExpectQuery("LEFT JOIN subpilot_cost_sync_snapshots").
		WillReturnRows(sqlmock.NewRows(costManagementAccountColumns()).
			AddRow(costManagementAccountRow(
				int64(7), "未同步上游", "sub2api", "https://sub.example.com", "acct-pending", "待同步账号", "", "", "",
				nil, nil, 0.0, "unknown", 1.0, 0.0, 0.08, 0.08, 0.0, "failed", "Sub2API 登录失败", false, int64(1760000000),
			)...))

	overview, err := store.CostManagementOverview(ctx)
	if err != nil {
		t.Fatalf("CostManagementOverview: %v", err)
	}
	if len(overview.Upstreams) != 1 || len(overview.Upstreams[0].Accounts) != 1 {
		t.Fatalf("upstreams = %+v", overview.Upstreams)
	}
	account := overview.Upstreams[0].Accounts[0]
	if account.AccountID != "acct-pending" || account.Status != "failed" || account.CurrentConfigCost != 0.08 {
		t.Fatalf("configured account = %+v", account)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAdminStoreListCostSyncSourceAccountsFiltersSoftDeletedAccounts(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	ctx := context.Background()

	mock.ExpectQuery("(?s)a.deleted_at IS NULL.*image_group.name").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "platform", "base_url", "api_key", "probe_model", "cost_cny_per_official_usd"}).
			AddRow("acct-live", "当前账号", "openai", "https://sub.example.com/", "sk-live", "gpt-image-2", 0.08))

	got, err := store.ListCostSyncSourceAccounts(ctx)
	if err != nil {
		t.Fatalf("ListCostSyncSourceAccounts: %v", err)
	}
	if len(got) != 1 || got[0].AccountID != "acct-live" || got[0].BaseURL != "https://sub.example.com" || got[0].ProbeModel != "gpt-image-2" {
		t.Fatalf("sources = %+v", got)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAdminStoreDeleteCostSyncSnapshotByBalanceAccountAndChannel(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)

	mock.ExpectExec("DELETE FROM subpilot_cost_sync_snapshots").
		WithArgs(int64(7), "acct-claude").
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := store.DeleteCostSyncSnapshot(context.Background(), 7, " acct-claude "); err != nil {
		t.Fatalf("DeleteCostSyncSnapshot: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAdminStoreNotificationConfigAndAlertMarker(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewAdminStore(db)
	ctx := context.Background()

	mock.ExpectBegin()
	for _, item := range []struct{ key, value string }{
		{"notification_bark_enabled", "true"},
		{"notification_bark_server_url", "https://api.day.app"},
		{"notification_bark_device_key", "device-1"},
		{"notification_bark_group", "SubPilot"},
		{"notification_dingtalk_enabled", "true"},
		{"notification_dingtalk_webhook", "https://oapi.dingtalk.com/robot/send?access_token=token"},
		{"notification_dingtalk_secret", "secret"},
		{"notification_email_enabled", "true"},
		{"notification_smtp_host", "smtp.example.com"},
		{"notification_smtp_port", "587"},
		{"notification_smtp_tls_mode", "starttls"},
		{"notification_smtp_username", "alerts@example.com"},
		{"notification_smtp_password", "smtp-secret"},
		{"notification_email_from", "alerts@example.com"},
		{"notification_email_recipients", "ops@example.com"},
		{"notification_last_test_time", "123"},
		{"notification_last_test_succeeded", "true"},
		{"notification_last_test_message", "ok"},
	} {
		mock.ExpectExec("INSERT INTO subpilot_runtime_settings").
			WithArgs(item.key, item.value).
			WillReturnResult(sqlmock.NewResult(1, 1))
	}
	mock.ExpectCommit()

	err := store.SaveNotificationConfig(ctx, httpapi.NotificationConfigDTO{
		BarkEnabled: true, BarkServerURL: "https://api.day.app/", BarkDeviceKey: "device-1", BarkGroup: "SubPilot",
		DingTalkEnabled: true, DingTalkWebhook: "https://oapi.dingtalk.com/robot/send?access_token=token", DingTalkSecret: "secret",
		EmailEnabled: true, SMTPHost: "smtp.example.com", SMTPPort: 587, SMTPTLSMode: "starttls",
		SMTPUsername: "alerts@example.com", SMTPPassword: "smtp-secret", EmailFrom: "alerts@example.com", EmailRecipients: "ops@example.com",
		LastTestTime: 123, LastTestSucceeded: true, LastTestMessage: "ok",
	})
	if err != nil {
		t.Fatalf("SaveNotificationConfig: %v", err)
	}

	mock.ExpectQuery("SELECT key, value FROM subpilot_runtime_settings").
		WillReturnRows(sqlmock.NewRows([]string{"key", "value"}).
			AddRow("notification_bark_enabled", "true").
			AddRow("notification_bark_server_url", "https://api.day.app").
			AddRow("notification_bark_device_key", "device-1").
			AddRow("notification_bark_group", "SubPilot").
			AddRow("notification_dingtalk_enabled", "true").
			AddRow("notification_dingtalk_webhook", "https://oapi.dingtalk.com/robot/send?access_token=token").
			AddRow("notification_dingtalk_secret", "secret").
			AddRow("notification_email_enabled", "true").
			AddRow("notification_smtp_host", "smtp.example.com").
			AddRow("notification_smtp_port", "587").
			AddRow("notification_smtp_tls_mode", "starttls").
			AddRow("notification_smtp_username", "alerts@example.com").
			AddRow("notification_smtp_password", "smtp-secret").
			AddRow("notification_email_from", "alerts@example.com").
			AddRow("notification_email_recipients", "ops@example.com").
			AddRow("notification_last_test_time", "123").
			AddRow("notification_last_test_succeeded", "true").
			AddRow("notification_last_test_message", "ok"))

	got, err := store.GetNotificationConfig(ctx)
	if err != nil {
		t.Fatalf("GetNotificationConfig: %v", err)
	}
	if !got.BarkEnabled || got.BarkDeviceKey != "device-1" || !got.DingTalkEnabled || got.DingTalkSecret != "secret" ||
		!got.EmailEnabled || got.SMTPHost != "smtp.example.com" || got.SMTPPassword != "smtp-secret" ||
		!got.LastTestSucceeded || got.LastTestTime != 123 {
		t.Fatalf("notification config = %+v", got)
	}

	mock.ExpectExec("UPDATE subpilot_channel_balance_accounts SET last_alert_time").
		WithArgs(int64(1760000000), int64(1)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := store.MarkChannelBalanceAlertSent(ctx, 1, 1760000000); err != nil {
		t.Fatalf("MarkChannelBalanceAlertSent: %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAdminStoreDailyProfitIncomeUsesRealBillingLogs(t *testing.T) {
	db, mock := newMockDB(t)
	newAPIDB, newAPIMock := newMockDB(t)
	store := NewAdminStoreWithNewAPIDB(db, newAPIDB, 500000)
	ctx := context.Background()

	mock.ExpectQuery("FROM usage_logs ul").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"count", "amount", "tokens"}).AddRow(int64(2), 1.23456, int64(1000)))
	newAPIMock.ExpectQuery("FROM logs").
		WithArgs(int64(1782921600), int64(1783008000)).
		WillReturnRows(sqlmock.NewRows([]string{"count", "quota", "tokens"}).AddRow(int64(3), 32989589.0, int64(2000)))

	got, err := store.DailyProfitIncome(ctx, httpapi.DailyProfitQueryDTO{Date: "2026-07-02", Timezone: "Asia/Shanghai"})
	if err != nil {
		t.Fatalf("DailyProfitIncome: %v", err)
	}
	if got.Sub2APIDirect.Status != "ok" || got.Sub2APIDirect.Amount != 1.2346 || got.Sub2APIDirect.Requests != 2 || got.Sub2APIDirect.Tokens != 1000 {
		t.Fatalf("sub2api direct income = %+v", got.Sub2APIDirect)
	}
	if got.NewAPI.Status != "ok" || got.NewAPI.Amount != 65.9792 || got.NewAPI.Requests != 3 || got.NewAPI.Tokens != 2000 {
		t.Fatalf("newapi income = %+v", got.NewAPI)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sub2api sql expectations: %v", err)
	}
	if err := newAPIMock.ExpectationsWereMet(); err != nil {
		t.Fatalf("newapi sql expectations: %v", err)
	}
}

func channelBalanceAccountColumns() []string {
	return []string{
		"id", "name", "type", "base_url", "recharge_url", "key", "upstream_user_id", "enabled", "balance", "unit", "balance_updated_time",
		"threshold", "alert_enabled", "alert_cooldown_hours", "last_alert_time", "contact_channel", "contact_info", "remark",
		"billing_identity", "sub2api_email", "sub2api_password", "recharge_multiplier", "cost_sync_enabled", "cost_sync_locked",
		"cost_sync_last_time", "cost_sync_last_success", "cost_sync_last_message", "balance_exchange_rate", "created_at", "updated_at",
	}
}

func channelBalanceAccountRow(values ...driver.Value) []driver.Value {
	base := append([]driver.Value{}, values[:18]...)
	base = append(base, "", "", "", 1.0, false, false, int64(0), false, "")
	base = append(base, 1.0)
	base = append(base, values[18:]...)
	return base
}

func costManagementAccountColumns() []string {
	return []string{
		"balance_account_id", "balance_account_name", "upstream_type", "base_url", "account_id", "account_name", "api_key_fingerprint",
		"group_id", "group_name", "normal_multiplier", "dedicated_multiplier", "effective_multiplier", "multiplier_source",
		"recharge_multiplier", "calculated_cost", "previous_cost", "current_config_cost", "change_percent", "status", "message",
		"locked", "last_sync_time",
	}
}

func costManagementAccountRow(values ...driver.Value) []driver.Value {
	return values
}

func costManagementHistoryColumns() []string {
	base := append([]string{"id"}, costManagementAccountColumns()...)
	return append(base, "success", "notified", "created_at")
}

func costManagementHistoryRow(values ...driver.Value) []driver.Value {
	return values
}
