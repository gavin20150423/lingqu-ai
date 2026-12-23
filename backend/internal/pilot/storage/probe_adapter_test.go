package storage

import (
	"context"
	"database/sql/driver"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/core"
	"github.com/Wei-Shaw/sub2api/internal/pilot/probe"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestProbeStoreListsEnabledGroupsWithConfiguredOrDefaultInterval(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewProbeStore(db, 15*time.Minute)

	mock.ExpectQuery("FROM groups g").
		WillReturnRows(sqlmock.NewRows([]string{"group_id", "probe_interval_seconds"}).
			AddRow("group-a", 300).
			AddRow("group-b", 0))

	got, err := store.ProbeGroups(context.Background())
	if err != nil {
		t.Fatalf("ProbeGroups: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("groups len = %d, want 2", len(got))
	}
	if got[0].ID != "group-a" || got[0].ProbeInterval != 5*time.Minute {
		t.Fatalf("first group = %+v", got[0])
	}
	if got[1].ID != "group-b" || got[1].ProbeInterval != 15*time.Minute {
		t.Fatalf("second group = %+v", got[1])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestProbeStoreAccountsForGroupParsesCredentialsAndProbeConfig(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewProbeStore(db, 15*time.Minute)
	lastProbed := time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)

	mock.ExpectQuery(regexp.QuoteMeta("JOIN account_groups ag ON ag.account_id = a.id") + "(?s).*" + regexp.QuoteMeta("WHERE ag.group_id::text = $1")).
		WithArgs("group-a").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "platform", "type", "status", "schedulable", "credentials", "probe_interval_seconds", "probe_model", "probe_prompt", "probe_as_claude_code", "suspended_until_ms", "last_probed_at",
		}).AddRow(
			"acct-1",
			"openai",
			"apikey",
			"active",
			true,
			`{"api_key":"sk-test","base_url":"https://api.example.com","models":["gpt-4.1-nano","gpt-4.1-mini"]}`,
			120,
			"gpt-4.1-nano",
			"reply only READY",
			false,
			nil,
			lastProbed,
		))

	got, err := store.AccountsForGroup(context.Background(), "group-a")
	if err != nil {
		t.Fatalf("AccountsForGroup: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("accounts len = %d, want 1", len(got))
	}
	account := got[0]
	if account.ID != "acct-1" || account.Platform != probe.PlatformOpenAI || account.APIKey != "sk-test" || account.BaseURL != "https://api.example.com" {
		t.Fatalf("account credentials = %+v", account)
	}
	if len(account.AvailableModels) != 2 || account.AvailableModels[0] != "gpt-4.1-nano" || account.ProbeModelOverride != "gpt-4.1-nano" || account.ProbePrompt != "reply only READY" || account.ProbeAsClaudeCode {
		t.Fatalf("account model config = %+v", account)
	}
	if account.ProbeInterval != 2*time.Minute || !account.LastProbedAt.Equal(lastProbed) {
		t.Fatalf("account schedule = %+v", account)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestProbeStoreProbeAccountsAggregatesGroupsAndLastProbeByAccount(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewProbeStore(db, 15*time.Minute)
	lastProbed := time.Date(2026, 6, 20, 9, 0, 0, 0, time.UTC)

	mock.ExpectQuery(regexp.QuoteMeta("string_agg(DISTINCT ag.group_id::text")).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "platform", "type", "status", "schedulable", "credentials", "probe_interval_seconds", "probe_model", "probe_prompt", "probe_as_claude_code", "suspended_until_ms", "last_probed_at", "probe_failures", "request_failed", "group_ids",
		}).AddRow(
			"acct-1",
			"openai",
			"apikey",
			"active",
			true,
			`{"api_key":"sk-test","base_url":"https://api.example.com","models":["gpt-5.4-mini"]}`,
			0,
			"gpt-5.4-mini",
			"",
			false,
			nil,
			lastProbed,
			0,
			false,
			"speed,stable",
		))

	got, err := store.ProbeAccounts(context.Background())
	if err != nil {
		t.Fatalf("ProbeAccounts: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("accounts len = %d, want 1", len(got))
	}
	account := got[0]
	if account.ID != "acct-1" || account.APIKey != "sk-test" || account.ProbeModelOverride != "gpt-5.4-mini" {
		t.Fatalf("account = %+v", account)
	}
	if len(account.GroupIDs) != 2 || account.GroupIDs[0] != "speed" || account.GroupIDs[1] != "stable" {
		t.Fatalf("group ids = %+v, want speed/stable", account.GroupIDs)
	}
	if !account.LastProbedAt.Equal(lastProbed) {
		t.Fatalf("last probed = %s, want %s", account.LastProbedAt, lastProbed)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestProbeStoreProbeAccountsIncludesErrorAccountForRecovery(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewProbeStore(db, 15*time.Minute)

	mock.ExpectQuery(regexp.QuoteMeta("string_agg(DISTINCT ag.group_id::text")).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "platform", "type", "status", "schedulable", "credentials", "probe_interval_seconds", "probe_model", "probe_prompt", "probe_as_claude_code", "suspended_until_ms", "last_probed_at", "probe_failures", "request_failed", "group_ids",
		}).AddRow(
			"acct-error", "openai", "apikey", "error", false,
			`{"api_key":"sk-test","base_url":"https://api.example.com"}`,
			0, nil, "", false, nil, nil, 0, false, "stable",
		).AddRow(
			"acct-manual-off", "openai", "apikey", "active", false,
			`{"api_key":"sk-test","base_url":"https://api.example.com"}`,
			0, nil, "", false, nil, nil, 0, false, "stable",
		))

	got, err := store.ProbeAccounts(context.Background())
	if err != nil {
		t.Fatalf("ProbeAccounts: %v", err)
	}
	if len(got) != 1 || got[0].ID != "acct-error" {
		t.Fatalf("accounts = %+v, want recoverable error account", got)
	}
}

func TestProbeStoreResolvesPhysicalAttemptAndConfigWithoutSubscriptionBlock(t *testing.T) {
	matcher := sqlmock.QueryMatcherFunc(func(expected, actual string) error {
		if strings.Contains(actual, "subpilot_channel_subscriptions") || !strings.Contains(actual, "cfg.suspended_until_ms") {
			return fmt.Errorf("unexpected subscription filter or missing account suspension check")
		}
		if expected == "sweep" {
			for _, fragment := range []string{"COUNT(DISTINCT pr_failed.started_at)", "NULLIF(cfg.probe_interval_seconds, 0)", "MIN(gc.probe_interval_seconds)", "COALESCE(gc.enabled, true) = true"} {
				if !strings.Contains(actual, fragment) {
					return fmt.Errorf("missing sweep rule %s", fragment)
				}
			}
		}
		return nil
	})
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	store := NewProbeStore(db, time.Hour)
	columns := []string{"id", "platform", "type", "status", "schedulable", "credentials", "interval", "model", "prompt", "claude", "suspended", "last_probe"}
	suspended := time.Now().Add(time.Hour).UnixMilli()
	mock.ExpectQuery("sweep").WillReturnRows(sqlmock.NewRows(append(columns, "failures", "failed", "groups")).
		AddRow("1", "Gemini", "apikey", "active", true, `{"api_key":"test"}`, 60, nil, "", false, nil, nil, 1, false, "1,2,3,4").
		AddRow("2", "openai", "apikey", "active", true, `{"api_key":"test"}`, 0, nil, "", false, suspended, nil, 0, false, "1"))
	got, err := store.ProbeAccounts(context.Background())
	if err != nil || len(got) != 1 || got[0].RawPlatform != "gemini" || got[0].BaseURL != "" || got[0].ProbeInterval != time.Minute ||
		!got[0].RecoveryNeeded || got[0].ProbeFailureStreak != 1 || len(got[0].GroupIDs) != 4 {
		t.Fatalf("unexpected sweep result: %+v err=%v", got, err)
	}
	mock.ExpectQuery("group").WithArgs("1").WillReturnRows(sqlmock.NewRows(columns).
		AddRow("3", "grok", "apikey", "active", true, `{"api_key":"test"}`, 0, nil, "", false, nil, nil).
		AddRow("4", "openai", "apikey", "active", true, `{"api_key":"test"}`, 0, nil, "", false, suspended, nil))
	got, err = store.AccountsForGroup(context.Background(), "1")
	if err != nil || len(got) != 1 || got[0].BaseURL != "" || got[0].RawPlatform != "grok" {
		t.Fatalf("unexpected group result: %+v err=%v", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestProbeDefaultsAreScopedToCredentialOwner(t *testing.T) {
	for _, alias := range []string{"baseURL", "url", "endpoint"} {
		var account probe.Account
		setProbeCredentials(&account, "gemini", fmt.Sprintf(`{"base_url":" ", "%s":"https://custom.invalid", "api_key":"test"}`, alias))
		if !account.LegacyEndpoint || account.BaseURL != "https://custom.invalid" {
			t.Fatalf("legacy %q endpoint was ignored", alias)
		}
	}
	for _, tc := range []struct {
		platform, credentials, base string
	}{
		{"OpenAI", "{}", "https://api.openai.com"},
		{"claude", "{}", "https://api.anthropic.com"},
		{"anthropic", "{}", "https://api.anthropic.com"},
		{"unknown", "{}", ""},
		{"", "{}", ""},
		{"deepseek", "{}", ""},
		{"gemini", `{"base_url":"https://custom.invalid"}`, "https://custom.invalid"},
	} {
		var account probe.Account
		setProbeCredentials(&account, tc.platform, tc.credentials)
		if account.BaseURL != tc.base {
			t.Fatalf("%q got %q, want %q", tc.platform, account.BaseURL, tc.base)
		}
	}
	var account probe.Account
	setProbeCredentials(&account, "kimi", `{"api_protocol":"anthropic","base_url":"https://example.invalid"}`)
	if account.Platform != probe.PlatformAnthropic || account.RawPlatform != "kimi" || account.BaseURL != "https://example.invalid" {
		t.Fatalf("incorrect native provider protocol or credential owner: %+v", account)
	}
}

func TestProbeStoreRecordProbeResultWritesRunAndProbeEvent(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewProbeStore(db, 15*time.Minute)
	probedAt := time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO subpilot_probe_runs").
		WithArgs("acct-1", "group-a", "scheduled", "failure", 429, string(core.ErrRateLimited), int64(250), sqlmock.AnyArg(), probedAt, probedAt.Add(250*time.Millisecond)).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO subpilot_events").
		WithArgs(regexArg{pattern: regexp.MustCompile(`^probe-acct-1-`)}, "group-a", "acct-1", 429, string(core.ErrRateLimited), int64(250), sqlmock.AnyArg(), probedAt).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	err := store.RecordProbeResult(context.Background(), probe.Result{
		AccountID:    "acct-1",
		GroupID:      "group-a",
		Platform:     probe.PlatformOpenAI,
		Model:        "gpt-4.1-nano",
		Success:      false,
		StatusCode:   429,
		ErrorType:    core.ErrRateLimited,
		ErrorMessage: "rate limited",
		Latency:      250 * time.Millisecond,
		ProbedAt:     probedAt,
	})
	if err != nil {
		t.Fatalf("RecordProbeResult: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestObservationsOnlySuccessDoesNotReenableAccount(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewProbeStore(db, 15*time.Minute)
	store.ObservationsOnly()
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO subpilot_probe_runs").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO subpilot_events").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	err := store.RecordProbeResult(context.Background(), probe.Result{AccountID: "acct-error", GroupID: "g", Success: true, StatusCode: 200})
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestProbeStoreSuccessfulProbeRecoversErrorAccount(t *testing.T) {
	db, mock := newMockDB(t)
	store := NewProbeStore(db, 15*time.Minute)
	probedAt := time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)

	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO subpilot_probe_runs").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO subpilot_events").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("UPDATE accounts").
		WithArgs("acct-error").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	err := store.RecordProbeResult(context.Background(), probe.Result{
		AccountID: "acct-error",
		GroupID:   "group-a",
		Platform:  probe.PlatformOpenAI,
		Model:     "gpt-5.4-mini",
		Success:   true,
		Latency:   200 * time.Millisecond,
		ProbedAt:  probedAt,
	})
	if err != nil {
		t.Fatalf("RecordProbeResult: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

type regexArg struct {
	pattern *regexp.Regexp
}

func (a regexArg) Match(value driver.Value) bool {
	text, ok := value.(string)
	return ok && a.pattern.MatchString(text)
}
