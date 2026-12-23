package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelQualityVisualReview(t *testing.T) {
	for _, tc := range []struct {
		mode      string
		wantCalls int
		status    string
	}{
		{"normal", 1, "normal"}, {"low", 3, "watch"}, {"repeat-failure", 2, "judge_failed"},
		{"render-error", 0, "render_failed"}, {"new-scale", 1, "baseline"}, {"wrong-group", 0, "judge_failed"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			q, job := qualityFixture()
			job.JudgeKeyID, job.JudgeModel, job.judgeGroup, job.scaleID = 22, "vision", 3, "current"
			job.scores = []int{91, 92, 93}
			job.history = []QualitySample{{Task: qualityVisualTask, ScaleID: job.scaleID, Status: "normal"}}
			if tc.mode == "new-scale" {
				job.history[0].ScaleID = "old"
			}
			if tc.mode == "wrong-group" {
				job.judgeGroup = 4
			}
			const photo = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/render" {
					if r.Header.Get("Authorization") != "" || r.Header.Get("Content-Type") != "image/svg+xml" {
						t.Error("unsafe render request")
					}
					if tc.mode == "render-error" {
						w.WriteHeader(422)
						return
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"first": photo, "frames": photo, "motion": true})
					return
				}
				calls++
				data, _ := io.ReadAll(r.Body)
				if r.Header.Get("Authorization") != "Bearer fixture" || strings.Count(string(data), "data:image/png;base64,") != 2 || strings.Contains(string(data), "test-drawing") {
					t.Error("unexpected judge request")
				}
				if tc.mode == "repeat-failure" && calls == 2 {
					w.WriteHeader(429)
					return
				}
				var req struct {
					Messages []struct{ Content json.RawMessage }
				}
				var prompt string
				if json.Unmarshal(data, &req) != nil || len(req.Messages) == 0 || json.Unmarshal(req.Messages[0].Content, &prompt) != nil {
					w.WriteHeader(400)
					return
				}
				var answer struct {
					Observations string                    `json:"observations"`
					Checklist    map[string]bool           `json:"checklist"`
					Scores       map[string]map[string]any `json:"scores"`
				}
				if json.Unmarshal([]byte(prompt[strings.LastIndex(prompt, "\n")+1:]), &answer) != nil {
					w.WriteHeader(400)
					return
				}
				answer.Observations = "轮辐和踏板转动"
				for k := range answer.Checklist {
					answer.Checklist[k] = true
				}
				rating := 3
				if tc.mode == "normal" {
					rating = 4
				}
				for _, v := range answer.Scores {
					v["score"] = rating
					v["reason"] = "动画可辨"
				}
				reply, _ := json.Marshal(answer)
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(reply)}}}})
			}))
			defer server.Close()
			q.client = server.Client()
			q.renderer = server.URL + "/render"
			q.endpoint = server.URL + "/chat"
			sample, msg := q.review(context.Background(), job, QualitySample{PreviewID: "saved", preview: "test-drawing"})
			sample.Task, sample.ScaleID = qualityVisualTask, job.scaleID
			hist, scores := recordQuality(job.history, job.scores, sample)
			require.Equal(t, tc.status, hist[0].Status, msg)
			require.Equal(t, tc.wantCalls, calls)
			require.Equal(t, "saved", hist[0].PreviewID)
			if strings.HasSuffix(tc.status, "failed") {
				require.Nil(t, hist[0].Score)
				require.Equal(t, job.scores, scores)
			}
			if tc.mode == "new-scale" {
				require.Equal(t, []int{60}, scores)
			}
			if tc.mode == "low" {
				require.Equal(t, job.scores, scores)
				require.Equal(t, 3, hist[0].Reviews)
			}
		})
	}
}
