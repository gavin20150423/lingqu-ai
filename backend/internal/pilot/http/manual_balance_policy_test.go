package httpapi

import (
	"context"
	"testing"
)

func TestManualBalanceRechecksStoredTargetsBeforeDial(t *testing.T) {
	account := ChannelBalanceAccountDTO{ID: 9, Type: "sub2api", Enabled: true, BaseURL: "http://legacy.invalid", Threshold: 1, AlertEnabled: true}
	store := &recordingAdminStore{balanceAccounts: []ChannelBalanceAccountDTO{account}}
	s := &Server{adminStore: store}
	count := 0
	ctx := WithManualBalancePolicy(context.Background(), &ManualBalancePolicy{
		AllowAccount: func(id int64, raw string) bool {
			count++
			if id != 9 || raw != account.BaseURL {
				t.Fatal("check must use the current credential row")
			}
			return false
		},
		AllowAlerts: func(NotificationConfigDTO) bool { return false },
	})
	res, err := s.RunCheck(ctx, "balance", 0)
	if err != nil || len(res.Balances) != 1 || !res.Balances[0].Skipped || res.Balances[0].Success || count != 1 {
		t.Fatal("unauthorized batch entry should be skipped")
	}
	if _, err = s.RunCheck(ctx, "balance", 9); err == nil || count != 2 {
		t.Fatal("single refresh must fail closed")
	}
	if sent, msg := s.maybeSendLowBalanceAlert(ctx, account, 123456); sent || msg != "通知地址未授权" {
		t.Fatal("notification destination was not rechecked")
	}
}
