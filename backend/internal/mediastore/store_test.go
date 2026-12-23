package mediastore

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testKey = "u123/0123456789abcdef0123456789abcdef"

func readObject(t *testing.T, s Store, offset, length int64, want string) {
	t.Helper()
	rc, err := s.Open(t.Context(), testKey, offset, length)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(rc)
	if closeErr := rc.Close(); closeErr != nil {
		t.Error(closeErr)
	}
	if err != nil || string(b) != want {
		t.Fatalf("read %q, err=%v, want %q", b, err, want)
	}
}

func local(t *testing.T) Store {
	t.Helper()
	t.Setenv("MEDIA_STORAGE", "")
	t.Setenv("MEDIA_LOCAL_DIR", t.TempDir())
	s, err := NewFromEnv()
	if err != nil || s.Backend() != "local" {
		t.Fatalf("local setup: %v", err)
	}
	return s
}

func TestLocalLifecycleAndSwitch(t *testing.T) {
	s := local(t)
	ctx := t.Context()
	put := func(b string) error { return s.Put(ctx, testKey, strings.NewReader(b), 5, "video/mp4") }
	if err := put("abcde"); err != nil {
		t.Fatal(err)
	}
	if err := put("other"); !errors.Is(err, os.ErrExist) {
		t.Errorf("overwrite: %v", err)
	}
	readObject(t, s, 0, -1, "abcde")
	readObject(t, s, 1, 3, "bcd")
	readObject(t, s, 4, -1, "e")
	for _, r := range [][2]int64{{-1, 3}, {0, -2}, {0, 0}, {4, 2}, {5, -1}, {math.MaxInt64, 2}} {
		if _, err := s.Open(ctx, testKey, r[0], r[1]); !errors.Is(err, ErrInvalidRange) {
			t.Errorf("range %v: %v", r, err)
		}
	}
	t.Setenv("MEDIA_STORAGE", "tos")
	old, err := NewLocalFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	readObject(t, old, 2, 3, "cde")
	for range 2 {
		if err := old.Delete(ctx, testKey); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Open(ctx, testKey, 0, -1); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("removed: %v", err)
	}
}

func TestLocalRejectsInvalidOperations(t *testing.T) {
	s := local(t)
	ctx := t.Context()
	for _, k := range []string{"", "u123/../" + testKey, "../" + testKey, "u123\\abc", testKey + "/file", "/tmp/" + testKey, testKey + ".png", strings.ToUpper(testKey)} {
		if err := s.Put(ctx, k, strings.NewReader("abc"), 3, "image/png"); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("put %q: %v", k, err)
		}
		if _, err := s.Open(ctx, k, 0, -1); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("open %q: %v", k, err)
		}
		if err := s.Delete(ctx, k); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("delete %q: %v", k, err)
		}
	}
	for _, tc := range []struct {
		size int64
		mime string
	}{{0, "image/gif"}, {2, "image/png"}, {6, "audio/wav"}, {3, "text/html"}, {3, "image/svg+xml"}} {
		if err := s.Put(ctx, testKey, strings.NewReader("abc"), tc.size, tc.mime); !errors.Is(err, ErrInvalidMedia) {
			t.Errorf("put %+v: %v", tc, err)
		}
	}
	if _, err := s.Open(ctx, testKey, 0, -1); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("published incomplete upload: %v", err)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.Put(stopped, testKey, strings.NewReader("abc"), 3, "image/jpeg"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancel: %v", err)
	}
}

func TestLocalRejectsSymlink(t *testing.T) {
	s := local(t)
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(os.Getenv("MEDIA_LOCAL_DIR"), "u123")); err != nil {
		t.Skip("directory symlinks unavailable")
	}
	if err := s.Put(t.Context(), testKey, strings.NewReader("abc"), 3, "image/png"); err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestLocalRejectsReplacedStorageDirectory(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "media")
	t.Setenv("MEDIA_LOCAL_DIR", dir)
	s, err := NewLocalFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, filepath.Join(parent, "old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(t.Context(), testKey, strings.NewReader("abc"), 3, "image/png"); !errors.Is(err, ErrStorage) {
		t.Fatalf("write to replacement directory: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected files in replacement directory: %v, %v", entries, err)
	}
}
