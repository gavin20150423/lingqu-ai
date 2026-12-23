package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestChannelQualityBaseline(t *testing.T) {
	var history []QualitySample
	var accepted []int
	push := func(score int, want string) {
		s := QualitySample{Status: "failed"}
		if score >= 0 {
			s.Score = &score
		}
		history, accepted = recordQuality(history, accepted, s)
		require.Equal(t, want, history[0].Status)
	}
	push(90, "baseline")
	push(100, "baseline")
	require.Nil(t, qualityBaseline(accepted))
	push(80, "baseline")
	require.Equal(t, 90.0, *qualityBaseline(accepted))
	push(75, "watch")
	push(-1, "failed")
	push(70, "watch")
	for range 15 {
		push(55, "decline")
	}
	require.Equal(t, 90.0, *qualityBaseline(accepted))
	push(85, "normal")
	require.Equal(t, 87.5, *qualityBaseline(accepted))
	for range 20 {
		push(100, "normal")
	}
	require.Len(t, history, 12)
	require.Len(t, accepted, 7)
	require.Equal(t, 100.0, *qualityBaseline(accepted))
}

type qualityKeyStub struct{ key *APIKey }

func (k qualityKeyStub) GetByID(context.Context, int64) (*APIKey, error) { return k.key, nil }

func qualityFixture() (*QualityMonitor, qualityJob) {
	repo := &channelMonitorV2RepoStub{config: ChannelMonitorV2Config{Enabled: true, GroupIDs: []int64{3, 4},
		Platforms: []ChannelMonitorV2PlatformConfig{{Platform: "openai", Enabled: true, Models: []string{"visible"}}}}}
	svc := NewChannelMonitorV2Service(repo)
	svc.SetRuntimeReader(channelMonitorV2RuntimeStub{rt: ChannelMonitorRuntime{Enabled: true, Mode: ChannelMonitorModeV2}})
	group := &Group{ID: 3, Platform: "openai", Status: StatusActive}
	key := &APIKey{ID: 22, Key: "fixture", GroupID: &group.ID, Group: group, UserID: 5, Status: StatusActive, User: &User{ID: 5, Role: RoleAdmin, Status: StatusActive}}
	job := qualityJob{QualitySettings: QualitySettings{GroupID: 3, KeyID: 22, Model: "visible", Interval: 60, Published: true}, owner: 5, id: 8}
	return &QualityMonitor{monitor: svc, keys: qualityKeyStub{key}}, job
}

func TestChannelQualityAccess(t *testing.T) {
	q, job := qualityFixture()
	ctx := context.Background()
	in := job.QualitySettings
	in.Enabled = true
	selected := true
	in.Participate = &selected
	require.ErrorIs(t, q.Save(ctx, 5, 0, in), ErrQualityCost)
	require.ErrorIs(t, q.Queue(ctx, 5, 8, false), ErrQualityCost)
	in.Confirm = true
	in.Interval = 29
	require.ErrorIs(t, q.Save(ctx, 5, 0, in), ErrQualityInput)
	_, err := q.resolve(ctx, 6, in)
	require.ErrorIs(t, err, ErrQualityKey)
	in.GroupID = 4
	_, err = q.resolve(ctx, 5, in)
	require.ErrorIs(t, err, ErrQualityKey)
	in.GroupID = 3
	in.Model = "private"
	_, err = q.resolve(ctx, 5, in)
	require.ErrorIs(t, err, ErrQualityScope)
	in.Published = false
	_, err = q.resolve(ctx, 5, in)
	require.NoError(t, err)
	keys, ok := q.keys.(qualityKeyStub)
	require.True(t, ok)
	keys.key.User.Role = "user"
	_, err = q.resolve(ctx, 5, in)
	require.ErrorIs(t, err, ErrQualityKey)
	q.monitor.settings = nil
	_, err = q.resolve(ctx, 5, in)
	require.ErrorIs(t, err, ErrChannelMonitorDisabled)
}

func TestChannelQualityScopedReports(t *testing.T) {
	q, _ := qualityFixture()
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	q.db = db
	rows := sqlmock.NewRows(strings.Fields("id owner key grp name platform model interval enabled published next running history scores err participating judgeid judgemodel scale"))
	for _, row := range []struct {
		group int
		model string
	}{{3, "visible"}, {4, "visible"}, {3, "secret"}} {
		rows.AddRow(7, 5, 22, row.group, "channel", "openai", row.model, 60, true, true, nil, false,
			`[{"checked_at":"2021-01-01T00:00:00Z","score":95,"status":"normal","task":"pelican-svg-vision-v1","scale_id":"v1","checks":[{"label":"车轮","reason":"轮辐转动"}]}]`, `[95,90,100]`, "diagnostics", true, 19, "private", "v1")
	}
	m.ExpectQuery("SELECT p.id").WithArgs(true).WillReturnRows(rows)
	result, err := q.PublicReports(context.Background(), []int64{3})
	require.NoError(t, err)
	require.Len(t, result, 1)
	require.Equal(t, "visible", result[0].Model)
	require.Equal(t, "stale", result[0].Status)
	raw, _ := json.Marshal(result)
	require.Contains(t, string(raw), "轮辐转动")
	for _, private := range []string{"diagnostics", "judge_key_id", "judge_model", "api_key_id", "owner", "secret", "private"} {
		require.NotContains(t, string(raw), private)
	}
	empty, err := q.PublicReports(context.Background(), nil)
	require.NoError(t, err)
	require.Empty(t, empty)
	require.NoError(t, m.ExpectationsWereMet())
}

func TestChannelQualityProbe(t *testing.T) {
	q, job := qualityFixture()
	for _, tc := range []struct {
		code          int
		content, want string
	}{
		{503, "sensitive provider response", "failed"},
		{200, "<svg><script/></svg>", "invalid"},
		{200, `<svg viewBox="0 0 600 400"><circle cx="150" cy="300" r="70"/><circle cx="430" cy="300" r="70"/></svg>`, "unscored"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer fixture" || r.Method != "POST" {
				t.Error("missing auth or incorrect method")
			}
			var req struct {
				Model               string
				Stream              bool
				MaxTokens           json.RawMessage `json:"max_tokens"`
				MaxCompletionTokens json.RawMessage `json:"max_completion_tokens"`
				MaxOutputTokens     json.RawMessage `json:"max_output_tokens"`
				Messages            []struct{ Role, Content string }
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "visible" || req.Stream || req.MaxTokens != nil ||
				req.MaxCompletionTokens != nil || req.MaxOutputTokens != nil || len(req.Messages) != 1 ||
				req.Messages[0].Role != "user" || req.Messages[0].Content != "创建一个 SVG，绘制一只鹈鹕骑自行车的 2D 动画。使用 SVG 内嵌的 SMIL 或 CSS 动画，让车轮转动、双脚随踏板蹬动。只返回完整、可独立播放的 SVG，不使用 HTML、JavaScript 或外部资源。你不需要任何测试。" {
				t.Error("bad probe request")
			}
			w.WriteHeader(tc.code)
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": tc.content}}}})
		}))
		q.client = srv.Client()
		q.endpoint = srv.URL
		sample, msg := q.probe(context.Background(), job)
		srv.Close()
		require.NotContains(t, msg, tc.content)
		require.Equal(t, tc.want, sample.Status)
		if tc.want == "unscored" {
			require.Nil(t, sample.Score)
			require.Empty(t, sample.Checks)
			require.NotEmpty(t, sample.PreviewID)
			require.Contains(t, sample.preview, "<svg")
			payload, _ := json.Marshal(sample)
			require.NotContains(t, string(payload), "circle")
		} else {
			require.Nil(t, sample.Score)
			require.Empty(t, sample.PreviewID)
		}
	}
}

func TestChannelQualityClaimAndPersist(t *testing.T) {
	q, _ := qualityFixture()
	db, m, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	q.db = db
	// Deterministic no-network test. The key owner lost admin permissions.
	keys, ok := q.keys.(qualityKeyStub)
	require.True(t, ok)
	keys.key.User.Role = "user"
	m.ExpectQuery("WITH expired AS .*queued_at < now.*due AS .*WHERE participating AND .*FOR UPDATE SKIP LOCKED.*UPDATE channel_quality_plans").WillReturnRows(
		sqlmock.NewRows(strings.Fields("id owner group key model published generation history reference judgeid judgemodel judgegroup scale")).
			AddRow(8, 5, 3, 22, "visible", true, 7, "[]", "[95,90,100]", 0, "", 0, "v1"))
	m.ExpectExec("UPDATE channel_quality_plans SET lease_until=NULL").WithArgs(8, 7, sqlmock.AnyArg(), "[95,90,100]", ErrQualityKey.Error(), 22, 3, "visible", "{}").WillReturnResult(sqlmock.NewResult(0, 1))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	ran, err := q.runNext(ctx)
	require.NoError(t, err)
	require.True(t, ran)
	require.NoError(t, m.ExpectationsWereMet())
}
