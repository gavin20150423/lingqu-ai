package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestVideoDirectResultNeverFetchesVideo(t *testing.T) {
	repo := newVideoRepositoryStub()
	a := videoTestAccount(1, 7, "https://provider.example")
	job := &VideoJob{AccountID: 1, JobID: "vidjob_1", UserID: 3, APIKeyID: 5, Status: "completed", UpstreamResponse: []byte(`{"metadata":{"result_url":"https://cdn.example/movie.mp4?sig=short"}}`)}
	repo.jobs[job.JobID] = job
	svc := newVideoServiceForTest(repo, &videoAccountRepoStub{accounts: []Account{a}}, nil)
	owner := VideoOwner{UserID: 3, APIKeyID: 5}
	got, e := svc.DirectResult(context.Background(), owner, job.JobID)
	if e != nil || got != "https://cdn.example/movie.mp4?sig=short" {
		t.Fatal("expected provider result", e)
	}
	for _, bad := range []VideoOwner{{UserID: 2, APIKeyID: 5}, {UserID: 3, APIKeyID: 6}} {
		if _, e := svc.DirectResult(t.Context(), bad, job.JobID); !errors.Is(e, ErrVideoResourceNotFound) {
			t.Fatal("ownership not checked")
		}
	}
	job.UpstreamResponse = []byte(`{"url":"https://cdn.example/reference.png"}`)
	if _, e := svc.DirectResult(t.Context(), owner, job.JobID); !errors.Is(e, ErrVideoNoDirectResult) {
		t.Fatal("no output URL should fail closed")
	}
	expired := time.Now().Add(-25 * time.Hour)
	job.FinishedAt = &expired
	if _, e := svc.DirectResult(t.Context(), owner, job.JobID); !errors.Is(e, ErrVideoResultExpired) {
		t.Fatal("expired job must not return a URL", e)
	}
	job.Status = "pending"
	if _, e := svc.DirectResult(t.Context(), owner, job.JobID); !errors.Is(e, ErrVideoResourceNotFound) {
		t.Fatal("unfinished job")
	}
}

func TestVideoResultExpiry(t *testing.T) {
	completed := time.Date(2026, 1, 3, 8, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	deadline := completed.Add(24 * time.Hour)
	job := &VideoJob{Status: "completed", FinishedAt: &completed, UpdatedAt: deadline, CreatedAt: completed.Add(-time.Hour)}
	if !job.ResultExpiresAt().Equal(deadline) || job.ResultExpired(deadline.Add(-time.Nanosecond)) || !job.ResultExpired(deadline) {
		t.Fatal("expected a 24-hour window from completion")
	}
	job.FinishedAt = nil
	if job.ResultExpired(deadline) || !job.ResultExpired(deadline.Add(24*time.Hour)) {
		t.Fatal("legacy update time")
	}
	job.UpdatedAt = time.Time{}
	if !job.ResultExpired(deadline) {
		t.Fatal("legacy creation time")
	}
	job.Status = "running"
	if !job.ResultExpiresAt().IsZero() || (*VideoJob)(nil).ResultExpired(deadline) {
		t.Fatal("not a completed job")
	}
}

func TestVideoDirectResultRejectsSecrets(t *testing.T) {
	for _, v := range []string{"https://127.0.0.1/", "http://cdn.example/movie", "https://user:pw@cdn.example/movie", "https://cdn.example/?API_KEY=test", "https://c.example/media/u4/test?X-Amz-Signature=signed", "https://c.example/%6dedia/u4/test", "https://c.example/?q=credential", "https://c.example/?q=cre%64ential", "https://host.internal/test", "https://cdn.example/api/v1/media-library/abc/content"} {
		if out, err := browserResultURL(v, "credential"); out != "" || !errors.Is(err, ErrVideoNoDirectResult) {
			t.Fatal("non-public link accepted")
		}
	}
}
