package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type videoHistoryRepoStub struct {
	service.VideoRepository
	userID int64
	filter service.VideoHistoryFilter
	page   service.VideoHistoryPage
	err    error
}

func (repo *videoHistoryRepoStub) ListVideoHistory(_ context.Context, id int64, f service.VideoHistoryFilter) (service.VideoHistoryPage, error) {
	repo.userID, repo.filter = id, f
	return repo.page, repo.err
}

type videoHistoryAccountsStub struct {
	service.AccountRepository
	lookups [][]int64
}

func (a *videoHistoryAccountsStub) GetByIDs(_ context.Context, ids []int64) ([]*service.Account, error) {
	a.lookups = append(a.lookups, ids)
	account := func(id int64, protocol string) *service.Account {
		return &service.Account{
			ID: id, Platform: service.PlatformXiaoAPI, Type: service.AccountTypeAPIKey,
			Credentials: map[string]any{
				"api_key": "private", "base_url": "https://example.test",
				service.XiaoVideoProtocolCredentialKey: protocol,
			},
		}
	}
	return []*service.Account{account(1, service.XiaoVideoProtocolOpenAISora), account(2, service.XiaoVideoProtocolNative)}, nil
}

func videoHistoryRequest(h *VideoWorkbenchHandler, userID int64, query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/video/history?"+query, nil)
	if userID > 0 {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: userID})
	}
	h.History(c)
	return rec
}

func TestVideoHistoryWorkbenchDefaultsAndValidation(t *testing.T) {
	repo := &videoHistoryRepoStub{}
	h := NewVideoWorkbenchHandler(service.NewXiaoVideoService(repo, nil, nil, nil, nil, nil, nil), nil)
	require.Equal(t, 401, videoHistoryRequest(h, 0, "user_id=7").Code)
	for _, query := range []string{
		"page=-1", "page=0", "page_size=101", "page_size=0", "status=other",
		"key_id=0", "key_id=-1", "key_id=bad", "q=%00", "q=" + strings.Repeat("a", 257),
	} {
		require.Equal(t, 400, videoHistoryRequest(h, 7, query).Code, query)
	}
	require.Zero(t, repo.userID)
	resp := videoHistoryRequest(h, 7, "user_id=123")
	require.Equal(t, 200, resp.Code)
	require.Equal(t, "private, no-store", resp.Header().Get("Cache-Control"))
	require.Equal(t, int64(7), repo.userID)
	require.Equal(t, service.VideoHistoryFilter{Page: 1, PageSize: 24, Status: "all"}, repo.filter)
	require.JSONEq(t, `{"data":[],"counts":{"all":0,"active":0,"completed":0,"failed":0,"canceled":0},"page":1,"page_size":24}`, resp.Body.String())
	repo.err = errors.New("private database message")
	resp = videoHistoryRequest(h, 7, "")
	require.Equal(t, 500, resp.Code)
	require.NotContains(t, resp.Body.String(), "private")
}

func TestVideoHistoryWorkbenchExpiry(t *testing.T) {
	finished := time.Now().UTC().Add(-25 * time.Hour)
	job := &service.VideoJob{JobID: "old", Status: "completed", FinishedAt: &finished}
	item := publicWorkbenchVideoJob(job)
	require.Equal(t, finished.Add(24*time.Hour).Format(time.RFC3339Nano), item["result_expires_at"])
	require.NotContains(t, item, "content_url")
	finished = time.Now().UTC()
	require.Contains(t, publicWorkbenchVideoJob(job), "content_url")
	job.Status = "running"
	require.NotContains(t, publicWorkbenchVideoJob(job), "result_expires_at")
}

func TestVideoHistoryWorkbenchActionsAndPrivacy(t *testing.T) {
	var repo videoHistoryRepoStub
	accounts := &videoHistoryAccountsStub{}
	h := NewVideoWorkbenchHandler(service.NewXiaoVideoService(&repo, accounts, nil, nil, nil, nil, nil), nil)
	item := func(id int64, status string, accessible bool) service.VideoHistoryItem {
		return service.VideoHistoryItem{
			Accessible: accessible,
			Job: service.VideoJob{
				UserID: 7, APIKeyID: 44, AccountID: id, Status: status, JobID: "job-" + status,
				UpstreamJobID: "private-id", UpstreamResponse: []byte(`{"error":{"message":"private details"}}`),
			},
		}
	}
	repo.page.Items = []service.VideoHistoryItem{
		item(1, "pending", true), item(2, "running", true), item(2, "settling", true),
		item(2, "failed", false), item(2, "running", false),
	}
	resp := videoHistoryRequest(h, 7, "user_id=2&key_id=44&status=all&q=Job&page=2&page_size=5")
	require.Equal(t, 200, resp.Code)
	require.Equal(t, int64(7), repo.userID)
	require.Equal(t, service.VideoHistoryFilter{Page: 2, PageSize: 5, Status: "all", Search: "Job", APIKeyID: 44}, repo.filter)
	require.Equal(t, [][]int64{{1, 2}}, accounts.lookups)
	body := resp.Body.String()
	require.NotContains(t, body, "private")
	require.NotContains(t, body, "account_id")
	require.NotContains(t, body, "user_id")
	require.Equal(t, 5, strings.Count(body, `"key_id":44`))
	require.Equal(t, 2, strings.Count(body, `"accessible":false`))
	require.Equal(t, 1, strings.Count(body, `"cancelable":true`))
	require.True(t, repo.page.Items[1].Cancelable)
}
