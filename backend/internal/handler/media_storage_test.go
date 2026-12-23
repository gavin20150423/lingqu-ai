package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/medialibrary"
	"github.com/Wei-Shaw/sub2api/internal/mediastore"
	"github.com/gin-gonic/gin"
)

func TestMediaSiteOrigin(t *testing.T) {
	for _, site := range []string{"https://studio.example.org", "https://preview.example.org:8443", "http://127.0.0.1:5188", "http://localhost", "http://[::1]:5188"} {
		if mediaSite(site+"/") != site {
			t.Errorf("missing site %s", site)
		}
	}
	for _, site := range []string{"", "null", "*", "http://preview.example.org", "https://user@studio.example.org", "https://*.studio.example.org", "https://studio.example.org/?a=b", "https://studio.example.org/admin", "https://host:0", "https://host:99999", "https://a,b", "https://site:443", "http://localhost.example.com"} {
		if mediaSite(site) != "" {
			t.Errorf("unexpected site %s", site)
		}
	}
}

func TestMediaStorageBoundaries(t *testing.T) {
	m := storageManager{}
	m.init(&config.Config{}, nil, nil, nil)
	p := m.defaults
	p.Origins = []string{"https://site.example"}
	if !p.normalize() || p.Enabled || m.encryptor != nil {
		t.Fatal("unsafe storage defaults")
	}
	for _, mutate := range []func(*storagePolicy){
		func(v *storagePolicy) { v.Origins = []string{"https://site.example", "https://SITE.example/"} },
		func(v *storagePolicy) { v.Origins = nil },
		func(v *storagePolicy) { v.TTL = 301 },
		func(v *storagePolicy) { v.TTL = 29 },
		func(v *storagePolicy) { v.IPPerMinute = 1001 },
		func(v *storagePolicy) { v.UserPerMinute = 0 },
		func(v *storagePolicy) { v.UserDailyGB = 10001 },
	} {
		bad := p
		mutate(&bad)
		if bad.normalize() {
			t.Error("accepted invalid storage controls")
		}
	}
	in := storageInput{storagePolicy: p, Key: "credential-id", Secret: "credential-secret"}
	raw, err := json.Marshal(in.storagePolicy)
	if err != nil || strings.Contains(string(raw), "credential") || strings.Contains(string(raw), "key") {
		t.Fatal("secret included in policy")
	}
}

func TestMediaDirectOriginAndNoProxy(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	h := MediaLibraryHandler{db: &medialibrary.Library{DB: db}}
	h.storage.init(nil, nil, nil, nil)
	st := h.storage.defaults
	st.Enabled, st.Bucket, st.Origins = true, "test-private", []string{"https://studio.example"}
	raw, _ := json.Marshal(st)
	store, err := mediastore.NewTOS(mediastore.TOSConfig{Bucket: st.Bucket, Region: st.Region, AccessKeyID: "test-access", SecretAccessKey: "test-secret"})
	if err != nil {
		t.Fatal(err)
	}
	h.storage.cached = &storageDestination{status: storageStatus{storagePolicy: st, Revision: 1}, tos: store}
	for _, s := range []struct{ origin, site string }{
		{"", ""}, {"https://studio.example.attacker.invalid", ""}, {"https://studio.example", "cross-site"}, {"null", "same-site"},
	} {
		mock.ExpectQuery("SELECT revision,policy").WillReturnRows(sqlmock.NewRows([]string{"revision", "policy", "cipher", "locked"}).AddRow(1, raw, "", true))
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/direct", nil)
		c.Request.Header.Set("Origin", s.origin)
		c.Request.Header.Set("Sec-Fetch-Site", s.site)
		h.Direct(c)
		if c.Writer.Status() != 403 {
			t.Errorf("foreign origin %q got %d", s.origin, c.Writer.Status())
		}
	}
	for _, method := range []string{"POST", "GET"} {
		mock.ExpectQuery("FROM media_assets WHERE").WillReturnRows(sqlmock.NewRows(strings.Fields("id backend name folder kind mime size favorite prompt job created thumbnail")).
			AddRow("asset", "tos", "film.mp4", "", "video", "video/mp4", 123, false, "", "", time.Now(), false))
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(method, "/content", nil)
		h.Content(c)
		if c.Writer.Status() != 409 {
			t.Errorf("%s request was not rejected", method)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
