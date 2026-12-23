package mediastore

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestTOSBrowserGET(t *testing.T) {
	cfg := TOSConfig{Bucket: "test-private", Region: "cn-beijing", AccessKeyID: "unit-test-key", SecretAccessKey: "unit-test-secret", Internal: true}
	b, err := json.Marshal(cfg)
	if err != nil || strings.Contains(string(b), "unit-test") {
		t.Fatal("configuration exposed credentials")
	}
	for _, c := range []TOSConfig{
		{Bucket: "bad.host", Region: cfg.Region, AccessKeyID: cfg.AccessKeyID, SecretAccessKey: cfg.SecretAccessKey},
		{Bucket: cfg.Bucket, Region: "cn-beijing.attacker.invalid", AccessKeyID: cfg.AccessKeyID, SecretAccessKey: cfg.SecretAccessKey},
		{Bucket: cfg.Bucket, Region: cfg.Region, AccessKeyID: "bad\x00id", SecretAccessKey: cfg.SecretAccessKey},
		{Bucket: cfg.Bucket, Region: cfg.Region, AccessKeyID: cfg.AccessKeyID},
	} {
		if _, e := NewTOS(c); e == nil {
			t.Fatal("invalid TOS config accepted")
		}
	}
	s, err := NewTOS(cfg)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	etag := `"001122334455-2"`
	testTOSClient(t, s).Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "HEAD" || r.URL.Host != "test-private.tos-s3-cn-beijing.ivolces.com" ||
			r.URL.Path != "/media/"+testKey || !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			t.Error("browser signing should issue only an authenticated internal metadata request")
		}
		out := mockResponse(r, 200, "abcde")
		out.Header.Set("ETag", etag)
		return out, nil
	})
	ctx := t.Context()
	for _, ttl := range []time.Duration{0, 500 * time.Millisecond, 1500 * time.Millisecond, 301 * time.Second} {
		if _, e := BrowserGET(ctx, s, testKey, 5, ttl); e == nil {
			t.Error("invalid TTL accepted")
		}
	}
	if _, e := BrowserGET(ctx, s, "../"+testKey, 5, time.Minute); e == nil || calls != 0 {
		t.Fatal("bad input reached storage")
	}
	ticket, err := BrowserGET(ctx, s, testKey, 5, 5*time.Minute)
	if err != nil || calls != 1 || ticket.IfMatch != etag {
		t.Fatalf("expected ticket with If-Match, calls=%d err=%v", calls, err)
	}
	link, err := url.Parse(ticket.URL)
	if err != nil || link.Host != "test-private.tos-s3-cn-beijing.volces.com" || link.Scheme != "https" ||
		link.Path != "/media/"+testKey || strings.Contains(ticket.URL, "unit-test-secret") ||
		link.Query().Get("X-Amz-SignedHeaders") != "host;if-match" || link.Query().Get("X-Amz-Expires") != "300" {
		t.Fatal("invalid signed browser link")
	}
	if got, err := BrowserGET(ctx, s, testKey, 4, time.Minute); err == nil || got != (BrowserTicket{}) {
		t.Fatal("wrong file size accepted")
	}
	for _, bad := range []string{"", "*", `W/"etag"`, `"x","y"`, "malformed\r\n"} {
		etag = bad
		if got, e := BrowserGET(ctx, s, testKey, 5, time.Minute); e == nil || got != (BrowserTicket{}) {
			t.Fatal("invalid ETag produced a ticket")
		}
	}
}

func TestTOSProbe(t *testing.T) {
	const origin = "https://studio.example"
	for _, tc := range []struct {
		mode, want string
	}{
		{"ok", ""}, {"notListed", ""}, {"public", "匿名访问"}, {"unbound", "缺少 If-Match"},
		{"redirect", "匿名访问"}, {"wildcard", "跨域预检"}, {"headers", "跨域预检"},
		{"reflect", "未授权站点"}, {"negativeWildcard", "未授权站点"}, {"negativeNoCORS", ""},
		{"cors", "签名直连"}, {"mismatch", "内容不一致"}, {"deleted", "未能确认"},
		{"deleteError", "清理失败"}, {"cancel", "签名直连"}, {"failedPut", "写入失败"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			var data, path string
			var deleted, verified, signedRead, negativeChecked bool
			s := mockedTOS(t, func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "test-private.tos-s3-cn-beijing.volces.com" || r.URL.Scheme != "https" ||
					!strings.HasPrefix(r.URL.Path, "/media/u9223372036854775807/") || (path != "" && r.URL.Path != path) {
					t.Fatal("unexpected target")
				}
				switch r.Method {
				case "PUT":
					if tc.mode == "failedPut" {
						return mockResponse(r, 403, "sensitive"), nil
					}
					path = r.URL.Path
					b, err := io.ReadAll(r.Body)
					_ = r.Body.Close()
					if err != nil || len(b) < 10 || len(b) > 1024 || r.Header.Get("If-None-Match") != "*" {
						t.Fatal("expected small conditional upload")
					}
					data = string(b)
					return mockResponse(r, 200, ""), nil
				case "HEAD":
					if deleted {
						verified = true
						if tc.mode == "notListed" {
							return mockResponse(r, 403, ""), nil
						}
						if tc.mode != "deleted" {
							return mockResponse(r, 404, ""), nil
						}
					}
					out := mockResponse(r, 200, data)
					out.Header.Set("ETag", `"example-etag"`)
					return out, nil
				case "DELETE":
					if r.Context().Err() != nil || path == "" {
						t.Error("cleanup must use an independent timeout after PUT")
					}
					deleted = true
					if tc.mode == "deleteError" {
						return mockResponse(r, 403, "sensitive"), nil
					}
					return mockResponse(r, 204, ""), nil
				}
				site := r.Header.Get("Origin")
				if r.Referer() != site+"/" || r.Header.Get("Authorization") != "" {
					t.Error("browser probe did not match direct access")
				}
				if site != origin {
					if r.Method != "OPTIONS" || !strings.HasSuffix(site, ".invalid") {
						t.Fatal("unexpected probe origin")
					}
					negativeChecked = true
					res := mockResponse(r, 200, "")
					switch tc.mode {
					case "reflect":
						res.Header.Set("Access-Control-Allow-Origin", site)
					case "negativeWildcard":
						res.Header.Set("Access-Control-Allow-Origin", "*")
					case "negativeNoCORS":
					default:
						return mockResponse(r, 403, ""), nil
					}
					return res, nil
				}
				if r.Method == "OPTIONS" {
					if r.Header.Get("Access-Control-Request-Headers") != "if-match" || r.Header.Get("Access-Control-Request-Method") != "GET" {
						t.Fatal("unexpected preflight")
					}
					res := mockResponse(r, 204, "")
					res.Header.Set("Access-Control-Allow-Origin", origin)
					res.Header.Set("Access-Control-Allow-Methods", "GET, HEAD")
					res.Header.Set("Access-Control-Allow-Headers", "range, IF-match")
					if tc.mode == "wildcard" {
						res.Header.Set("Access-Control-Allow-Origin", "*")
					}
					if tc.mode == "headers" {
						res.Header.Del("Access-Control-Allow-Headers")
					}
					return res, nil
				}
				if r.Method != "GET" {
					t.Fatal("unexpected method")
				}
				if tc.mode == "redirect" {
					out := mockResponse(r, 302, "")
					out.Header.Set("Location", "https://attacker.invalid/")
					return out, nil
				}
				if r.Header.Get("If-Match") == "" {
					if tc.mode == "public" || (tc.mode == "unbound" && r.URL.RawQuery != "") {
						return mockResponse(r, 200, data), nil
					}
					return mockResponse(r, 403, "sensitive"), nil
				}
				if r.Header.Get("If-Match") != `"example-etag"` || r.URL.Query().Get("X-Amz-SignedHeaders") != "host;if-match" {
					t.Fatal("missing signed header")
				}
				signedRead = true
				if tc.mode == "cancel" {
					stop()
					return nil, errors.New("sensitive")
				}
				if tc.mode == "mismatch" {
					data += "bad"
				}
				res := mockResponse(r, 200, data)
				if tc.mode != "cors" {
					res.Header.Set("Access-Control-Allow-Origin", origin)
				}
				return res, nil
			})
			err := ProbeTOS(ctx, s, origin)
			if tc.want == "" {
				if err != nil || !signedRead || !negativeChecked {
					t.Fatalf("probe expected to succeed, got %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "sensitive") {
				t.Fatal("expected sanitized failure")
			}
			if tc.mode != "failedPut" && (!deleted || (!verified && tc.mode != "deleteError")) {
				t.Fatal("probe did not clean up")
			}
		})
	}
}

func TestTOSProbeOrigin(t *testing.T) {
	for _, origin := range []string{"", "*", "https://user@example.test", "https://example.test/path", "http://example.test", "https://example.test?key=foo"} {
		if validProbeOrigin(origin) {
			t.Errorf("invalid origin %q", origin)
		}
	}
	for _, origin := range []string{"https://example.test", "http://127.0.0.1:5188", "http://localhost:5188"} {
		if !validProbeOrigin(origin) {
			t.Errorf("rejected origin %q", origin)
		}
	}
}
