package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const libraryScheme = "media-library:"

// Only the authenticated workbench supplies this resolver. Never pass URLs
// from the caller to it, or substitute tokens in prompts and other text.
type VideoReferenceResolver func(ctx context.Context, uid int64, id, kind string) (string, error)

var ErrVideoPrivateReference = infraerrors.New(http.StatusUnprocessableEntity, "VIDEO_PRIVATE_REFERENCE_UNAVAILABLE", "暂时无法引用此素材，请稍后再试或联系支持。")

func resolveVideoLibrary(ctx context.Context, uid int64, body []byte, resolve VideoReferenceResolver) ([]byte, error) {
	if !bytes.Contains(body, []byte(libraryScheme)) {
		return body, nil
	}
	var request map[string]any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if dec.Decode(&request) != nil {
		return nil, ErrVideoRequestInvalid
	}
	mapped := map[string]string{}
	field := func(obj map[string]any, name, kind string) error {
		id, ok := strings.CutPrefix(videoStringValue(obj[name]), libraryScheme)
		if !ok {
			return nil
		}
		if resolve == nil || uid <= 0 || len(id) != 32 || strings.Trim(id, "0123456789abcdef") != "" || len(mapped) >= 32 {
			return ErrVideoRequestInvalid
		}
		key := kind + ":" + id
		if mapped[key] == "" {
			value, err := resolve(ctx, uid, id, kind)
			if err != nil {
				return err
			}
			if !strings.HasPrefix(value, "https://") {
				return ErrVideoPrivateReference
			}
			mapped[key] = value
		}
		obj[name] = mapped[key]
		return nil
	}
	for _, name := range []string{"image_url", "start_frame_url", "end_frame_url"} {
		if err := field(request, name, "image"); err != nil {
			return nil, err
		}
	}
	g, _ := request["guidances"].(map[string]any)
	for _, list := range []string{"image_reference", "video_reference_base", "audio_reference"} {
		items, _ := g[list].([]any)
		for _, raw := range items {
			item, _ := raw.(map[string]any)
			for _, kind := range []string{"image", "video", "audio"} {
				media, _ := item[kind].(map[string]any)
				if err := field(media, "url", kind); err != nil {
					return nil, err
				}
			}
		}
	}
	if len(mapped) == 0 {
		return body, nil
	}
	return json.Marshal(request)
}

// Providers may echo their input in creation, status, or error payloads.
// Redact private object values before persistence, diagnostics or response.
func redactVideoLibrary(raw []byte) []byte {
	if !bytes.Contains(raw, []byte("media")) && !bytes.Contains(raw, []byte("X-Amz-")) {
		return raw
	}
	var data any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&data) != nil {
		if bytes.Contains(raw, []byte("X-Amz-")) {
			return nil
		}
		return raw
	}
	changed := false
	var visit func(any) any
	visit = func(v any) any {
		switch val := v.(type) {
		case map[string]any:
			for k, child := range val {
				val[k] = visit(child)
			}
		case []any:
			for i, child := range val {
				val[i] = visit(child)
			}
		case string:
			if strings.Contains(val, "/media/u") && strings.Contains(strings.ToLower(val), "x-amz-") {
				changed = true
				return "[private media]"
			}
		}
		return v
	}
	visit(data)
	if !changed {
		return raw
	}
	out, _ := json.Marshal(data)
	return out
}
