package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/medialibrary"
	"github.com/Wei-Shaw/sub2api/internal/mediastore"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// Only this whitelist is stored in the policy JSON. Secrets are always passed
// separately, never included in the response, and never persisted as form JSON.
type storagePolicy struct {
	Enabled       bool     `json:"enabled"`
	Bucket        string   `json:"bucket"`
	Region        string   `json:"region"`
	Internal      bool     `json:"internal"`
	Origins       []string `json:"origins"`
	TTL           int      `json:"ttl_seconds"`
	UserPerMinute int      `json:"user_per_minute"`
	IPPerMinute   int      `json:"ip_per_minute"`
	UserDailyGB   int64    `json:"user_daily_gb"`
}

type storageStatus struct {
	storagePolicy
	Revision       int64  `json:"revision"`
	Source         string `json:"source"`
	HasCredentials bool   `json:"has_credentials"`
	EnvCredentials bool   `json:"env_credentials"`
	Ready          bool   `json:"ready"`
	Locked         bool   `json:"locked"`
	LocalCount     int64  `json:"local_count"`
	TOSCount       int64  `json:"tos_count"`
	Issued         int64  `json:"issued_today"`
	Blocked        int64  `json:"blocked_today"`
}

type storageInput struct {
	storagePolicy
	Revision int64  `json:"revision"`
	Key      string `json:"access_key_id"`
	Secret   string `json:"secret_access_key"`
}

type storageCredentials struct {
	Scope, Bucket, Region, ID, Secret string
}

type storageDestination struct {
	status     storageStatus
	tos, write mediastore.Store
}

func (s storageDestination) backend() string {
	if s.write != nil {
		return s.write.Backend()
	}
	return ""
}

func (s storageDestination) referencesAllowed() bool {
	return s.tos != nil && (s.status.Enabled || s.status.Source == "environment")
}

type storageManager struct {
	env, local mediastore.Store
	defaults   storagePolicy
	encryptor  service.SecretEncryptor
	trustProxy bool
	mu         sync.Mutex
	cached     *storageDestination
	probe      func(context.Context, mediastore.Store, string) error
	sign       func(context.Context, mediastore.Store, string, int64, time.Duration) (mediastore.BrowserTicket, error)
}

func (m *storageManager) init(cfg *config.Config, encryptor service.SecretEncryptor, primary, local mediastore.Store) {
	m.env, m.local = primary, local
	m.probe, m.sign = mediastore.ProbeTOS, mediastore.BrowserGET
	m.defaults = storagePolicy{Region: "cn-beijing", Origins: []string{}, TTL: 120, UserPerMinute: 12, IPPerMinute: 60, UserDailyGB: 20}
	if cfg != nil {
		m.trustProxy = cfg.Server.TrustedProxiesConfigured && len(cfg.Server.TrustedProxies) > 0
		if cfg.Totp.EncryptionKeyConfigured {
			m.encryptor = encryptor
		}
	}
	if primary != nil && primary.Backend() == "tos" {
		m.defaults.Bucket = strings.TrimSpace(os.Getenv("MEDIA_TOS_BUCKET"))
		m.defaults.Region = strings.TrimSpace(os.Getenv("MEDIA_TOS_REGION"))
		m.defaults.Internal = strings.HasSuffix(strings.TrimSuffix(strings.TrimSpace(os.Getenv("MEDIA_TOS_ENDPOINT")), "/"), ".ivolces.com")
	}
}

var mediaSiteHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func mediaSite(s string) string {
	s = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), "/")
	u, err := url.Parse(s)
	if err != nil || len(s) > 300 || u.User != nil || u.Hostname() == "" || s != u.Scheme+"://"+u.Host || strings.HasSuffix(u.Host, ":") {
		return ""
	}
	host := u.Hostname()
	localHTTP := u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1" || host == "::1")
	if u.Scheme != "https" && !localHTTP {
		return ""
	}
	if host != "::1" {
		for part := range strings.SplitSeq(host, ".") {
			if !mediaSiteHost.MatchString(part) {
				return ""
			}
		}
	}
	if p := u.Port(); p != "" {
		n, e := strconv.Atoi(p)
		if e != nil || n <= 0 || n > 65535 || p != strconv.Itoa(n) || (n == 443 && u.Scheme == "https") || (n == 80 && u.Scheme == "http") {
			return ""
		}
	}
	return s
}

func (p *storagePolicy) normalize() bool {
	p.Bucket = strings.TrimSpace(p.Bucket)
	p.Region = strings.TrimSpace(p.Region)
	if len(p.Origins) == 0 || len(p.Origins) > 6 || p.TTL < 30 || p.TTL > 300 || p.UserPerMinute < 1 || p.UserPerMinute > 120 ||
		p.IPPerMinute < 1 || p.IPPerMinute > 1000 || p.UserDailyGB < 1 || p.UserDailyGB > 10000 {
		return false
	}
	for i, raw := range p.Origins {
		v := mediaSite(raw)
		if v == "" || slices.Contains(p.Origins[:i], v) {
			return false
		}
		p.Origins[i] = v
	}
	return true
}

func (m *storageManager) resolve(p storagePolicy, encrypted string) (mediastore.Store, error) {
	if encrypted == "" {
		if m.env == nil || m.env.Backend() != "tos" || m.defaults.Bucket != p.Bucket || m.defaults.Region != p.Region || m.defaults.Internal != p.Internal {
			return nil, mediastore.ErrStorage
		}
		return m.env, nil
	}
	if m.encryptor == nil {
		return nil, mediastore.ErrStorage
	}
	plain, err := m.encryptor.Decrypt(encrypted)
	var v storageCredentials
	if err != nil || json.Unmarshal([]byte(plain), &v) != nil || v.Scope != "media-tos-v1" || v.Bucket != p.Bucket || v.Region != p.Region {
		return nil, mediastore.ErrStorage
	}
	return mediastore.NewTOS(mediastore.TOSConfig{Bucket: p.Bucket, Region: p.Region, Internal: p.Internal, AccessKeyID: v.ID, SecretAccessKey: v.Secret})
}

func (h *MediaLibraryHandler) storageRecord(ctx context.Context) (storageStatus, string, error) {
	m := &h.storage
	var raw []byte
	var encrypted string
	out := storageStatus{Ready: m.encryptor != nil}
	err := h.db.DB.QueryRowContext(ctx, `SELECT revision,policy,credentials_ciphertext,locked FROM media_storage_settings WHERE singleton`).
		Scan(&out.Revision, &raw, &encrypted, &out.Locked)
	if err != nil {
		return out, "", err
	}
	if out.Revision == 0 {
		out.Source = "environment"
		out.storagePolicy = m.defaults
	} else {
		out.Source = "admin"
		if json.Unmarshal(raw, &out.storagePolicy) != nil || !out.normalize() {
			return out, "", mediastore.ErrStorage
		}
	}
	out.EnvCredentials = encrypted == "" && m.env != nil && m.env.Backend() == "tos" && m.defaults.Bucket == out.Bucket && m.defaults.Region == out.Region
	out.HasCredentials = out.EnvCredentials || encrypted != ""
	return out, encrypted, nil
}

// Read a single row on each operation to observe changes across replicas.
// Reuse the SDK and its transport while the active revision stays the same.
func (h *MediaLibraryHandler) mediaDestination(ctx context.Context, forWrite bool) (storageDestination, error) {
	st, cipher, err := h.storageRecord(ctx)
	if err != nil {
		return storageDestination{}, err
	}
	m := &h.storage
	m.mu.Lock()
	defer m.mu.Unlock()
	var s storageDestination
	if m.cached != nil && m.cached.status.Revision == st.Revision {
		s = *m.cached
	} else {
		s.status = st
		switch {
		case st.Revision == 0:
			s.write = m.env
			if st.EnvCredentials {
				s.tos = m.env
			}
		case !st.Enabled:
			s.write = m.local
			s.tos, _ = m.resolve(st.storagePolicy, cipher)
		default:
			s.tos, err = m.resolve(st.storagePolicy, cipher)
			if err != nil {
				return storageDestination{}, mediastore.ErrStorage
			}
			s.write = s.tos
		}
		if m.cached == nil || m.cached.status.Revision < st.Revision {
			copy := s
			m.cached = &copy
		}
	}
	// Pin before PUT, including an in-flight first upload. A stale admin form
	// may rotate credentials, but cannot redirect existing object keys.
	if forWrite && !st.Locked && s.write != nil && s.write.Backend() == "tos" {
		var ok bool
		err = h.db.DB.QueryRowContext(ctx, `UPDATE media_storage_settings SET locked=TRUE WHERE singleton AND revision=$1 RETURNING locked`, st.Revision).Scan(&ok)
		if err != nil || !ok {
			return storageDestination{}, mediastore.ErrStorage
		}
	}
	return s, nil
}

func (h *MediaLibraryHandler) usageResult(c *gin.Context, u medialibrary.Usage, err error) {
	if err == nil {
		s, _ := h.mediaDestination(c.Request.Context(), false)
		u.Backend = s.backend()
	}
	mediaResult(c, u, err)
}

func (h *MediaLibraryHandler) StorageSettings(c *gin.Context) {
	ctx := c.Request.Context()
	st, _, err := h.storageRecord(ctx)
	if err == nil {
		err = h.db.DB.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE backend='local'),count(*) FILTER(WHERE backend='tos') FROM media_assets`).Scan(&st.LocalCount, &st.TOSCount)
	}
	if err == nil {
		st.Issued, st.Blocked, err = h.db.DirectStats(ctx)
	}
	mediaResult(c, st, err)
}

func (h *MediaLibraryHandler) TestStorage(c *gin.Context) { h.configureStorage(c, true) }
func (h *MediaLibraryHandler) SaveStorage(c *gin.Context) { h.configureStorage(c, false) }

func (h *MediaLibraryHandler) configureStorage(c *gin.Context, test bool) {
	c.Header("Cache-Control", "private, no-store")
	var in storageInput
	if !mediaBind(c, &in) {
		return
	}
	if !in.normalize() || len(in.Key) > 512 || len(in.Secret) > 4096 {
		response.Error(c, 400, "请检查站点来源、凭据和访问保护参数")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 95*time.Second)
	defer cancel()
	old, cipher, err := h.storageRecord(ctx)
	if err != nil {
		mediaError(c, err)
		return
	}
	if !old.Ready {
		response.Error(c, 409, "请先为服务端设置固定加密密钥")
		return
	}
	if old.Revision != in.Revision {
		response.Error(c, 409, "配置已被修改，请刷新后重新设置")
		return
	}
	same := in.Bucket == old.Bucket && in.Region == old.Region
	if old.Locked && !same {
		response.Error(c, 409, "素材已绑定此桶和地域，不能直接更换存储位置")
		return
	}
	replace := in.Key != "" || in.Secret != ""
	if replace {
		if in.Key == "" || in.Secret == "" {
			response.Error(c, 400, "请同时填写两项访问凭据")
			return
		}
		plain, _ := json.Marshal(storageCredentials{"media-tos-v1", in.Bucket, in.Region, in.Key, in.Secret})
		cipher, err = h.storage.encryptor.Encrypt(string(plain))
		if err != nil || cipher == "" {
			mediaError(c, mediastore.ErrStorage)
			return
		}
	} else if !same || !old.HasCredentials || old.EnvCredentials && in.Internal != old.Internal {
		response.Error(c, 400, "请填写完整访问凭据，环境配置更换端点时需重新填写")
		return
	}
	store, err := h.storage.resolve(in.storagePolicy, cipher)
	if err != nil {
		response.Error(c, 400, "无法使用该配置，请检查桶名称、地域和访问凭据")
		return
	}
	if test || in.Enabled || old.Locked && (replace || in.Internal != old.Internal) {
		for i, origin := range in.Origins {
			if err = h.storage.probe(ctx, store, origin); err != nil {
				response.Error(c, 400, "站点 "+strconv.Itoa(i+1)+" 检测失败，"+err.Error())
				return
			}
		}
	}
	if test {
		mediaResult(c, gin.H{"ok": true}, nil)
		return
	}
	raw, err := json.Marshal(in.storagePolicy)
	if err != nil {
		mediaError(c, err)
		return
	}
	var revision int64
	err = h.db.DB.QueryRowContext(ctx, `UPDATE media_storage_settings SET policy=$1::jsonb,credentials_ciphertext=$2,revision=revision+1,updated_at=now()
WHERE singleton AND revision=$3 AND (NOT locked OR $4) RETURNING revision`, string(raw), cipher, in.Revision, same).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		response.Error(c, 409, "配置或素材绑定已变化，请刷新后重新设置")
		return
	}
	if err != nil {
		mediaError(c, err)
		return
	}
	h.StorageSettings(c)
}
