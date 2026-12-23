package handler

import (
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// VideoWorkbenchHandler exposes the browser workbench through the user's
// authenticated session. The browser sends only an API key ID; the actual
// credential remains in the server-side account/key store.
type VideoWorkbenchHandler struct {
	video   *service.XiaoVideoService
	keys    *service.APIKeyService
	library *MediaLibraryHandler
}

func NewVideoWorkbenchHandler(video *service.XiaoVideoService, keys *service.APIKeyService) *VideoWorkbenchHandler {
	return &VideoWorkbenchHandler{video: video, keys: keys}
}

func (h *VideoWorkbenchHandler) owner(c *gin.Context) (service.VideoOwner, bool) {
	return h.resolveVideoOwner(c, false)
}

func (h *VideoWorkbenchHandler) historicalOwner(c *gin.Context) (service.VideoOwner, bool) {
	return h.resolveVideoOwner(c, true)
}

func (h *VideoWorkbenchHandler) resolveVideoOwner(c *gin.Context, allowHistoryOnly bool) (service.VideoOwner, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		videoError(c, infraerrors.New(http.StatusUnauthorized, "AUTH_REQUIRED", "authentication is required"))
		return service.VideoOwner{}, false
	}
	if h == nil || h.video == nil || h.keys == nil {
		videoError(c, service.ErrVideoExecutionDisabled)
		return service.VideoOwner{}, false
	}
	value := strings.TrimSpace(c.GetHeader("X-Video-Key-Id"))
	if value == "" {
		value = strings.TrimSpace(c.Query("key_id"))
	}
	var key *service.APIKey
	var err error
	if value != "" {
		keyID, parseErr := strconv.ParseInt(value, 10, 64)
		if parseErr != nil || keyID <= 0 {
			videoError(c, infraerrors.New(http.StatusBadRequest, "VIDEO_KEY_INVALID", "the selected video API key is invalid"))
			return service.VideoOwner{}, false
		}
		key, err = h.keys.GetByID(c.Request.Context(), keyID)
	} else {
		// Prefer the same active key on creation and lookup. If all providers
		// were retired, an old key still grants access to its own history.
		// An explicit key ID always selects just that key.
		keys, _, listErr := h.keys.List(c.Request.Context(), subject.UserID, pagination.PaginationParams{Page: 1, PageSize: 100, SortBy: "created_at", SortOrder: "asc"}, service.APIKeyListFilters{})
		if listErr != nil {
			videoError(c, listErr)
			return service.VideoOwner{}, false
		}
		for index := range keys {
			candidate := &keys[index]
			if !candidate.IsActive() || candidate.GroupID == nil {
				continue
			}
			if h.video.ActiveForGroup(c.Request.Context(), candidate.GroupID) {
				key = candidate
				break
			}
			if allowHistoryOnly && key == nil && h.video.HistoricalVideoGroup(c.Request.Context(), candidate.GroupID) {
				key = candidate
			}
		}
		if key == nil {
			videoError(c, infraerrors.New(http.StatusForbidden, "VIDEO_KEY_REQUIRED", "no active video API key is available"))
			return service.VideoOwner{}, false
		}
	}
	if err != nil || key == nil || key.UserID != subject.UserID {
		videoError(c, service.ErrVideoResourceNotFound)
		return service.VideoOwner{}, false
	}
	if !key.IsActive() || key.GroupID == nil {
		videoError(c, service.ErrVideoGenerationDisabled)
		return service.VideoOwner{}, false
	}
	return service.VideoOwner{UserID: subject.UserID, APIKeyID: key.ID, GroupID: key.GroupID}, true
}

func (h *VideoWorkbenchHandler) Models(c *gin.Context) {
	owner, ok := h.owner(c)
	if !ok {
		return
	}
	models, err := h.video.ListModels(c.Request.Context(), owner)
	if err != nil {
		videoError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"object": "list", "data": models})
}

func (h *VideoWorkbenchHandler) Capabilities(c *gin.Context) {
	owner, ok := h.owner(c)
	if !ok {
		return
	}
	schemaVersion, data, err := h.video.ListCapabilities(c.Request.Context(), owner)
	if err != nil {
		videoError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"schema_version": schemaVersion, "data": data})
}

func (h *VideoWorkbenchHandler) Bootstrap(c *gin.Context) {
	owner, ok := h.owner(c)
	if !ok {
		return
	}
	models, modelErr := h.video.ListModels(c.Request.Context(), owner)
	if modelErr != nil {
		videoError(c, modelErr)
		return
	}
	schemaVersion, capabilities, capabilityErr := h.video.ListCapabilities(c.Request.Context(), owner)
	if capabilityErr != nil {
		videoError(c, capabilityErr)
		return
	}
	c.Header("Cache-Control", "private, max-age=30")
	c.JSON(http.StatusOK, gin.H{
		"models":       gin.H{"object": "list", "data": models},
		"capabilities": gin.H{"schema_version": schemaVersion, "data": capabilities},
	})
}

func (h *VideoWorkbenchHandler) Upload(c *gin.Context) {
	owner, ok := h.owner(c)
	if !ok {
		return
	}
	contentType := c.GetHeader("Content-Type")
	if !validVideoUploadContentType(contentType) {
		videoError(c, service.ErrVideoRequestInvalid)
		return
	}
	media, err := h.video.UploadForModel(c.Request.Context(), owner, c.Request.Body, contentType,
		c.Query("model"), c.Query("bind_media_id"), c.GetHeader("Idempotency-Key"))
	if err != nil {
		videoError(c, err)
		return
	}
	payload := gin.H{
		"media_id":   media.MediaID,
		"url":        "/api/v1/video/uploads/" + media.MediaID + "/content",
		"type":       media.MediaType,
		"expires_at": media.ExpiresAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
	if media.MediaContentType != "" {
		payload["media_type"] = media.MediaContentType
	}
	if media.MIMEType != "" {
		payload["mime_type"] = media.MIMEType
	}
	if media.Container != "" {
		payload["container"] = media.Container
	}
	if media.DurationUS > 0 {
		payload["duration_us"] = media.DurationUS
	}
	c.JSON(http.StatusCreated, payload)
}

func (h *VideoWorkbenchHandler) Create(c *gin.Context) {
	owner, ok := h.owner(c)
	if !ok {
		return
	}
	if !validVideoJSONContentType(c.GetHeader("Content-Type")) {
		videoError(c, service.ErrVideoRequestInvalid)
		return
	}
	if !videoPreferRespondAsync(c.GetHeader("Prefer")) {
		videoError(c, infraerrors.New(http.StatusBadRequest, "ASYNC_REQUIRED", "Prefer: respond-async is required"))
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 2<<20))
	if err != nil || len(body) == 0 {
		videoError(c, service.ErrVideoRequestInvalid)
		return
	}
	var resolver service.VideoReferenceResolver
	if h.library != nil {
		resolver = h.library.videoReference
	}
	job, err := h.video.CreateWithReferences(c.Request.Context(), owner, body, c.GetHeader("Idempotency-Key"), resolver)
	if err != nil {
		videoError(c, err)
		return
	}
	location := "/api/v1/video/jobs/" + job.JobID
	c.Header("Preference-Applied", "respond-async")
	c.Header("Location", location)
	c.JSON(http.StatusAccepted, gin.H{"job_id": job.JobID, "status": job.Status, "status_url": location})
}

// History is scoped to the signed-in user. A key ID only narrows the result.
func (h *VideoWorkbenchHandler) History(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		videoError(c, infraerrors.New(http.StatusUnauthorized, "AUTH_REQUIRED", "authentication is required"))
		return
	}
	var query struct {
		Page     int    `form:"page,default=1" binding:"min=1,max=2147483647"`
		PageSize int    `form:"page_size,default=24" binding:"min=1,max=100"`
		KeyID    *int64 `form:"key_id" binding:"omitempty,gt=0"`
		Status   string `form:"status,default=all" binding:"oneof=all active completed failed canceled"`
		Search   string `form:"q" binding:"max=256"`
	}
	if err := c.ShouldBindQuery(&query); err != nil || !utf8.ValidString(query.Search) || strings.ContainsRune(query.Search, 0) {
		videoError(c, service.ErrVideoRequestInvalid)
		return
	}
	filter := service.VideoHistoryFilter{
		Page: query.Page, PageSize: query.PageSize,
		Status: query.Status, Search: strings.TrimSpace(query.Search),
	}
	if query.KeyID != nil {
		filter.APIKeyID = *query.KeyID
	}
	page, err := h.video.History(c.Request.Context(), subject.UserID, filter)
	if err != nil {
		videoError(c, infraerrors.New(http.StatusInternalServerError, "VIDEO_HISTORY_UNAVAILABLE", "video history is temporarily unavailable"))
		return
	}
	var saved map[string]string
	if h.library != nil && len(page.Items) > 0 {
		ids := make([]string, 0, len(page.Items))
		for i := range page.Items {
			ids = append(ids, page.Items[i].Job.JobID)
		}
		// Failed enrichment must not prevent access to the original jobs.
		saved, _ = h.library.db.SavedJobs(c.Request.Context(), subject.UserID, ids)
	}
	data := make([]map[string]any, 0, len(page.Items))
	for i := range page.Items {
		item := &page.Items[i]
		row := publicWorkbenchVideoJob(&item.Job)
		if assetID := saved[item.Job.JobID]; assetID != "" {
			row["library_asset_id"] = assetID
		}
		row["key_id"] = item.Job.APIKeyID
		row["accessible"] = item.Accessible
		row["cancelable"] = item.Cancelable
		data = append(data, row)
	}
	c.JSON(http.StatusOK, gin.H{
		"data": data, "counts": page.Counts,
		"page": query.Page, "page_size": query.PageSize,
	})
}

func (h *VideoWorkbenchHandler) List(c *gin.Context) {
	owner, ok := h.historicalOwner(c)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	jobs, err := h.video.List(c.Request.Context(), owner, limit)
	if err != nil {
		videoError(c, err)
		return
	}
	data := make([]map[string]any, 0, len(jobs))
	for _, job := range jobs {
		data = append(data, publicWorkbenchVideoJob(job))
	}
	c.JSON(http.StatusOK, gin.H{"object": "list", "data": data})
}

func (h *VideoWorkbenchHandler) Get(c *gin.Context) {
	owner, ok := h.historicalOwner(c)
	if !ok {
		return
	}
	job, err := h.video.Get(c.Request.Context(), owner, c.Param("job_id"))
	if err != nil {
		videoError(c, err)
		return
	}
	c.JSON(http.StatusOK, publicWorkbenchVideoJob(job))
}

func (h *VideoWorkbenchHandler) Cancel(c *gin.Context) {
	owner, ok := h.historicalOwner(c)
	if !ok {
		return
	}
	job, err := h.video.Cancel(c.Request.Context(), owner, c.Param("job_id"))
	if err != nil {
		videoError(c, err)
		return
	}
	c.JSON(http.StatusOK, publicWorkbenchVideoJob(job))
}

func publicWorkbenchVideoJob(job *service.VideoJob) map[string]any {
	out := publicVideoJob(job)
	if failure, ok := out["error"].(map[string]any); ok {
		if failure["stage"] == "upstream_generation" {
			failure["stage"] = "processing"
		}
		if message, _ := failure["message"].(string); strings.Contains(strings.ToLower(message), "upstream") {
			failure["message"] = "视频生成失败，请稍后重试。"
		}
	}
	if until := job.ResultExpiresAt(); !until.IsZero() {
		out["result_expires_at"] = until.Format(time.RFC3339Nano)
	}
	out["status_url"] = "/api/v1/video/jobs/" + job.JobID
	if job.ResultExpired(time.Now()) {
		delete(out, "content_url")
	} else if job.Status == "completed" {
		out["content_url"] = "/api/v1/video/jobs/" + job.JobID + "/content"
	}
	return out
}

// Resolve on click. Never include provider links in polling or list responses.
func (h *VideoWorkbenchHandler) Result(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	c.Header("Referrer-Policy", "no-referrer")
	owner, ok := h.historicalOwner(c)
	if !ok {
		return
	}
	output, err := h.video.DirectResult(c.Request.Context(), owner, c.Param("job_id"))
	if err != nil {
		videoError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"url": output})
}

func (h *VideoWorkbenchHandler) Content(c *gin.Context) {
	owner, ok := h.historicalOwner(c)
	if !ok {
		return
	}
	job, err := h.video.Get(c.Request.Context(), owner, c.Param("job_id"))
	if err != nil || job == nil || job.UserID != owner.UserID || job.Status != "completed" {
		videoError(c, service.ErrVideoResourceNotFound)
		return
	}
	if job.ResultExpired(time.Now()) {
		videoError(c, service.ErrVideoResultExpired)
		return
	}
	resp, err := h.video.OpenContent(c.Request.Context(), owner, c.Param("job_id"), c.GetHeader("Range"), "")
	if err != nil {
		videoError(c, err)
		return
	}
	proxyOriginalResult(c, resp)
}

// Results remain on the provider (or pre-existing operator archive). Never
// fall back to the user's copy or consume their library allowance here.
func proxyOriginalResult(c *gin.Context, resp *http.Response) {
	if resp == nil || resp.Body == nil {
		videoError(c, service.ErrVideoResourceNotFound)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == 416 {
		c.Status(416)
		return
	}
	if resp.StatusCode != 200 && resp.StatusCode != 206 {
		videoError(c, service.ErrVideoResourceNotFound)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("Cross-Origin-Resource-Policy", "same-origin")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Type", "video/mp4")
	if typ, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); typ == "video/webm" || typ == "video/quicktime" {
		c.Header("Content-Type", typ)
	}
	if c.Query("download") == "1" {
		c.Header("Content-Disposition", `attachment; filename="video.mp4"`)
	}
	for _, k := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
		if value := resp.Header.Get(k); value != "" {
			c.Header(k, value)
		}
	}
	c.Status(resp.StatusCode)
	_, _ = io.Copy(c.Writer, resp.Body)
}

func (h *VideoWorkbenchHandler) MediaContent(c *gin.Context) {
	owner, ok := h.historicalOwner(c)
	if !ok {
		return
	}
	resp, err := h.video.OpenMedia(c.Request.Context(), owner, c.Param("media_id"), c.GetHeader("Range"), c.Request.URL.RawQuery)
	if err != nil {
		videoError(c, err)
		return
	}
	proxyVideoResponse(c, resp, true)
}
