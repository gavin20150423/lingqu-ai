package mediastore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go/logging"
)

var (
	bucketPattern = regexp.MustCompile("^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$")
	regionPattern = regexp.MustCompile("^[a-z]{2}-[a-z0-9]+(-[a-z0-9]+)*$")
)

const tosPrefix = "media/"

// TOSConfig is server-side only. Public and private endpoints are derived
// from the region and cannot be supplied by the administrator.
type TOSConfig struct {
	Bucket, Region               string
	AccessKeyID, SecretAccessKey string `json:"-"`
	Internal                     bool
}

type tosStore struct {
	client *s3.Client
	bucket string
}

func (*tosStore) Backend() string { return "tos" }

// PrivateGET signs an authorized TOS object for immediate transfer to a trusted
// model provider. Never log, persist or expose the resulting bearer URL to a
// user. A provider outside the VPC needs the same region's public S3 endpoint,
// even when the application uses a private endpoint for its own transfers.
func PrivateGET(ctx context.Context, s Store, key string, ttl time.Duration) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !keyPattern.MatchString(key) {
		return "", ErrInvalidKey
	}
	store, ok := s.(*tosStore)
	if !ok || store == nil || ttl < time.Second || ttl > 15*time.Minute {
		return "", ErrStorage
	}
	return store.presign(ctx, key, ttl, "")
}

// The browser ticket and the separate provider URL must both address exactly
// the requested object at TOS's public endpoint, even with a private client.
func (s *tosStore) presign(ctx context.Context, key string, ttl time.Duration, match string) (string, error) {
	signer := s3.NewPresignClient(s.client, s3.WithPresignClientFromClientOptions(func(o *s3.Options) {
		o.BaseEndpoint = aws.String("https://tos-s3-" + o.Region + ".volces.com")
	}))
	in := &s3.GetObjectInput{Bucket: &s.bucket, Key: aws.String(tosPrefix + key)}
	headers := "host"
	if match != "" {
		in.IfMatch = &match
		headers += ";if-match"
	}
	req, err := signer.PresignGetObject(ctx, in, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", tosError(ctx, err)
	}
	u, err := url.Parse(req.URL)
	host := s.bucket + ".tos-s3-" + s.client.Options().Region + ".volces.com"
	if err != nil || req.Method != http.MethodGet || u.Scheme != "https" || u.User != nil || u.Host != host ||
		u.EscapedPath() != "/"+tosPrefix+key || u.Fragment != "" {
		return "", ErrStorage
	}
	q := u.Query()
	if q.Get("X-Amz-Algorithm") != "AWS4-HMAC-SHA256" || len(q.Get("X-Amz-Signature")) != 64 ||
		q.Get("X-Amz-Expires") != strconv.Itoa(int(ttl/time.Second)) || q.Get("X-Amz-SignedHeaders") != headers ||
		req.SignedHeader.Get("Host") != host || req.SignedHeader.Get("If-Match") != match {
		return "", ErrStorage
	}
	return req.URL, nil
}

func secret(name string, required bool) (string, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if p := strings.TrimSpace(os.Getenv(name + "_FILE")); p != "" {
		if value != "" {
			return "", fmt.Errorf("set only one of %s and %s_FILE", name, name)
		}
		f, err := os.Open(p) //nolint:gosec // G703: fixed MEDIA_TOS_*_FILE deployment variables only. Mounted secrets can be symlinks.
		if err != nil {
			return "", fmt.Errorf("cannot open %s_FILE", name)
		}
		defer func() { _ = f.Close() }()
		b, err := io.ReadAll(io.LimitReader(f, 16385))
		if err != nil || len(b) > 16384 {
			return "", fmt.Errorf("cannot read %s_FILE", name)
		}
		value = strings.TrimSpace(string(b))
	}
	if (required && value == "") || strings.ContainsAny(value, "\r\n\t ") {
		return "", fmt.Errorf("invalid or missing %s", name)
	}
	return value, nil
}

func newTOSFromEnv() (Store, error) {
	bucket := strings.TrimSpace(os.Getenv("MEDIA_TOS_BUCKET"))
	region := strings.TrimSpace(os.Getenv("MEDIA_TOS_REGION"))
	if !bucketPattern.MatchString(bucket) || !regionPattern.MatchString(region) || len(region) > 48 {
		return nil, errors.New("invalid MEDIA_TOS_BUCKET or MEDIA_TOS_REGION")
	}
	// Restrict custom endpoints to the documented S3 host for this region.
	// Do not follow a proxy redirect or consult credentials from an instance profile.
	endpoint := strings.TrimSuffix(strings.TrimSpace(os.Getenv("MEDIA_TOS_ENDPOINT")), "/")
	base := "https://tos-s3-" + region
	if endpoint == "" {
		endpoint = base + ".volces.com"
	}
	if endpoint != base+".volces.com" && endpoint != base+".ivolces.com" {
		return nil, errors.New("invalid MEDIA_TOS_ENDPOINT for selected region")
	}
	id, err := secret("MEDIA_TOS_ACCESS_KEY_ID", true)
	if err != nil {
		return nil, err
	}
	sk, err := secret("MEDIA_TOS_SECRET_ACCESS_KEY", true)
	if err != nil {
		return nil, err
	}
	token, err := secret("MEDIA_TOS_SESSION_TOKEN", false)
	if err != nil {
		return nil, err
	}
	return newTOS(TOSConfig{Bucket: bucket, Region: region, AccessKeyID: id, SecretAccessKey: sk, Internal: endpoint == base+".ivolces.com"}, token)
}

func NewTOS(cfg TOSConfig) (Store, error) {
	return newTOS(cfg, "")
}

func newTOS(cfg TOSConfig, token string) (Store, error) {
	if !bucketPattern.MatchString(cfg.Bucket) || !regionPattern.MatchString(cfg.Region) || len(cfg.Region) > 48 {
		return nil, errors.New("请检查存储桶名称和地域 ID")
	}
	if !validTOSCredential(cfg.AccessKeyID) || !validTOSCredential(cfg.SecretAccessKey) ||
		(token != "" && !validTOSCredential(token)) {
		return nil, errors.New("请检查访问密钥，不能含空格、换行或不可见字符")
	}
	endpoint := "https://tos-s3-" + cfg.Region + ".volces.com"
	if cfg.Internal {
		endpoint = "https://tos-s3-" + cfg.Region + ".ivolces.com"
	}
	transport := &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		DialContext:       (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2: true, MaxIdleConns: 16, MaxIdleConnsPerHost: 8,
		IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 10 * time.Second,
		ExpectContinueTimeout: time.Second, DisableCompression: true,
		ResponseHeaderTimeout: 90 * time.Second,
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &tosStore{client: s3.New(s3.Options{
		BaseEndpoint: aws.String(endpoint), Region: cfg.Region, UsePathStyle: false,
		Credentials: credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, token),
		HTTPClient:  client, Logger: logging.Nop{}, RetryMaxAttempts: 2,
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}), bucket: cfg.Bucket}, nil
}

func validTOSCredential(v string) bool {
	if len(v) == 0 || len(v) > 16384 {
		return false
	}
	for i := range v {
		if v[i] < '!' || v[i] > '~' {
			return false
		}
	}
	return true
}

// Do not propagate SDK errors, credentials, paths, URLs or request headers to
// the HTTP layer. 404 on deletion is equivalent to an already removed object.
func tosError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var status interface{ HTTPStatusCode() int }
	if errors.As(err, &status) {
		switch status.HTTPStatusCode() {
		case 404:
			return os.ErrNotExist
		case 412:
			return os.ErrExist
		case 416:
			return ErrInvalidRange
		}
	}
	return ErrStorage
}

// Keep seekable uploads seekable for signing and safe SDK retries. Only
// non-seekable streams need private staging, bounded by the reserved size.
func (s *tosStore) Put(ctx context.Context, key string, src io.Reader, size int64, typ string) error {
	if err := checkPut(key, src, size, typ); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r, ok := src.(io.ReadSeeker)
	if !ok {
		f, err := os.CreateTemp("", "media-upload-*")
		if err != nil {
			return ErrStorage
		}
		defer func() {
			_ = f.Close()
			if err := os.Remove(f.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
				slog.Warn("private media staging file cleanup failed")
			}
		}()
		if err = copyExact(ctx, f, src, size); err != nil {
			return err
		}
		r = f
	}
	end, err := r.Seek(0, io.SeekEnd)
	if err != nil || end != size {
		return ErrInvalidMedia
	}
	if _, err = r.Seek(0, io.SeekStart); err != nil {
		return ErrInvalidMedia
	}
	_, err = s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: &s.bucket, Key: aws.String(tosPrefix + key), Body: r, ContentType: &typ,
		ContentLength: &size, IfNoneMatch: aws.String("*"), CacheControl: aws.String("private, no-store"),
	})
	return tosError(ctx, err)
}

func (s *tosStore) Open(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error) {
	if !keyPattern.MatchString(key) {
		return nil, ErrInvalidKey
	}
	if err := checkRange(offset, length); err != nil {
		return nil, err
	}
	input := &s3.GetObjectInput{Bucket: &s.bucket, Key: aws.String(tosPrefix + key)}
	if length > 0 {
		input.Range = aws.String(fmt.Sprintf("bytes=%d-%d", offset, offset+length-1))
	} else if offset > 0 {
		input.Range = aws.String(fmt.Sprintf("bytes=%d-", offset))
	}
	out, err := s.client.GetObject(ctx, input)
	if err != nil {
		return nil, tosError(ctx, err)
	}
	n := aws.ToInt64(out.ContentLength)
	valid := n > 0 && (length < 0 || length == n) && checkRange(offset, n) == nil
	if valid && input.Range != nil {
		prefix := fmt.Sprintf("bytes %d-%d/", offset, offset+n-1)
		total, ok := strings.CutPrefix(aws.ToString(out.ContentRange), prefix)
		size, e := strconv.ParseInt(total, 10, 64)
		valid = ok && e == nil && size >= offset+n && (length > 0 || size == offset+n)
	}
	if !valid {
		_ = out.Body.Close()
		return nil, ErrInvalidRange
	}
	return body(ctx, out.Body, out.Body, n), nil
}

func (s *tosStore) Delete(ctx context.Context, key string) error {
	if !keyPattern.MatchString(key) {
		return ErrInvalidKey
	}
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.bucket, Key: aws.String(tosPrefix + key)})
	err = tosError(ctx, err)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
