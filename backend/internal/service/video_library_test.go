package service

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestVideoLibraryBindings(t *testing.T) {
	id := strings.Repeat("a", 32)
	uri := "media-library:" + id
	raw := []byte(`{"model":"test","prompt":"keep ` + uri + `","start_frame_url":"` + uri + `","guidances":{"video_reference_base":[{"video":{"url":"` + uri + `"}}],"audio_reference":[{"audio":{"url":"` + uri + `"}}]}}`)
	const fake = "https://test.invalid/media/u1/example?X-Amz-Signature=test"
	ctx := context.Background()
	var kinds []string
	mapper := func(_ context.Context, uid int64, v, kind string) (string, error) {
		if v != id || uid != 77 {
			return "", ErrVideoResourceNotFound
		}
		kinds = append(kinds, kind)
		return fake, nil
	}
	for _, sample := range []struct {
		uid     int64
		resolve VideoReferenceResolver
		body    []byte
	}{{77, nil, raw}, {81, mapper, raw}, {77, mapper, bytes.ReplaceAll(raw, []byte(id), []byte("../bad"))}} {
		if _, err := resolveVideoLibrary(ctx, sample.uid, sample.body, sample.resolve); err == nil {
			t.Fatal("untrusted reference accepted")
		}
	}
	got, err := resolveVideoLibrary(ctx, 77, raw, mapper)
	if err != nil || strings.Join(kinds, ",") != "image,video,audio" || bytes.Count(got, []byte(fake)) != 3 || !bytes.Contains(got, []byte("keep "+uri)) {
		t.Fatal("missing reference or prompt modified")
	}
	clean := redactVideoLibrary(got)
	if bytes.Contains(clean, []byte("Signature")) || !json.Valid(clean) {
		t.Fatal("signed URL echoed")
	}
	if _, err := resolveVideoLibrary(ctx, 77, []byte(`{"prompt":"plain `+uri+`"}`), nil); err != nil {
		t.Fatal(err)
	}
}

func TestVideoLibraryCanonicalRequest(t *testing.T) {
	raw := []byte(`{"model":"example","prompt":"demo","duration":5,"start_frame_url":"media-library:0123456789abcdef0123456789abcdef"}`)
	s := new(XiaoVideoService)
	body, _, hash, _, err := s.rewriteGenerationRequest(context.Background(), VideoOwner{UserID: 4}, raw)
	if err != nil || hash == "" || !bytes.Contains(body, []byte("media-library:")) {
		t.Fatalf("canonical form lost reference %v", err)
	}
}
