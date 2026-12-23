package httpapi

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDecodeJSONRejectsOversizedBody(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(bytes.Repeat([]byte(" "), maxJSONBodyBytes+1)))
	var payload map[string]any
	if err := decodeJSON(req, &payload); err == nil {
		t.Fatal("decodeJSON should reject oversized request bodies")
	}
}

func TestHealthzIsPublic(t *testing.T) {
	api := NewServer(ServerConfig{AdminToken: "secret-token"})

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
}

func TestBuildInfoIsPublicAndUncached(t *testing.T) {
	t.Setenv("SUBPILOT_BUILD_ID", "test-build")
	t.Setenv("SUBPILOT_SOURCE_ID", "test-source")
	api := NewServer(ServerConfig{AdminToken: "secret-token"})

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/build-info", nil))

	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	if got := resp.Header().Get("Cache-Control"); got != "no-store, max-age=0, must-revalidate" {
		t.Fatalf("cache-control = %q", got)
	}
	for _, expected := range []string{`"build_id":"test-build"`, `"source_id":"test-source"`} {
		if !bytes.Contains(resp.Body.Bytes(), []byte(expected)) {
			t.Fatalf("body = %s, missing %s", resp.Body.Bytes(), expected)
		}
	}
}

func TestReadyzReportsSnapshotWarmupState(t *testing.T) {
	api := NewServer(ServerConfig{
		SnapshotProvider: statusSnapshot{status: SnapshotStatusDTO{Ready: false}},
	})

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if resp.Code != http.StatusServiceUnavailable {
		t.Fatalf("unready status = %d body=%s", resp.Code, resp.Body.String())
	}

	api = NewServer(ServerConfig{
		SnapshotProvider: statusSnapshot{status: SnapshotStatusDTO{Ready: true}},
	})
	resp = httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if resp.Code != http.StatusOK {
		t.Fatalf("ready status = %d body=%s", resp.Code, resp.Body.String())
	}
}

func TestAdminGETUsesGzipWhenClientAcceptsIt(t *testing.T) {
	api := NewServer(ServerConfig{AdminToken: "secret-token"})
	req := httptest.NewRequest(http.MethodGet, "/v1/admin/dashboard/summary", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("Accept-Encoding", "br, gzip")
	resp := httptest.NewRecorder()

	api.ServeHTTP(resp, req)

	if resp.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("content-encoding = %q", resp.Header().Get("Content-Encoding"))
	}
	reader, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatalf("open gzip response: %v", err)
	}
	body, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read gzip response: %v", err)
	}
	_ = reader.Close()
	if resp.Code != http.StatusServiceUnavailable || !bytes.Contains(body, []byte("admin store is not configured")) {
		t.Fatalf("status = %d body=%s", resp.Code, body)
	}
}

func TestAdminGETDoesNotUseGzipWhenExplicitlyDisabled(t *testing.T) {
	api := NewServer(ServerConfig{AdminToken: "secret-token"})
	req := httptest.NewRequest(http.MethodGet, "/v1/admin/dashboard/summary", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("Accept-Encoding", "gzip; q=0")
	resp := httptest.NewRecorder()

	api.ServeHTTP(resp, req)

	if got := resp.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("content-encoding = %q, want empty", got)
	}
}

func TestStaticFilesServeAdminUIAndAssets(t *testing.T) {
	t.Setenv("SUBPILOT_BUILD_ID", "test-build")
	staticDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte(`<div id="root"></div>`), 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}
	if err := os.Mkdir(filepath.Join(staticDir, "assets"), 0o755); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	if err := os.WriteFile(filepath.Join(staticDir, "assets", "app.js"), []byte(`console.log("admin")`), 0o644); err != nil {
		t.Fatalf("write asset: %v", err)
	}
	if err := os.WriteFile(filepath.Join(staticDir, "favicon.svg"), []byte(`<svg></svg>`), 0o644); err != nil {
		t.Fatalf("write favicon: %v", err)
	}

	api := NewServer(ServerConfig{AdminToken: "secret-token", StaticDir: staticDir})

	indexResp := httptest.NewRecorder()
	api.ServeHTTP(indexResp, httptest.NewRequest(http.MethodGet, "/", nil))
	if indexResp.Code != http.StatusOK {
		t.Fatalf("index status = %d body=%s", indexResp.Code, indexResp.Body.String())
	}
	if indexResp.Body.String() != `<div id="root"></div>` {
		t.Fatalf("index body = %q", indexResp.Body.String())
	}
	if got := indexResp.Header().Get("Cache-Control"); got != "no-store, max-age=0, must-revalidate" {
		t.Fatalf("index cache-control = %q", got)
	}
	if got := indexResp.Header().Get("X-SubPilot-Build"); got != "test-build" {
		t.Fatalf("index build header = %q", got)
	}

	assetResp := httptest.NewRecorder()
	api.ServeHTTP(assetResp, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if assetResp.Code != http.StatusOK {
		t.Fatalf("asset status = %d body=%s", assetResp.Code, assetResp.Body.String())
	}
	if assetResp.Body.String() != `console.log("admin")` {
		t.Fatalf("asset body = %q", assetResp.Body.String())
	}
	if got := assetResp.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("asset cache-control = %q", got)
	}

	iconResp := httptest.NewRecorder()
	api.ServeHTTP(iconResp, httptest.NewRequest(http.MethodGet, "/favicon.svg", nil))
	if iconResp.Code != http.StatusOK {
		t.Fatalf("favicon status = %d body=%s", iconResp.Code, iconResp.Body.String())
	}
	if iconResp.Body.String() != `<svg></svg>` {
		t.Fatalf("favicon body = %q", iconResp.Body.String())
	}
}

func TestStaticFilesDoNotCaptureAPIRoutes(t *testing.T) {
	staticDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte(`admin`), 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}

	api := NewServer(ServerConfig{AdminToken: "secret-token", StaticDir: staticDir})

	resp := httptest.NewRecorder()
	api.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/v1/admin/dashboard/summary", nil))

	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d body=%s", resp.Code, resp.Body.String())
	}
	if resp.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("content-type = %q", resp.Header().Get("Content-Type"))
	}
}
