package handler

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	lib "github.com/Wei-Shaw/sub2api/internal/medialibrary"
	"github.com/Wei-Shaw/sub2api/internal/mediastore"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type MediaLibraryHandler struct {
	db             *lib.Library
	primary, local mediastore.Store
	storage        storageManager
	work           *VideoWorkbenchHandler
	cache          *service.BillingCacheService
}

func NewMediaLibraryHandler(db *sql.DB, work *VideoWorkbenchHandler, cache *service.BillingCacheService, cfg *config.Config, encryptor service.SecretEncryptor) *MediaLibraryHandler {
	limit := int64(256 << 20)
	if cfg != nil {
		maxBody := cfg.Server.MaxRequestBodySize
		if maxBody <= 0 {
			maxBody = cfg.Gateway.MaxBodySize
		}
		if maxBody > 0 {
			limit = min(limit, maxBody)
		}
	}
	h := &MediaLibraryHandler{db: &lib.Library{DB: db, MaxUpload: max(int64(0), limit-(1<<20))}, work: work, cache: cache}
	var err error
	h.primary, err = mediastore.NewFromEnv()
	if err != nil {
		slog.Error("media library storage unavailable, uploads disabled")
	} else {
		h.db.Backend = h.primary.Backend()
	}
	if h.db.Backend == "local" {
		h.local = h.primary
	} else {
		h.local, _ = mediastore.NewLocalFromEnv()
	}
	h.storage.init(cfg, encryptor, h.primary, h.local)
	if work != nil {
		work.library = h
	}
	return h
}

func (h *MediaLibraryHandler) videoReference(ctx context.Context, uid int64, id, kind string) (string, error) {
	a, e := h.db.Get(ctx, uid, id)
	if e != nil || a.Kind != kind {
		return "", service.ErrVideoResourceNotFound
	}
	if a.Backend != "tos" {
		return "", service.ErrVideoPrivateReference
	}
	s, err := h.mediaDestination(ctx, false)
	if err != nil || !s.referencesAllowed() {
		return "", service.ErrVideoPrivateReference
	}
	url, err := mediastore.PrivateGET(ctx, s.tos, lib.Key(uid, a.ID), 10*time.Minute)
	if err != nil {
		return "", service.ErrVideoPrivateReference
	}
	return url, nil
}

func mediaError(c *gin.Context, err error) {
	code, msg := http.StatusServiceUnavailable, "素材服务暂不可用，请稍后重试"
	switch {
	case errors.Is(err, lib.ErrInput):
		code, msg = 400, lib.ErrInput.Error()
	case errors.Is(err, mediastore.ErrInvalidMedia):
		code, msg = 400, "文件损坏或格式不支持"
	case errors.Is(err, sql.ErrNoRows):
		code, msg = 404, "未找到素材或用户"
	case errors.Is(err, lib.ErrAccess), errors.Is(err, lib.ErrBusy), errors.Is(err, lib.ErrConsent), errors.Is(err, lib.ErrCapacity):
		code, msg = 409, err.Error()
	case errors.Is(err, lib.ErrDirectLimit):
		code, msg = http.StatusTooManyRequests, "已触发素材访问保护，请稍后重试或联系管理员。"
	case errors.Is(err, lib.ErrTraffic), errors.Is(err, lib.ErrCap):
		code, msg = 402, err.Error()
	default:
		slog.Error("private media operation failed", "route", c.FullPath(), "type", fmt.Sprintf("%T", err))
	}
	response.Error(c, code, msg)
}

func mediaResult(c *gin.Context, v any, err error) {
	if err != nil {
		mediaError(c, err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	response.Success(c, v)
}

func mediaUser(c *gin.Context) int64 {
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	return subject.UserID
}
func mediaBind(c *gin.Context, v any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	if c.ShouldBindJSON(v) != nil {
		mediaError(c, lib.ErrInput)
		return false
	}
	return true
}
func (h *MediaLibraryHandler) Plans(c *gin.Context) {
	p, err := h.db.Plans(c.Request.Context())
	mediaResult(c, p, err)
}
func (h *MediaLibraryHandler) SavePlans(c *gin.Context) {
	var req struct {
		Plans []lib.Plan `json:"plans"`
	}
	if !mediaBind(c, &req) {
		return
	}
	if err := h.db.SavePlans(c.Request.Context(), req.Plans); err != nil {
		mediaError(c, err)
		return
	}
	h.Plans(c)
}
func (h *MediaLibraryHandler) User(c *gin.Context) { h.member(c, "") }
func (h *MediaLibraryHandler) Assign(c *gin.Context) {
	var req struct {
		Tier string `json:"tier"`
	}
	if !mediaBind(c, &req) {
		return
	}
	if req.Tier == "" {
		mediaError(c, lib.ErrInput)
		return
	}
	h.member(c, req.Tier)
}
func (h *MediaLibraryHandler) member(c *gin.Context, tier string) {
	uid, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || uid <= 0 {
		mediaError(c, lib.ErrInput)
		return
	}
	u, err := h.db.Settings(c.Request.Context(), uid, tier, nil)
	h.usageResult(c, u, err)
}
func (h *MediaLibraryHandler) Overage(c *gin.Context) {
	var req lib.Consent
	if !mediaBind(c, &req) {
		return
	}
	u, err := h.db.Settings(c.Request.Context(), mediaUser(c), "", &req)
	h.usageResult(c, u, err)
}
func (h *MediaLibraryHandler) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "36"))
	p, err := h.db.List(c.Request.Context(), mediaUser(c), lib.Query{Page: page, Size: size, Text: c.Query("q"), Folder: c.Query("folder"), Kind: c.Query("kind"), Favorite: c.Query("favorite") == "1"})
	if err == nil {
		s, e := h.mediaDestination(c.Request.Context(), false)
		p.Usage.Backend = s.backend()
		for i := range p.Items {
			p.Items[i].VideoReferenceReady = p.Items[i].Backend == "tos" && e == nil && s.referencesAllowed()
		}
	}
	mediaResult(c, p, err)
}
func (h *MediaLibraryHandler) asset(c *gin.Context, a lib.Asset, err error) {
	if a.Backend == "tos" && err == nil {
		s, e := h.mediaDestination(c.Request.Context(), false)
		a.VideoReferenceReady = e == nil && s.referencesAllowed()
	}
	mediaResult(c, a, err)
}

func (h *MediaLibraryHandler) Get(c *gin.Context) {
	a, err := h.db.Get(c.Request.Context(), mediaUser(c), c.Param("id"))
	h.asset(c, a, err)
}
func (h *MediaLibraryHandler) Edit(c *gin.Context) {
	var ch lib.Changes
	if !mediaBind(c, &ch) {
		return
	}
	a, err := h.db.Edit(c.Request.Context(), mediaUser(c), c.Param("id"), ch)
	h.asset(c, a, err)
}
func (h *MediaLibraryHandler) Delete(c *gin.Context) {
	uid := mediaUser(c)
	a, err := h.db.Get(c.Request.Context(), uid, c.Param("id"))
	if err == nil {
		store := h.local
		if a.Backend == "tos" {
			s, e := h.mediaDestination(c.Request.Context(), false)
			if e != nil {
				mediaError(c, e)
				return
			}
			store = s.tos
		}
		err = h.db.Delete(c.Request.Context(), uid, a.ID, store)
	}
	mediaResult(c, gin.H{"deleted": err == nil}, err)
}

func readPoster(src io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(src, 131073))
	if err != nil || len(raw) > 131072 {
		return nil, lib.ErrInput
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width > 640 || cfg.Height > 640 {
		return nil, lib.ErrInput
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, lib.ErrInput
	}
	// Strip EXIF, trailing data and untrusted metadata before storing the poster.
	var clean bytes.Buffer
	if jpeg.Encode(&clean, img, &jpeg.Options{Quality: 75}) != nil || clean.Len() > 131072 {
		return nil, lib.ErrInput
	}
	return clean.Bytes(), nil
}
func (h *MediaLibraryHandler) SetThumbnail(c *gin.Context) {
	b, err := readPoster(c.Request.Body)
	if err != nil {
		mediaError(c, err)
		return
	}
	a, err := h.db.Poster(c.Request.Context(), mediaUser(c), c.Param("id"), b)
	h.asset(c, a, err)
}
func (h *MediaLibraryHandler) Thumbnail(c *gin.Context) {
	b, err := h.db.Thumbnail(c.Request.Context(), mediaUser(c), c.Param("id"))
	if err != nil {
		mediaError(c, err)
		return
	}
	if mediaNotModified(c, "poster-"+c.Param("id")) {
		return
	}
	c.Data(200, "image/jpeg", b)
}
func (h *MediaLibraryHandler) Upload(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, h.db.MaxUpload+(1<<20))
	if err := c.Request.ParseMultipartForm(2 << 20); err != nil {
		mediaError(c, lib.ErrInput)
		return
	}
	form := c.Request.MultipartForm
	defer func() {
		if err := form.RemoveAll(); err != nil {
			slog.Warn("private media multipart cleanup failed")
		}
	}()
	f, info, err := c.Request.FormFile("file")
	if err != nil {
		mediaError(c, lib.ErrInput)
		return
	}
	defer func() { _ = f.Close() }()
	var thumb []byte
	if posters := c.Request.MultipartForm.File["thumbnail"]; len(posters) > 0 {
		poster, e := posters[0].Open()
		if e != nil {
			mediaError(c, lib.ErrInput)
			return
		}
		defer func() { _ = poster.Close() }()
		if thumb, e = readPoster(poster); e != nil {
			mediaError(c, e)
			return
		}
	}
	name := strings.TrimSpace(c.Request.PostFormValue("name"))
	if name == "" {
		name = info.Filename
	}
	h.save(c, lib.Asset{Size: info.Size, Name: name, Prompt: c.Request.PostFormValue("prompt"), Folder: c.Request.PostFormValue("folder")}, thumb, f)
}
func (h *MediaLibraryHandler) save(c *gin.Context, a lib.Asset, thumb []byte, f io.ReadSeeker) {
	if a.Size <= 0 || a.Size > h.db.MaxUpload {
		response.Error(c, 413, "素材超过单文件大小限制")
		return
	}
	kind, mime, err := mediastore.Validate(f, a.Size)
	if err != nil || a.Job != "" && kind != "video" {
		mediaError(c, mediastore.ErrInvalidMedia)
		return
	}
	a.Kind, a.MIME = kind, mime
	s, err := h.mediaDestination(c.Request.Context(), true)
	if err != nil || s.write == nil {
		mediaError(c, mediastore.ErrStorage)
		return
	}
	saved, err := h.db.Save(c.Request.Context(), mediaUser(c), a, thumb, s.write, f)
	h.asset(c, saved, err)
}

// The source is always a server-verified completed job of this user. Never
// accept client URLs or a generated flag on multipart uploads.
func (h *MediaLibraryHandler) FromVideo(c *gin.Context) {
	var req struct {
		Key    int64  `json:"key_id"`
		Job    string `json:"job_id"`
		Name   string `json:"name"`
		Prompt string `json:"prompt"`
	}
	if !mediaBind(c, &req) {
		return
	}
	if req.Key <= 0 || req.Job == "" || len(req.Job) > 160 {
		mediaError(c, lib.ErrInput)
		return
	}
	if h.work == nil {
		mediaError(c, mediastore.ErrStorage)
		return
	}
	c.Request.Header.Set("X-Video-Key-Id", strconv.FormatInt(req.Key, 10))
	owner, ok := h.work.historicalOwner(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	if a, e := h.db.ByJob(ctx, owner.UserID, req.Job); e == nil {
		h.asset(c, a, nil)
		return
	} else if !errors.Is(e, sql.ErrNoRows) {
		mediaError(c, e)
		return
	}
	// Verify the exact job ID and owner before reading an external result.
	job, e := h.work.video.Get(ctx, owner, req.Job)
	if e != nil || job == nil || job.JobID != req.Job || job.UserID != owner.UserID || job.Status != "completed" {
		mediaError(c, sql.ErrNoRows)
		return
	}
	if job.ResultExpired(time.Now()) {
		response.Error(c, http.StatusGone, "成片已超过 24 小时保存期，无法再存入素材库。")
		return
	}
	u, e := h.db.Settings(ctx, owner.UserID, "", nil)
	if e != nil {
		mediaError(c, e)
		return
	}
	if u.Used >= u.Storage {
		mediaError(c, lib.ErrCapacity)
		return
	}
	resp, err := h.work.video.OpenContent(ctx, owner, req.Job, "", "")
	if err != nil {
		mediaError(c, sql.ErrNoRows)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 200 {
		mediaError(c, mediastore.ErrStorage)
		return
	}
	if resp.ContentLength > u.Storage-u.Used {
		mediaError(c, lib.ErrCapacity)
		return
	}
	if resp.ContentLength > h.db.MaxUpload {
		response.Error(c, 413, "成片超过单文件大小限制")
		return
	}
	f, n, err := spoolMedia(resp.Body, h.db.MaxUpload)
	if err != nil {
		mediaError(c, err)
		return
	}
	defer removeSpool(f)
	if req.Name == "" {
		req.Name = "视频-" + req.Job + ".mp4"
	}
	h.save(c, lib.Asset{Name: req.Name, Size: n, Job: req.Job, Prompt: req.Prompt}, nil, f)
}

func spoolMedia(src io.Reader, limit int64) (*os.File, int64, error) {
	f, err := os.CreateTemp("", "private-video-*")
	if err != nil {
		return nil, 0, err
	}
	n, err := io.Copy(f, io.LimitReader(src, limit+1))
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil || n <= 0 || n > limit {
		removeSpool(f)
		return nil, 0, lib.ErrInput
	}
	return f, n, nil
}
func removeSpool(f *os.File) {
	_ = f.Close()
	if err := os.Remove(f.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("private media spool cleanup failed")
	}
}
