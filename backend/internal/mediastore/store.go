// Package mediastore persists opaque, private objects. The caller must authorize
// the user, resolve the key from its own database and enforce quotas before I/O.
package mediastore

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Store never returns an object URL. For Open, length is the number of bytes
// requested, or -1 for the remainder. Close the returned body even on cancel.
// Call Validate before persisting uploads. Keys are server-generated and immutable.
type Store interface {
	Put(ctx context.Context, key string, src io.Reader, size int64, contentType string) error
	Open(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
	Backend() string
}

var (
	ErrInvalidMedia = errors.New("invalid or unsupported media")
	ErrInvalidKey   = errors.New("invalid private media key")
	ErrInvalidRange = errors.New("invalid private media byte range")
	ErrStorage      = errors.New("private media storage unavailable")
	keyPattern      = regexp.MustCompile("^u[1-9][0-9]{0,18}/[0-9a-f]{32}$")
)

func NewFromEnv() (Store, error) {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("MEDIA_STORAGE"))) {
	case "", "local":
		return NewLocalFromEnv()
	case "tos":
		return newTOSFromEnv()
	default:
		return nil, errors.New("MEDIA_STORAGE must be local or tos")
	}
}

// NewLocalFromEnv allows read/delete of existing local assets after switching
// new uploads to TOS. Backends are recorded per asset, never guessed on error.
func NewLocalFromEnv() (Store, error) {
	dir := strings.TrimSpace(os.Getenv("MEDIA_LOCAL_DIR"))
	if dir == "" {
		data := strings.TrimSpace(os.Getenv("DATA_DIR"))
		if data == "" {
			data = "./data"
		}
		dir = filepath.Join(data, "private-media")
	}
	dir, err := filepath.Abs(dir)
	if err != nil || dir == filepath.Dir(dir) {
		return nil, errors.New("invalid MEDIA_LOCAL_DIR")
	}
	if err = os.MkdirAll(dir, 0700); err != nil { //nolint:gosec // G703: operator-configured absolute storage directory only, no request or object data.
		return nil, ErrStorage
	}
	st, err := os.Lstat(dir) //nolint:gosec // G703: inspect that same configured directory without following a final symlink.
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, ErrStorage
	}
	// Resolve the file identity while the configured path is known to be a
	// directory. On Windows Lstat may defer fetching the file ID until SameFile.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, ErrStorage
	}
	defer func() { _ = root.Close() }()
	identity, err := root.Stat(".")
	if err != nil || !os.SameFile(st, identity) {
		return nil, ErrStorage
	}
	return &localStore{dir: dir, identity: identity}, nil
}

func checkRange(offset, length int64) error {
	if offset < 0 || length == 0 || length < -1 || (length > 0 && offset > math.MaxInt64-length) {
		return ErrInvalidRange
	}
	return nil
}

func checkPut(key string, src io.Reader, size int64, typ string) error {
	if !keyPattern.MatchString(key) {
		return ErrInvalidKey
	}
	if size <= 0 || size == math.MaxInt64 || src == nil || allowed[typ] == "" {
		return ErrInvalidMedia
	}
	return nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func copyExact(ctx context.Context, dst io.Writer, src io.Reader, size int64) error {
	n, err := io.Copy(dst, io.LimitReader(contextReader{ctx, src}, size+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrStorage
	}
	if n != size {
		return ErrInvalidMedia
	}
	return ctx.Err()
}

type rangeBody struct {
	io.Reader
	io.Closer
}

func body(ctx context.Context, reader io.Reader, closer io.Closer, length int64) io.ReadCloser {
	return &rangeBody{contextReader{ctx, io.LimitReader(reader, length)}, closer}
}

type localStore struct {
	dir      string
	identity os.FileInfo
}

func (*localStore) Backend() string { return "local" }

func (s *localStore) userRoot(ctx context.Context, key string, create bool) (*os.Root, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if !keyPattern.MatchString(key) {
		return nil, "", ErrInvalidKey
	}
	user, name, _ := strings.Cut(key, "/")
	base, err := os.OpenRoot(s.dir)
	if err != nil {
		return nil, "", ErrStorage
	}
	defer func() { _ = base.Close() }()
	// Reject replacement of the configured directory between initialization and I/O.
	opened, err := base.Stat(".")
	if err != nil || !os.SameFile(s.identity, opened) {
		return nil, "", ErrStorage
	}
	if create {
		if err = base.Mkdir(user, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, "", ErrStorage
		}
	}
	info, err := base.Lstat(user)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", os.ErrNotExist
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, "", ErrStorage
	}
	root, err := base.OpenRoot(user)
	if err != nil {
		return nil, "", ErrStorage
	}
	return root, name, nil
}

func (s *localStore) Put(ctx context.Context, key string, src io.Reader, size int64, typ string) error {
	if err := checkPut(key, src, size, typ); err != nil {
		return err
	}
	root, name, err := s.userRoot(ctx, key, true)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	tmp := "." + name + ".part"
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return ErrStorage
	}
	defer func() {
		if err := root.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("private media temporary object cleanup failed")
		}
	}()
	err = copyExact(ctx, f, src, size)
	if err == nil && f.Sync() != nil {
		err = ErrStorage
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return ErrStorage
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	// Link publishes a complete object with create-only semantics.
	if err = root.Link(tmp, name); err != nil {
		if errors.Is(err, os.ErrExist) {
			return os.ErrExist
		}
		return ErrStorage
	}
	return nil
}

func (s *localStore) Open(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error) {
	if err := checkRange(offset, length); err != nil {
		return nil, err
	}
	root, name, err := s.userRoot(ctx, key, false)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, ErrStorage
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, ErrStorage
	}
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		_ = f.Close()
		return nil, ErrStorage
	}
	if offset >= actual.Size() || length > actual.Size()-offset {
		_ = f.Close()
		return nil, ErrInvalidRange
	}
	if length < 0 {
		length = actual.Size() - offset
	}
	return body(ctx, io.NewSectionReader(f, offset, length), f, length), nil
}

func (s *localStore) Delete(ctx context.Context, key string) error {
	root, name, err := s.userRoot(ctx, key, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err = root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrStorage
	}
	return nil
}
