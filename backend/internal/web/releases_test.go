//go:build embed

package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type releaseSettings struct{}

func (releaseSettings) GetPublicSettingsForInjection(context.Context) (any, error) {
	return map[string]string{"site_name": "Release & test"}, nil
}

func releaseRouter(t *testing.T, root string) *gin.Engine {
	t.Helper()
	t.Setenv("GAVIN_FRONTEND_ROOT", root)
	srv, err := NewFrontendServer(releaseSettings{})
	require.NoError(t, err)
	srv.overrideDir = ""
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(middleware.CSPNonceKey, c.GetHeader("X-Test-Nonce"))
	}, srv.Middleware())
	r.GET("/api/check", func(c *gin.Context) { c.String(http.StatusOK, "api") })
	return r
}

func TestFrontendReleaseInvalidPointerAndExpiry(t *testing.T) {
	root := t.TempDir()
	r := releaseRouter(t, root)
	request := func(uri string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, uri, nil))
		return w
	}
	require.Equal(t, "embedded", request("/").Header().Get("X-Gavin-Frontend"))
	dir := filepath.Join(root, "releases", "r1")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "public"), 0755))
	html := []byte("<html><head></head><body>release one</body></html>")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "public", "index.html"), html, 0644))
	manifest, err := json.Marshal(frontendManifest{ABI: 1, Version: "r1", Files: map[string]string{"index.html": frontendDigest(html)}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), manifest, 0644))
	ref := frontendRef{Version: "r1", Manifest: frontendDigest(manifest)}
	write := func(s any) {
		data, err := json.Marshal(s)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(root, "current.json"), data, 0644))
	}
	write(map[string]any{"active": ref})
	require.Contains(t, request("/").Body.String(), "release one")
	for _, invalid := range []frontendRef{{Version: "../escape"}, {Version: "r1", Manifest: "wrong"}, {Version: "absent"}} {
		write(map[string]any{"active": invalid})
		page := request("/")
		require.Equal(t, "unavailable", page.Header().Get("X-Gavin-Frontend-Root"))
		require.Contains(t, page.Body.String(), "release one")
		require.Equal(t, "api", request("/api/check").Body.String())
	}
	write(map[string]any{"active": ref, "previous": frontendRef{Version: "embedded"}, "pending": map[string]any{}, "expires": time.Now().Unix() - 1})
	require.Equal(t, "embedded", request("/").Header().Get("X-Gavin-Frontend"))
}

func TestFrontendReleaseCLI(t *testing.T) {
	python := "python3"
	if runtime.GOOS == "windows" {
		python = "python"
	}
	if _, err := exec.LookPath(python); err != nil {
		t.Skip("requires Python 3.8+")
	}
	script := filepath.Join("..", "..", "..", "deploy", "frontend_release.py")
	if _, err := os.Stat(script); os.IsNotExist(err) {
		t.Skip("requires deployment sources")
	}
	root := t.TempDir()
	router := releaseRouter(t, root)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/assets/index-BAD00001.js" {
			// A stale edge response must trigger rollback even with status 200.
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = w.Write([]byte("old content"))
			return
		}
		router.ServeHTTP(w, r)
	}))
	defer server.Close()
	call := func(success bool, args ...string) string {
		t.Helper()
		out, err := exec.Command(python, append([]string{script}, args...)...).CombinedOutput()
		if success {
			require.NoError(t, err, string(out))
		} else {
			require.Error(t, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	verify := func(command string, extra ...string) []string {
		return append([]string{command, "--root", root, "--url", server.URL}, extra...)
	}
	page := func(uri, nonce string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, uri, nil)
		r.Header.Set("X-Test-Nonce", nonce)
		router.ServeHTTP(w, r)
		return w
	}
	bundle := func(id, hash string) []string {
		dir := t.TempDir()
		asset := "index-" + hash + ".js"
		index := `<html><head><title>test</title><script type="module" src="/assets/` + asset + `"></script></head><body><div id="app">` + id + `</div></body></html>`
		require.NoError(t, os.Mkdir(filepath.Join(dir, "assets"), 0755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "assets", asset), []byte("alert('"+id+"')"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte(index), 0644))
		if id == "baseline" {
			dir = "dist"
		}
		zip := filepath.Join(t.TempDir(), id+".zip")
		sha := call(true, "pack", "--dist", dir, "--version", id, "--out", zip)
		return verify("activate", "--bundle", zip, "--sha256", sha)
	}
	call(true, verify("verify")...)
	if os.Getenv("TEST_FULL_FRONTEND_RELEASE") == "1" {
		call(true, bundle("baseline", "aaaaaaaa")...)
	}
	one := bundle("one", "FIRST001")
	call(true, one...)
	call(true, one...)
	for _, nonce := range []string{"nonce-one", "nonce-two"} {
		response := page("/admin/dispatch", nonce)
		require.Equal(t, "one", response.Header().Get("X-Gavin-Frontend"))
		require.Contains(t, response.Body.String(), `nonce="`+nonce+`"`)
		require.Contains(t, response.Body.String(), "Release &amp; test")
		require.Contains(t, response.Header().Get("Cache-Control"), "no-store")
	}
	call(true, bundle("two", "SECOND02")...)
	require.Contains(t, page("/assets/index-FIRST001.js", "").Body.String(), "alert('one')")
	require.Equal(t, "api", page("/api/check", "").Body.String())
	require.NotContains(t, page("/current.json", "").Body.String(), "manifest")
	require.Equal(t, http.StatusNotFound, page("/assets/missing-12345678.js", "").Code)
	call(false, bundle("bad", "BAD00001")...)
	require.Equal(t, "two", page("/", "").Header().Get("X-Gavin-Frontend"))
	call(false, bundle("conflict", "FIRST001")...)
	call(false, verify("activate", "--bundle", one[len(one)-3], "--sha256", strings.Repeat("0", 64))...)
	call(true, verify("rollback")...)
	require.Equal(t, "one", page("/", "").Header().Get("X-Gavin-Frontend"))
	require.Contains(t, page("/assets/index-SECOND02.js", "").Body.String(), "alert('two')")
	require.Equal(t, "api", page("/api/check", "").Body.String())
	call(true, verify("verify")...)
}
