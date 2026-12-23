//go:build embed

package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

// The deployment host atomically replaces a single pointer inside a read-only
// directory mount. Existing responses hold their own immutable server instance.
// The gateway never reads the pointer for API, health, SSE or WS requests.
type frontendReleases struct {
	root    string
	mu      sync.Mutex
	current atomic.Pointer[frontendView]
}

type frontendView struct {
	state   string
	version string
	server  *FrontendServer
	expires int64
}

func (v *frontendView) matches(data []byte) bool {
	return v != nil && string(data) == v.state && (v.expires == 0 || time.Now().Unix() < v.expires)
}

type frontendRef struct {
	Version  string `json:"version"`
	Manifest string `json:"manifest"`
}

type frontendManifest struct {
	Version string            `json:"version"`
	ABI     int               `json:"abi"`
	Files   map[string]string `json:"files"`
}

var releaseID = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$")
var errFrontendBundle = errors.New("invalid frontend release")

func newFrontendReleases(dir string) *frontendReleases {
	if dir == "" || !filepath.IsAbs(dir) {
		return nil
	}
	return &frontendReleases{root: filepath.Clean(dir)}
}

func readFrontendFile(root, name string, limit int64) ([]byte, error) {
	file, err := os.OpenInRoot(root, name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errFrontendBundle
	}
	b, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errFrontendBundle
	}
	return b, nil
}

func frontendDigest(contents []byte) string {
	hash := sha256.Sum256(contents)
	return hex.EncodeToString(hash[:])
}

// Opening files through a restricted root also protects against a symlink
// escaping the frontend mount. Only the release manifest's files are public.
type versionFiles struct {
	root   string
	prefix string
	files  map[string]string
}

func (v versionFiles) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") ||
		(v.files[name] == "" && v.files[name+"/index.html"] == "") {
		return nil, fs.ErrNotExist
	}
	return os.OpenInRoot(v.root, v.prefix+name)
}

func (r *frontendReleases) open(ref frontendRef, embedded *FrontendServer) (*FrontendServer, error) {
	if ref.Version == "embedded" && ref.Manifest == "" {
		return nil, nil
	}
	if ref.Version == "embedded" || !releaseID.MatchString(ref.Version) {
		return nil, errFrontendBundle
	}
	base := "releases/" + ref.Version + "/"
	data, err := readFrontendFile(r.root, base+"manifest.json", 4<<20)
	var m frontendManifest
	if err != nil || frontendDigest(data) != ref.Manifest || json.Unmarshal(data, &m) != nil ||
		m.Version != ref.Version || m.ABI != 1 || len(m.Files) > 20000 {
		return nil, errFrontendBundle
	}
	dist := versionFiles{r.root, base + "public/", m.Files}
	index, err := readFrontendFile(r.root, dist.prefix+"index.html", 2<<20)
	if err != nil || frontendDigest(index) != m.Files["index.html"] || !bytes.Contains(index, []byte("</head>")) {
		return nil, errFrontendBundle
	}
	cache := NewHTMLCache()
	cache.SetBaseHTML(index)
	return &FrontendServer{
		distFS: dist, fileServer: http.FileServer(http.FS(dist)), baseHTML: index, cache: cache,
		settings: embedded.settings, overrideDir: embedded.overrideDir,
	}, nil
}

func (r *frontendReleases) load(embedded *FrontendServer) (*frontendView, error) {
	old := r.current.Load()
	data, err := readFrontendFile(r.root, "current.json", 4096)
	if errors.Is(err, fs.ErrNotExist) && old == nil {
		// Empty mount on first installation.
		return nil, nil
	}
	if err != nil {
		return old, err
	}
	if old.matches(data) {
		return old, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	// Another request may already have observed a newer pointer.
	old = r.current.Load()
	data, err = readFrontendFile(r.root, "current.json", 4096)
	if err != nil {
		return old, err
	}
	if old.matches(data) {
		return old, nil
	}
	var state struct {
		Active   frontendRef     `json:"active"`
		Previous frontendRef     `json:"previous"`
		Pending  json.RawMessage `json:"pending"`
		Expires  int64           `json:"expires"`
	}
	if json.Unmarshal(data, &state) != nil {
		return old, errFrontendBundle
	}
	// SIGKILL and host failure can bypass a publisher's exception handler.
	// Unconfirmed releases therefore have a bounded activation window.
	expired := len(state.Pending) > 0 && time.Now().Unix() >= state.Expires
	if expired {
		state.Active = state.Previous
		state.Expires = 0
	}
	server, err := r.open(state.Active, embedded)
	if err != nil {
		return old, err
	}
	next := &frontendView{state: string(data), version: state.Active.Version, server: server, expires: state.Expires}
	r.current.Store(next)
	return next, nil
}

func (r *frontendReleases) selectServer(c *gin.Context, embedded *FrontendServer) *FrontendServer {
	view, err := r.load(embedded)
	if err == nil {
		if view != nil {
			c.Header("X-Gavin-Frontend-Root", "mounted")
		} else if st, statErr := os.Stat(r.root); statErr == nil && st.IsDir() {
			c.Header("X-Gavin-Frontend-Root", "mounted")
		}
	} else {
		c.Header("X-Gavin-Frontend-Root", "unavailable")
	}
	if view != nil && view.server != nil {
		c.Header("X-Gavin-Frontend", view.version)
		return view.server
	}
	return embedded
}

func (r *frontendReleases) serveHistory(c *gin.Context, name string) {
	file, err := os.OpenInRoot(r.root, "immutable/"+name)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil || !st.Mode().IsRegular() {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", staticAssetsCacheControl)
	http.ServeContent(c.Writer, c.Request, path.Base(name), st.ModTime(), file)
	c.Abort()
}
