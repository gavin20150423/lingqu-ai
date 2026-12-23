package service

import (
	"context"
	"net/url"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var ErrVideoNoDirectResult = infraerrors.New(422, "VIDEO_NO_DIRECT_RESULT", "暂时无法直接播放，请先保存到素材库")

var ErrVideoResultExpired = infraerrors.New(410, "VIDEO_RESULT_EXPIRED", "成片已超过 24 小时保存期。已保存的副本可在素材库中查看。")

// ResultExpiresAt applies to workbench originals only. A library copy is a
// separate, owner-managed object and is not subject to this deadline.
func (j *VideoJob) ResultExpiresAt() time.Time {
	if j == nil || j.Status != "completed" {
		return time.Time{}
	}
	completed := j.UpdatedAt
	if j.FinishedAt != nil && !j.FinishedAt.IsZero() {
		completed = *j.FinishedAt
	}
	if completed.IsZero() {
		completed = j.CreatedAt
	}
	if completed.IsZero() {
		return time.Time{}
	}
	return completed.UTC().Add(24 * time.Hour)
}

func (j *VideoJob) ResultExpired(now time.Time) bool {
	until := j.ResultExpiresAt()
	return !until.IsZero() && !now.Before(until)
}

// DirectResult returns only the provider's output for an authenticated owner.
// It never starts an upstream download, signs a private asset or returns job JSON.
func (s *XiaoVideoService) DirectResult(ctx context.Context, owner VideoOwner, id string) (string, error) {
	job, err := s.repo.GetJobForOwner(ctx, id, owner.APIKeyID)
	if err != nil || job == nil || job.UserID != owner.UserID || job.APIKeyID != owner.APIKeyID || job.JobID != id || job.Status != "completed" {
		return "", ErrVideoResourceNotFound
	}
	if job.ResultExpired(time.Now()) {
		return "", ErrVideoResultExpired
	}
	account, err := s.accountByID(ctx, job.AccountID)
	if err != nil {
		return "", ErrVideoNoDirectResult
	}
	adapter, err := videoProviderAdapterForAccount(account)
	if err != nil {
		return "", ErrVideoNoDirectResult
	}
	result, ok := adapter.ResultURL(job.UpstreamResponse)
	if !ok {
		return "", ErrVideoNoDirectResult
	}
	return browserResultURL(result, account.GetCredential("api_key"))
}

// The provider may issue expiring, signed output links. Its account credential,
// user-supplied inputs, private library namespace and internal hosts are never
// valid workbench results.
func browserResultURL(value, secret string) (string, error) {
	u, err := url.Parse(value)
	if err != nil || len(value) > 16384 || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Fragment != "" || strings.Contains(value, "\\") {
		return "", ErrVideoNoDirectResult
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" || !strings.Contains(host, ".") || strings.ContainsAny(host, "%:") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.Trim(host, "0123456789.") == "" {
		return "", ErrVideoNoDirectResult
	}

	decoded, err := url.QueryUnescape(value)
	if err != nil || strings.Contains(strings.ToLower(decoded), "/media/u") || strings.Contains(strings.ToLower(decoded), "/api/v1/media-library") || secret != "" && (strings.Contains(value, secret) || strings.Contains(decoded, secret)) {
		return "", ErrVideoNoDirectResult
	}
	params, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", ErrVideoNoDirectResult
	}
	for k := range params {
		switch strings.ToLower(k) {
		case "api_key", "apikey", "api-key", "x-api-key", "authorization", "access_token", "bearer", "password", "secret", "secret_access_key":
			return "", ErrVideoNoDirectResult
		}
	}
	return value, nil
}
