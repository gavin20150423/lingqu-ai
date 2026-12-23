// Package transport connects the existing SubPilot client to a private HTTP
// handler in this process, retaining protocol validation, response headers and
// context cancellation without exposing a listening port.
package transport

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"time"
)

type Local struct {
	Handler        http.Handler
	DispatchSecret string
	Trial          bool
}

func (l Local) RoundTrip(req *http.Request) (resp *http.Response, err error) {
	if req.Body != nil {
		defer func() { _ = req.Body.Close() }()
	}
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	if l.Handler == nil {
		return nil, errors.New("pilot not ready")
	}
	// Never let a panic from optional management code escape a report worker.
	defer func() {
		if recover() != nil {
			resp = nil
			err = errors.New("pilot handler failed")
		}
	}()
	r := req.Clone(req.Context())
	r.RequestURI = r.URL.RequestURI()
	r.Header.Del("X-SubPilot-Isolated-Trial")
	if strings.HasPrefix(r.URL.Path, "/v1/dispatch/") {
		if l.Trial {
			r.Header.Set("X-SubPilot-Isolated-Trial", "1")
		}
		if l.DispatchSecret != "" && r.Method == http.MethodPost {
			body, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
			if err != nil || len(body) > 1<<20 {
				return nil, errors.New("invalid dispatch body")
			}
			timestamp := strconv.FormatInt(time.Now().Unix(), 10)
			mac := hmac.New(sha256.New, []byte(l.DispatchSecret))
			_, _ = mac.Write([]byte(timestamp + "\n"))
			_, _ = mac.Write(body)
			r.Header.Set("X-SubPilot-Timestamp", timestamp)
			r.Header.Set("X-SubPilot-Signature", hex.EncodeToString(mac.Sum(nil)))
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
	}
	recorder := httptest.NewRecorder()
	l.Handler.ServeHTTP(recorder, r)
	resp = recorder.Result()
	resp.Request = req
	return resp, nil
}
