package service

import (
	"context"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestValidateXiaoAPIAccountAcceptsDynamicUpstreamConfiguration(t *testing.T) {
	account := &Account{
		Platform: PlatformXiaoAPI,
		Type:     AccountTypeAPIKey,
		Credentials: map[string]any{
			"base_url":                     "https://provider.example/custom/prefix/v1",
			XiaoVideoProtocolCredentialKey: XiaoVideoProtocolOpenAISora,
			"api_key":                      "provider-secret",
			"model_mapping": map[string]any{
				"public-video": "provider-video-v2",
			},
			XiaoVideoPricingCredentialKey: []any{
				map[string]any{
					"model":                  "public-video",
					"resolution":             "1080p",
					"price_per_second":       0.8,
					"audio_price_per_second": 0.2,
					"default_resolution":     true,
					"default_duration":       6,
				},
			},
		},
	}

	require.NoError(t, validateXiaoAPIAccount(account))
}

// The embedded repository deliberately implements reads only. Any mutation
// before a rejected write reaches the assertion would panic the test.
type videoAccountWriteGuardRepo struct{ videoAccountRepoStub }

func (r *videoAccountWriteGuardRepo) GetByIDs(ctx context.Context, ids []int64) ([]*Account, error) {
	accounts := make([]*Account, 0, len(ids))
	for _, id := range ids {
		account, err := r.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	return accounts, nil
}

func TestVideoProviderWritesRejectRetiredProtocols(t *testing.T) {
	ctx := context.Background()
	active := videoTestAccount(1, 7, "https://upstream.example.test")
	legacy := mappedVideoAccount(2)
	native := historicalNativeVideoTestAccount(3, 7, "https://upstream.example.test")
	repo := &videoAccountWriteGuardRepo{videoAccountRepoStub{accounts: []Account{active, legacy, native}}}
	svc := &adminServiceImpl{accountRepo: repo}
	const reason = "XIAOAPI_VIDEO_PROTOCOL_INVALID"
	for _, credentials := range []map[string]any{
		{XiaoVideoProtocolCredentialKey: " CTMOAI "},
		{XiaoVideoProtocolCredentialKey: XiaoVideoProtocolNative},
		{XiaoVideoProtocolCredentialKey: ""},
		{XiaoVideoProtocolCredentialKey: nil},
		{XiaoVideoProtocolCredentialKey: "Custom_JSON"},
		{XiaoVideoProtocolCredentialKey: map[string]any{}},
		{XiaoVideoAdapterCredentialKey: map[string]any{}},
		{XiaoVideoProtocolCredentialKey: XiaoVideoProtocolOpenAISora, XiaoVideoAdapterCredentialKey: "{}"},
	} {
		_, err := svc.CreateAccount(ctx, &CreateAccountInput{
			Platform: PlatformXiaoAPI, Type: AccountTypeAPIKey,
			Credentials: credentials, SkipDefaultGroupBind: true,
		})
		require.Equal(t, reason, infraerrors.Reason(err))
		_, err = svc.UpdateAccount(ctx, active.ID, &UpdateAccountInput{Credentials: credentials})
		require.Equal(t, reason, infraerrors.Reason(err))
		_, err = svc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{AccountIDs: []int64{active.ID}, Credentials: credentials})
		require.Equal(t, reason, infraerrors.Reason(err))
	}

	// Existing records without a protocol must not silently become OpenAI Sora accounts.
	_, err := svc.CreateAccount(ctx, &CreateAccountInput{Platform: PlatformXiaoAPI, Type: AccountTypeAPIKey, SkipDefaultGroupBind: true})
	require.Equal(t, reason, infraerrors.Reason(err))
	for _, account := range []Account{legacy, native} {
		_, err = svc.UpdateAccount(ctx, account.ID, &UpdateAccountInput{Credentials: active.Credentials})
		require.Equal(t, reason, infraerrors.Reason(err))
		_, err = svc.UpdateAccount(ctx, account.ID, &UpdateAccountInput{Type: AccountTypeOAuth})
		require.Equal(t, reason, infraerrors.Reason(err))
		_, err = svc.BulkUpdateAccounts(ctx, &BulkUpdateAccountsInput{AccountIDs: []int64{active.ID, account.ID}, Credentials: active.Credentials})
		require.Equal(t, reason, infraerrors.Reason(err))
	}
	require.NoError(t, validateVideoCredentialChange(&active, active.Credentials))
}

func TestValidateXiaoAPIAccountRejectsInvalidConfiguration(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Account)
		reason string
	}{
		{name: "oauth", mutate: func(account *Account) { account.Type = AccountTypeOAuth }, reason: "XIAOAPI_ACCOUNT_TYPE_INVALID"},
		{name: "missing api key", mutate: func(account *Account) { delete(account.Credentials, "api_key") }, reason: "XIAOAPI_API_KEY_REQUIRED"},
		{name: "invalid base url", mutate: func(account *Account) { account.Credentials["base_url"] = "provider.local/v1" }, reason: "XIAOAPI_BASE_URL_INVALID"},
		{name: "invalid video protocol", mutate: func(account *Account) { account.Credentials[XiaoVideoProtocolCredentialKey] = "unknown" }, reason: "XIAOAPI_VIDEO_PROTOCOL_INVALID"},
		{name: "missing pricing", mutate: func(account *Account) { delete(account.Credentials, XiaoVideoPricingCredentialKey) }, reason: "XIAOAPI_VIDEO_PRICING_INVALID"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			account := &Account{
				Platform: PlatformXiaoAPI,
				Type:     AccountTypeAPIKey,
				Credentials: map[string]any{
					"base_url":                     "https://provider.example/v1",
					XiaoVideoProtocolCredentialKey: XiaoVideoProtocolOpenAISora,
					"api_key":                      "provider-secret",
					XiaoVideoPricingCredentialKey: []any{
						map[string]any{"model": "video", "resolution": "720p", "price_per_second": 1, "default_duration": 4},
					},
				},
			}
			tt.mutate(account)
			err := validateXiaoAPIAccount(account)
			require.Error(t, err)
			require.Equal(t, tt.reason, infraerrors.Reason(err))
		})
	}
}
