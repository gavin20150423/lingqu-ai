package handler

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	lib "github.com/Wei-Shaw/sub2api/internal/medialibrary"
	"github.com/Wei-Shaw/sub2api/internal/mediastore"
	"github.com/gin-gonic/gin"
)

func TestMediaOriginalResultNoLibraryAccess(t *testing.T) {
	for _, status := range []int{200, 206, 302, 403, 416} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/api/v1/video/jobs/test/content?download=1", nil)
		payload := "original"
		if status >= 300 {
			payload = "private-link"
		}
		// No library, DB or traffic service is involved in this read.
		proxyOriginalResult(c, &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(payload)),
			Header: http.Header{"Content-Disposition": {"private-link"}, "Location": {"private-link"}, "Set-Cookie": {"private-link"}, "Content-Type": {"video/mp4"}}})
		if strings.Contains(w.Body.String(), "private-link") || w.Header().Get("Location") != "" || w.Header().Get("Set-Cookie") != "" || w.Header().Get("Content-Disposition") == "private-link" {
			t.Fatal("provider data leaked")
		}
		if status < 300 && (w.Body.String() != "original" || w.Code != status || w.Header().Get("Cache-Control") != "private, no-store") {
			t.Fatal("original result unavailable")
		}
	}
}

func TestMediaLibraryNoDebitBeforeFirstByte(t *testing.T) {
	for _, tc := range []struct {
		name string
		open bool
		code int
	}{
		{"unconfirmed", false, http.StatusConflict},
		{"missing", true, http.StatusServiceUnavailable},
		{"empty", true, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()
			h := &MediaLibraryHandler{db: &lib.Library{DB: db}}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/media/content?purpose=play", nil)
			if tc.open {
				access := strings.Repeat("a", 32)
				c.Request.Header.Set("X-Media-Access", access)
				mock.ExpectQuery("SELECT EXISTS").WithArgs(1, "asset", "play", access, true).
					WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
			}
			opened := false
			h.stream(c, 1, lib.Asset{ID: "asset", Size: 100}, func(context.Context, int64, int64) (io.ReadCloser, error) {
				opened = true
				if tc.name == "missing" {
					return nil, mediastore.ErrStorage
				}
				return io.NopCloser(strings.NewReader("")), nil
			})
			if opened != tc.open || c.Writer.Status() != tc.code {
				t.Fatalf("opened %t, status %d", opened, c.Writer.Status())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMediaLibraryRange(t *testing.T) {
	for _, s := range []struct {
		value    string
		start, n int64
		ok       bool
	}{
		{"", 0, 100, true}, {"bytes=0-", 0, 100, true}, {"bytes=9-19", 9, 11, true}, {"bytes=-10", 90, 10, true}, {"bytes=-123", 0, 100, true}, {"bytes=99-1000", 99, 1, true},
		{"bytes=80-70", 0, 0, false}, {"bytes=100-", 0, 0, false}, {"bytes=-0", 0, 0, false}, {"bytes=1-2,4-7", 0, 0, false}, {"bytes=-", 0, 0, false}, {"bytes=40000000000000000000-", 0, 0, false},
	} {
		start, n, ok := mediaRange(s.value, 100)
		if start != s.start || n != s.n || ok != s.ok {
			t.Errorf("%q: %d,%d,%t", s.value, start, n, ok)
		}
	}
}

func TestMediaLibraryPrivateCache(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/library/id", nil)
	c.Request.Header.Set("If-None-Match", `"opaque"`)
	if !mediaNotModified(c, "opaque") || c.Writer.Status() != 304 || w.Body.Len() != 0 || w.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" || w.Header().Get("Vary") != "Authorization" {
		t.Fatal("unsafe private cache")
	}
}

func TestMediaLibraryPoster(t *testing.T) {
	for _, n := range []int{160, 641} {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, n, 20)), nil); err != nil {
			t.Fatal(err)
		}
		_, _ = b.WriteString("discard-me")
		clean, e := readPoster(&b)
		if (e == nil) != (n == 160) || bytes.Contains(clean, []byte("discard-me")) {
			t.Fatalf("invalid preview validation %d", n)
		}
	}
}
