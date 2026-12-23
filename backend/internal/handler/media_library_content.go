package handler

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	lib "github.com/Wei-Shaw/sub2api/internal/medialibrary"
	"github.com/Wei-Shaw/sub2api/internal/mediastore"
	"github.com/gin-gonic/gin"
)

func mediaNotModified(c *gin.Context, identity string) bool {
	etag := strconv.Quote(identity)
	c.Header("Cache-Control", "private, no-cache, no-transform")
	c.Writer.Header().Add("Vary", "Authorization")
	c.Header("Cross-Origin-Resource-Policy", "same-origin")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("ETag", etag)
	if c.GetHeader("If-None-Match") == etag {
		c.Status(http.StatusNotModified)
		return true
	}
	return false
}

func mediaRange(value string, size int64) (start, length int64, ok bool) {
	if value == "" {
		return 0, size, size > 0
	}
	raw, found := strings.CutPrefix(value, "bytes=")
	a, b, dash := strings.Cut(raw, "-")
	if !found || !dash || size <= 0 || strings.ContainsAny(raw, "+, ") {
		return 0, 0, false
	}
	if a == "" {
		suffix, e := strconv.ParseInt(b, 10, 64)
		if e != nil || suffix <= 0 {
			return 0, 0, false
		}
		return max(int64(0), size-suffix), min(size, suffix), true
	}
	start, e := strconv.ParseInt(a, 10, 64)
	if e != nil || start < 0 || start >= size {
		return 0, 0, false
	}
	end := size - 1
	if b != "" {
		n, e := strconv.ParseInt(b, 10, 64)
		if e != nil || n < start {
			return 0, 0, false
		}
		end = min(n, end)
	}
	return start, end - start + 1, true
}

func (h *MediaLibraryHandler) AccessQuote(c *gin.Context) {
	var req struct {
		Purpose string `json:"purpose"`
	}
	if !mediaBind(c, &req) {
		return
	}
	q, err := h.db.Quote(c.Request.Context(), mediaUser(c), c.Param("id"), req.Purpose)
	if err == nil && q.Direct {
		if _, ok := h.directDestination(c); !ok {
			return
		}
	}
	mediaResult(c, q, err)
}

func (h *MediaLibraryHandler) Content(c *gin.Context) {
	uid := mediaUser(c)
	a, err := h.db.Get(c.Request.Context(), uid, c.Param("id"))
	if err != nil {
		mediaError(c, err)
		return
	}
	if mediaNotModified(c, a.ID) {
		return
	}
	// Cloud objects must never be proxied by the application, even for an
	// old client, an expired ticket or an explicitly disabled destination.
	if a.Backend == "tos" && c.Request.Method != http.MethodHead {
		mediaError(c, lib.ErrAccess)
		return
	}
	store := h.local
	if a.Backend != "local" && a.Backend != "tos" || (store == nil && c.Request.Method != http.MethodHead) {
		mediaError(c, mediastore.ErrStorage)
		return
	}
	h.stream(c, uid, a, func(ctx context.Context, offset, length int64) (io.ReadCloser, error) {
		return store.Open(ctx, lib.Key(uid, a.ID), offset, length)
	})
}

func (h *MediaLibraryHandler) stream(c *gin.Context, uid int64, a lib.Asset, open func(context.Context, int64, int64) (io.ReadCloser, error)) {
	raw := c.GetHeader("Range")
	if match := c.GetHeader("If-Range"); match != "" && match != c.Writer.Header().Get("ETag") {
		raw = ""
	}
	offset, length, ok := mediaRange(raw, a.Size)
	if !ok {
		c.Header("Content-Range", fmt.Sprintf("bytes */%d", a.Size))
		c.Status(416)
		return
	}
	purpose := c.DefaultQuery("purpose", "play")
	if c.Query("download") == "1" {
		purpose = "download"
	}
	disposition := "inline"
	if purpose == "download" {
		disposition = "attachment"
	}
	code := 200
	if raw != "" {
		code = 206
	}
	var reader io.Reader
	if c.Request.Method != http.MethodHead {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Minute)
		defer cancel()
		controller := http.NewResponseController(c.Writer)
		if deadline, e := ctx.Deadline(); e && controller.SetWriteDeadline(deadline) == nil {
			defer func() { _ = controller.SetWriteDeadline(time.Time{}) }()
		}
		access := c.GetHeader("X-Media-Access")
		if err := h.db.CheckAccess(ctx, uid, a.ID, purpose, access, c.Request.Method == http.MethodPost); err != nil {
			mediaError(c, err)
			return
		}
		body, err := open(ctx, offset, length)
		if err != nil {
			mediaError(c, err)
			return
		}
		defer func() { _ = body.Close() }()
		buffer := bufio.NewReader(body)
		if _, err = buffer.Peek(1); err != nil {
			mediaError(c, mediastore.ErrStorage)
			return
		}
		cost, err := h.db.Confirm(ctx, uid, a.ID, purpose, access)
		if err != nil {
			mediaError(c, err)
			return
		}
		h.refreshMediaBalance(uid, cost)
		reader = buffer
	}
	c.Header("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": a.Name}))
	c.Header("Accept-Ranges", "bytes")
	c.Header("Content-Length", strconv.FormatInt(length, 10))
	c.Header("Content-Type", a.MIME)
	if code == 206 {
		c.Header("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, offset+length-1, a.Size))
	}
	c.Status(code)
	if reader != nil {
		_, _ = io.CopyN(c.Writer, reader, length)
	}
}
