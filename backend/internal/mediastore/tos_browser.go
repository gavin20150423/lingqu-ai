package mediastore

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// BrowserTicket is short-lived. Neither field should be logged or persisted.
// The caller must present IfMatch verbatim. A URL pasted into a third-party
// web page or a browser address bar will be missing that signed request header.
type BrowserTicket struct {
	URL     string `json:"url"`
	IfMatch string `json:"if_match"`
}

var tosETag = regexp.MustCompile(`^"[A-Za-z0-9._+-]{1,128}"$`)

func (s *tosStore) head(ctx context.Context, key string) (*s3.HeadObjectOutput, error) {
	return s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: &s.bucket, Key: aws.String(tosPrefix + key),
	})
}

// BrowserGET reads metadata only. The caller must authorize the owner and
// commit quota before returning the ticket to the browser.
func BrowserGET(ctx context.Context, s Store, key string, size int64, ttl time.Duration) (BrowserTicket, error) {
	if err := ctx.Err(); err != nil {
		return BrowserTicket{}, err
	}
	if !keyPattern.MatchString(key) {
		return BrowserTicket{}, ErrInvalidKey
	}
	store, ok := s.(*tosStore)
	if !ok || store == nil || size <= 0 || ttl < time.Second || ttl > 5*time.Minute || ttl%time.Second != 0 {
		return BrowserTicket{}, ErrStorage
	}
	out, err := store.head(ctx, key)
	if err != nil {
		return BrowserTicket{}, tosError(ctx, err)
	}
	match := aws.ToString(out.ETag)
	if aws.ToInt64(out.ContentLength) != size || !tosETag.MatchString(match) {
		return BrowserTicket{}, ErrStorage
	}
	link, err := store.presign(ctx, key, ttl, match)
	if err != nil {
		return BrowserTicket{}, err
	}
	return BrowserTicket{URL: link, IfMatch: match}, nil
}

func validProbeOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || origin != u.Scheme+"://"+u.Host ||
		strings.ContainsAny(origin, "*\r\n\t ") {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))
}

// ProbeTOS uses only its own random object. Every error is safe to display in
// the admin panel. Never include SDK errors or HTTP response bodies here.
func ProbeTOS(ctx context.Context, s Store, origin string) (result error) {
	store, ok := s.(*tosStore)
	if !ok || store == nil {
		return errors.New("请先填写有效的 TOS 配置")
	}
	if !validProbeOrigin(origin) {
		return errors.New("请输入站点的 HTTPS 来源，包含协议和域名，不含路径")
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return errors.New("无法准备测试文件")
	}
	key := "u9223372036854775807/" + hex.EncodeToString(id[:])
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		return errors.New("无法准备测试文件")
	}
	size := int64(data.Len())
	if err := store.Put(ctx, key, bytes.NewReader(data.Bytes()), size, "image/png"); err != nil {
		return errors.New("测试文件写入失败，请检查桶名、地域、密钥、写入权限和网络")
	}
	defer func() {
		// A canceled dashboard request must not strand the test object.
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer stop()
		if err := store.Delete(cleanup, key); err != nil {
			result = errors.New("测试文件清理失败，请检查删除权限和网络，确认桶内无残留")
			return
		}
		_, err := store.head(cleanup, key)
		var status interface{ HTTPStatusCode() int }
		// Without ListBucket a missing key may receive 403 instead of 404.
		if !errors.As(err, &status) || (status.HTTPStatusCode() != 404 && status.HTTPStatusCode() != 403) {
			result = errors.New("未能确认测试文件已删除，请检查存储桶和删除权限")
		}
	}()

	ticket, err := BrowserGET(ctx, s, key, size, time.Minute)
	if err != nil {
		return errors.New("读取测试文件元数据或签名失败，请检查读取权限、地域和网络")
	}
	client, ok := store.client.Options().HTTPClient.(*http.Client)
	if !ok {
		return errors.New("无法初始化直连测试")
	}
	// Use the same redirect-disabled transport as the SDK. Only construct
	// requests from the just-validated ticket. The origin never selects a URL.
	do := func(method, site string, signed, match bool) (*http.Response, error) {
		r, err := http.NewRequestWithContext(ctx, method, ticket.URL, nil)
		if err != nil {
			return nil, err
		}
		if !signed {
			r.URL.RawQuery = ""
		}
		r.Header.Set("Origin", site)
		r.Header.Set("Referer", site+"/")
		if method == http.MethodOptions {
			r.Header.Set("Access-Control-Request-Method", "GET")
			r.Header.Set("Access-Control-Request-Headers", "if-match")
		}
		if match {
			r.Header.Set("If-Match", ticket.IfMatch)
		}
		return client.Do(r)
	}
	for _, signed := range []bool{false, true} {
		res, err := do(http.MethodGet, origin, signed, false)
		if err != nil {
			return errors.New("无法验证私有读取限制，请检查公网访问和桶策略")
		}
		_ = res.Body.Close()
		if res.StatusCode != 403 && res.StatusCode != 401 && res.StatusCode != 400 {
			if signed {
				return errors.New("未能拒绝缺少 If-Match 的请求，请检查签名校验和桶策略")
			}
			return errors.New("匿名访问未被明确拒绝，请关闭公共读并检查桶策略")
		}
	}
	pre, err := do(http.MethodOptions, origin, true, false)
	if err != nil {
		return errors.New("跨域预检请求失败，请检查公网访问")
	}
	_ = pre.Body.Close()
	if pre.StatusCode/100 != 2 || !exactOrigin(pre.Header, origin) ||
		!headerIncludes(pre.Header, "Access-Control-Allow-Methods", "GET") ||
		!headerIncludes(pre.Header, "Access-Control-Allow-Headers", "If-Match") {
		return errors.New("跨域预检未通过，请在桶的 CORS 规则中指定站点来源、GET 方法和 If-Match 请求头")
	}
	// A broad CORS rule may echo any supplied Origin instead of returning "*".
	// The .invalid name is a header value only. We never connect to it.
	foreign := "https://" + hex.EncodeToString(id[:]) + ".invalid"
	negative, err := do(http.MethodOptions, foreign, true, false)
	if err != nil {
		return errors.New("未能验证跨域来源限制，请检查公网访问")
	}
	_ = negative.Body.Close()
	if negative.StatusCode/100 == 2 {
		if exactOrigin(negative.Header, foreign) || headerIncludes(negative.Header, "Access-Control-Allow-Origin", "*") {
			return errors.New("跨域规则允许未授权站点，请移除通配来源并仅允许指定站点")
		}
	} else if negative.StatusCode != 400 && negative.StatusCode != 401 && negative.StatusCode != 403 {
		return errors.New("无法确认跨域来源限制，请检查存储桶的 CORS 规则")
	}
	res, err := do(http.MethodGet, origin, true, true)
	if err != nil {
		return errors.New("签名直连请求失败，请检查公网访问")
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != 200 || !exactOrigin(res.Header, origin) {
		return errors.New("签名直连读取未通过，请检查读取权限、跨域来源和防盗链设置")
	}
	got, err := io.ReadAll(io.LimitReader(res.Body, size+1))
	if err != nil || !bytes.Equal(got, data.Bytes()) {
		return errors.New("测试文件内容不一致，请检查桶配置")
	}
	return nil
}

func exactOrigin(h http.Header, origin string) bool {
	origins := h.Values("Access-Control-Allow-Origin")
	return len(origins) == 1 && origins[0] == origin
}

func headerIncludes(h http.Header, name, value string) bool {
	for _, line := range h.Values(name) {
		for v := range strings.SplitSeq(line, ",") {
			if strings.EqualFold(strings.TrimSpace(v), value) {
				return true
			}
		}
	}
	return false
}
