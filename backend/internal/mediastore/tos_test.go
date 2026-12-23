package mediastore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPrivateGET(t *testing.T) {
	ctx := t.Context()
	if link, err := PrivateGET(ctx, local(t), testKey, time.Minute); err == nil || link != "" {
		t.Error("local object signed")
	}
	tosSetup(t)
	t.Setenv("MEDIA_TOS_ENDPOINT", "https://tos-s3-cn-beijing.ivolces.com")
	s, err := NewFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	for _, ttl := range []time.Duration{-time.Second, 0, time.Millisecond, 16 * time.Minute} {
		if link, err := PrivateGET(ctx, s, testKey, ttl); err == nil || link != "" {
			t.Errorf("accepted ttl %v", ttl)
		}
	}
	if link, err := PrivateGET(ctx, s, "../"+testKey, time.Minute); err != ErrInvalidKey || link != "" {
		t.Error("invalid key signed")
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if link, err := PrivateGET(stopped, s, testKey, time.Minute); err != context.Canceled || link != "" {
		t.Error("cancelled request signed")
	}
	link, err := PrivateGET(ctx, s, testKey, 4*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Host != "test-private.tos-s3-cn-beijing.volces.com" || u.Path != "/media/"+testKey || strings.Contains(link, "unit-test-secret") {
		t.Fatal("unexpected model provider URL")
	}
	q := u.Query()
	if q.Get("X-Amz-Expires") != "240" || q.Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" || q.Get("X-Amz-SignedHeaders") != "host" || !strings.HasSuffix(q.Get("X-Amz-Credential"), "/cn-beijing/s3/aws4_request") || len(q.Get("X-Amz-Signature")) != 64 {
		t.Fatal("invalid signature metadata")
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func tosSetup(t *testing.T) {
	t.Helper()
	for _, name := range []string{"MEDIA_TOS_ACCESS_KEY_ID", "MEDIA_TOS_SECRET_ACCESS_KEY", "MEDIA_TOS_SESSION_TOKEN"} {
		t.Setenv(name+"_FILE", "")
		t.Setenv(name, "")
	}
	t.Setenv("MEDIA_STORAGE", "tos")
	t.Setenv("MEDIA_TOS_REGION", "cn-beijing")
	t.Setenv("MEDIA_TOS_BUCKET", "test-private")
	t.Setenv("MEDIA_TOS_ENDPOINT", "")
	t.Setenv("MEDIA_TOS_ACCESS_KEY_ID", "unit-test-key")
	t.Setenv("MEDIA_TOS_SECRET_ACCESS_KEY", "unit-test-secret")
}

func TestTOSConfig(t *testing.T) {
	tosSetup(t)
	for name, value := range map[string]string{
		"MEDIA_STORAGE":                "other",
		"MEDIA_TOS_BUCKET":             "a/b",
		"MEDIA_TOS_ENDPOINT":           "https://tos-s3-cn-beijing.volces.com.other",
		"MEDIA_TOS_REGION":             "cn-beijing:443",
		"MEDIA_TOS_ACCESS_KEY_ID":      "",
		"MEDIA_TOS_SECRET_ACCESS_KEY":  "",
		"MEDIA_TOS_ACCESS_KEY_ID_FILE": "nonexistent",
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, value)
			if _, err := NewFromEnv(); err == nil {
				t.Error("unexpectedly accepted invalid configuration")
			}
		})
	}
	sk := filepath.Join(t.TempDir(), "test-credential")
	if err := os.WriteFile(sk, []byte("placeholder\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MEDIA_TOS_SECRET_ACCESS_KEY", "")
	t.Setenv("MEDIA_TOS_SECRET_ACCESS_KEY_FILE", sk)
	t.Setenv("MEDIA_TOS_ENDPOINT", "https://tos-s3-cn-beijing.ivolces.com/")
	if s, err := NewFromEnv(); err != nil || s.Backend() != "tos" {
		t.Fatalf("private endpoint and mounted secret: %v", err)
	}
}

func testTOSClient(t *testing.T, s Store) *http.Client {
	t.Helper()
	store, ok := s.(*tosStore)
	if !ok || store == nil || store.client == nil {
		t.Fatal("expected TOS store")
	}
	client, ok := store.client.Options().HTTPClient.(*http.Client)
	if !ok || client == nil {
		t.Fatal("expected configurable TOS HTTP client")
	}
	return client
}

func mockedTOS(t *testing.T, f transportFunc) Store {
	t.Helper()
	tosSetup(t)
	s, err := NewFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	testTOSClient(t, s).Transport = f
	return s
}

func mockResponse(r *http.Request, status int, data string) *http.Response {
	hdr := make(http.Header)
	hdr.Set("Content-Length", strconv.Itoa(len(data)))
	return &http.Response{StatusCode: status, Status: fmt.Sprintf("%d %s", status, http.StatusText(status)), Header: hdr, Request: r, ContentLength: int64(len(data)), Body: io.NopCloser(strings.NewReader(data))}
}

func TestTOSSignedRequests(t *testing.T) {
	calls := 0
	s := mockedTOS(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "test-private.tos-s3-cn-beijing.volces.com" || r.URL.Scheme != "https" || r.URL.Path != "/media/"+testKey {
			t.Error("incorrect S3 virtual-host addressing")
		}
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 ") || !strings.Contains(auth, "/cn-beijing/s3/aws4_request") || strings.Contains(strings.ToLower(r.URL.RawQuery), "x-amz") {
			t.Error("expected server-side SigV4 header")
		}
		switch r.Method {
		case "PUT":
			b, err := io.ReadAll(r.Body)
			_ = r.Body.Close()
			if err != nil || string(b) != "abcde" || r.ContentLength != 5 || r.Header.Get("Content-Type") != "video/mp4" || r.Header.Get("If-None-Match") != "*" || r.Header.Get("Cache-Control") != "private, no-store" || r.Header.Get("X-Amz-Acl") != "" {
				t.Errorf("unexpected private PUT, size=%d", r.ContentLength)
			}
			return mockResponse(r, 200, ""), nil
		case "GET":
			switch r.Header.Get("Range") {
			case "":
				return mockResponse(r, 200, "abcde"), nil
			case "bytes=1-3", "bytes=2-":
				data, cr := "bcd", "bytes 1-3/5"
				if r.Header.Get("Range") == "bytes=2-" {
					data, cr = "cde", "bytes 2-4/5"
				}
				out := mockResponse(r, 206, data)
				out.Header.Set("Content-Range", cr)
				return out, nil
			}
		case "DELETE":
			return mockResponse(r, 204, ""), nil
		}
		t.Error("unexpected operation")
		return mockResponse(r, 400, ""), nil
	})
	ctx := t.Context()
	for _, src := range []io.Reader{strings.NewReader("abcde"), io.LimitReader(strings.NewReader("abcde"), 5)} {
		if err := s.Put(ctx, testKey, src, 5, "video/mp4"); err != nil {
			t.Fatal(err)
		}
	}
	readObject(t, s, 0, -1, "abcde")
	readObject(t, s, 1, 3, "bcd")
	readObject(t, s, 2, -1, "cde")
	if err := s.Delete(ctx, testKey); err != nil {
		t.Error(err)
	}
	if calls != 6 {
		t.Errorf("got %d calls", calls)
	}
}

func TestTOSChecksRangeAndErrors(t *testing.T) {
	status := 200
	s := mockedTOS(t, func(r *http.Request) (*http.Response, error) {
		if status == 200 {
			return mockResponse(r, status, "abc"), nil
		}
		return mockResponse(r, status, "<Error><Code>AccessDenied</Code><Message>private diagnostic</Message></Error>"), nil
	})
	ctx := t.Context()
	if _, err := s.Open(ctx, testKey, 1, 3); !errors.Is(err, ErrInvalidRange) {
		t.Errorf("ignored range: %v", err)
	}
	status = 403
	if _, err := s.Open(ctx, testKey, 1, 3); err != ErrStorage {
		t.Error("SDK error was not sanitized")
	}
	status = 404
	if err := s.Delete(ctx, testKey); err != nil {
		t.Errorf("repeated delete: %v", err)
	}
	if _, err := s.Open(ctx, testKey, 0, -1); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing object: %v", err)
	}
}
