package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const mappedVideoConfig = `{
 "version":1,"auth":{"type":"bearer"},
 "static_headers":{"X-DashScope-Async":"enable"},
 "static_models":[{"id":"video-upstream-v2","supports_start_frame":true,"requires_start_frame":true,"supports_audio":true,"resolutions":["720p"],"durations":[4,5]}],
 "endpoints":{"create":{"method":"POST","path":"/tasks"},"status":{"method":"GET","path":"/tasks/{job_id}"}},
 "request":{"fields":{"model":"model","start_frame_url":"input.images.0.url","resolution":"params.size","duration":"params.duration","audio":"params.audio","prompt":"input.prompt"},"require_fields":["start_frame_url"],"value_map":{"resolution":{"720p":"720P"}}},
 "create_response":{"fields":{"job_id":"result.id"},"defaults":{"status":"pending","amount":0}},
 "response":{"data_path":"output","fields":{"status":"state","result_url":"videos.0.url"},"status_map":{"RUNNING":"running","SUCCEEDED":"completed"}}
}`

func mappedVideoAccount(id int64) Account {
	a := videoTestAccount(id, 7, "https://upstream.example.test")
	a.Credentials[XiaoVideoProtocolCredentialKey] = XiaoVideoProtocolCustomJSON
	a.Credentials[XiaoVideoAdapterCredentialKey] = mappedVideoConfig
	return a
}

func TestRetiredVideoProvidersAreHistoryOnly(t *testing.T) {
	ctx := context.Background()
	owner := VideoOwner{UserID: 11, APIKeyID: 22, GroupID: videoInt64Ptr(7)}
	ctmoai := videoTestAccount(43, 7, "https://upstream.example.test")
	ctmoai.Credentials[XiaoVideoProtocolCredentialKey] = XiaoVideoProtocolCTMOAI
	native := historicalNativeVideoTestAccount(44, 7, "https://upstream.example.test")
	native.Credentials[XiaoVideoProtocolCredentialKey] = XiaoVideoProtocolNative
	implicit := historicalNativeVideoTestAccount(45, 7, "https://upstream.example.test")
	for _, tc := range []struct {
		account        Account
		path, response string
	}{
		{mappedVideoAccount(42), "/tasks/up-task-01", `{"output":{"state":"SUCCEEDED","videos":[{"url":"https://result.example.test/a.mp4"}]}}`},
		{ctmoai, "/v1/videos/up-task-01", `{"task_id":"up-task-01","status":"completed"}`},
		{native, "/v1/videos/jobs/up-task-01", `{"job_id":"up-task-01","status":"completed"}`},
		{implicit, "/v1/videos/jobs/up-task-01", `{"job_id":"up-task-01","status":"completed"}`},
	} {
		a := tc.account
		t.Run(a.XiaoVideoProtocol(), func(t *testing.T) {
			admin := &AccountTestService{}
			_, err := admin.FetchUpstreamSupportedModels(ctx, &a)
			require.Error(t, err)
			_, err = admin.FetchUpstreamModelCatalog(ctx, &a)
			require.Error(t, err)
			adapter, err := videoProviderAdapterForAccount(&a)
			require.NoError(t, err)
			for _, op := range []videoProviderOperation{videoOperationModels, videoOperationCapabilities, videoOperationUpload, videoOperationCreate} {
				_, ok := adapter.Endpoint(op, "")
				require.False(t, ok, string(op))
			}
			_, err = adapter.RewriteCreate(&a, nil, "", "", 0)
			require.ErrorIs(t, err, ErrVideoOptionUnsupported)

			repo := newVideoRepositoryStub()
			calls := 0
			svc := newVideoServiceForTest(repo, &videoAccountRepoStub{accounts: []Account{a}}, &videoHTTPUpstreamStub{do: func(req *http.Request, _ string, accountID int64, _ int) (*http.Response, error) {
				calls++
				require.Equal(t, a.ID, accountID)
				require.Equal(t, http.MethodGet, req.Method)
				require.Equal(t, tc.path, req.URL.Path)
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.response))}, nil
			}})
			require.False(t, svc.ActiveForGroup(ctx, owner.GroupID))
			require.True(t, svc.HistoricalVideoGroup(ctx, owner.GroupID))
			models, err := svc.ListModels(ctx, owner)
			require.Error(t, err)
			require.Empty(t, models)
			_, caps, err := svc.ListCapabilities(ctx, owner)
			require.Error(t, err)
			require.Empty(t, caps)
			_, err = svc.Create(ctx, owner, []byte(`{"model":"video-public","prompt":"waves","duration":4}`), "test-retired")
			require.Error(t, err)
			require.Empty(t, repo.jobs)
			require.Zero(t, calls)

			repo.jobs["vidjob_existing"] = &VideoJob{
				JobID: "vidjob_existing", UpstreamJobID: "up-task-01", AccountID: a.ID,
				UserID: owner.UserID, APIKeyID: owner.APIKeyID, Model: "video-public",
				Status: "pending", Amount: 3, Currency: "USD", SettlementStatus: "held",
			}
			result, err := svc.Get(ctx, owner, "vidjob_existing")
			require.NoError(t, err)
			require.Equal(t, "completed", result.Status)
			require.Equal(t, "captured", result.SettlementStatus)
			require.Equal(t, 1, calls)
			if adapter.Protocol() == XiaoVideoProtocolCustomJSON {
				url, ok := adapter.ResultURL(result.UpstreamResponse)
				require.True(t, ok)
				require.Equal(t, "https://result.example.test/a.mp4", url)
			}
		})
	}
}

func TestVideoUploadDoesNotUseRetiredAccountsOrCrossOwner(t *testing.T) {
	ctx := context.Background()
	repo := newVideoRepositoryStub()
	repo.media["vidmedia_anchor"] = &VideoMedia{AccountID: 45, APIKeyID: 22, ExpiresAt: time.Now().Add(time.Hour)}
	owner := VideoOwner{UserID: 11, APIKeyID: 22, GroupID: videoInt64Ptr(7)}
	accounts := &videoAccountRepoStub{accounts: []Account{mappedVideoAccount(41), videoTestAccount(42, 7, "https://one.example.test"), historicalNativeVideoTestAccount(45, 7, "https://two.example.test")}}
	svc := newVideoServiceForTest(repo, accounts, nil)
	_, _, err := svc.selectVideoAccountForUpload(ctx, owner, "video-public", "")
	require.ErrorIs(t, err, ErrVideoUploadUnsupported)
	_, _, err = svc.selectVideoAccountForUpload(ctx, owner, "video-public", "vidmedia_anchor")
	require.ErrorIs(t, err, ErrVideoMediaAccountMismatch)
	owner.APIKeyID = 23
	_, _, err = svc.selectVideoAccountForUpload(ctx, owner, "video-public", "vidmedia_anchor")
	require.ErrorIs(t, err, ErrVideoResourceNotFound)
}

func TestVideoAdapterSkipsIncompatibleChannelBeforeReservation(t *testing.T) {
	repo := newVideoRepositoryStub()
	owner := VideoOwner{UserID: 11, APIKeyID: 22, GroupID: videoInt64Ptr(7)}
	accounts := &videoAccountRepoStub{accounts: []Account{mappedVideoAccount(1), historicalNativeVideoTestAccount(3, 7, "https://retired.example.test"), videoTestAccount(2, 7, "https://two.example.test")}}
	calls := 0
	svc := newVideoServiceForTest(repo, accounts, &videoHTTPUpstreamStub{do: func(req *http.Request, _ string, accountID int64, _ int) (*http.Response, error) {
		calls++
		require.Equal(t, int64(2), accountID)
		return &http.Response{StatusCode: 202, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"id":"up-id","status":"queued","amount":"1"}`))}, nil
	}})
	job, err := svc.Create(context.Background(), owner, []byte(`{"model":"video-public","prompt":"waves","duration":4}`), "second-works")
	require.NoError(t, err)
	require.Equal(t, int64(2), job.AccountID)
	require.Equal(t, 1, calls)
	require.Len(t, repo.jobs, 1)
}
