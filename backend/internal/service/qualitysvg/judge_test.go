package qualitysvg

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestJudgeRequestOnlyIncludesRenderedViews(t *testing.T) {
	body, err := JudgeRequest("vision", "Zmlyc3Q=", "ZnJhbWVz")
	if err != nil {
		t.Fatal(err)
	}
	var request struct {
		Model    string `json:"model"`
		Stream   *bool  `json:"stream"`
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err = json.Unmarshal(body, &request); err != nil {
		t.Fatal(err)
	}
	if request.Model != "vision" || request.Stream == nil || *request.Stream || len(request.Messages) != 2 ||
		request.Messages[0].Role != "system" || request.Messages[1].Role != "user" {
		t.Fatal("unexpected judge request")
	}
	for _, forbidden := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens", "image/svg+xml"} {
		if strings.Contains(string(body), forbidden) {
			t.Fatalf("unexpected %s in request", forbidden)
		}
	}
	var parts []struct {
		Type string `json:"type"`
		URL  struct {
			Value string `json:"url"`
		} `json:"image_url"`
	}
	if err = json.Unmarshal(request.Messages[1].Content, &parts); err != nil || len(parts) != 3 ||
		parts[0].Type != "text" || parts[1].Type != "image_url" || parts[2].Type != "image_url" ||
		parts[1].URL.Value != "data:image/png;base64,Zmlyc3Q=" || parts[2].URL.Value != "data:image/png;base64,ZnJhbWVz" {
		t.Fatal("expected first frame followed by contact sheet")
	}
}

func reviewJSON(t *testing.T, score int, failed ...string) string {
	t.Helper()
	checklist := make(map[string]bool)
	for _, entry := range visibleFeatures {
		checklist[entry.key] = true
	}
	for _, key := range failed {
		checklist[key] = false
	}
	scores := map[string]any{}
	for _, d := range dimensions {
		for _, k := range d.keys {
			scores[k] = map[string]any{"score": score, "reason": fmt.Sprintf("依据%d", score)}
		}
	}
	if len(checklist) != 24 || len(scores) != 7 {
		t.Fatal("rubric must have 24 distinct checks and seven input ratings")
	}
	out, err := json.Marshal(map[string]any{
		"observations": fmt.Sprintf("观察%d", score), "checklist": checklist, "scores": scores, "overall": 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestParseJudgmentWeightsAndCaps(t *testing.T) {
	for _, tc := range []struct {
		feature string
		total   int
	}{
		{"", 100},
		{"pelican_identifiable", 85},
		{"bicycle_identifiable", 85},
		{"pelican_mounted", 88},
		{"subjects_fully_in_frame", 96},
		{"no_detached_parts", 94},
		{"no_major_artifacts", 94},
		{"motion_visible", 84},
		{"parts_stay_attached_in_motion", 86},
	} {
		var failed []string
		if tc.feature != "" {
			failed = append(failed, tc.feature)
		}
		result, err := ParseJudgment("```json\n"+reviewJSON(t, 5, failed...)+"\n```", true)
		if err != nil || result.Score != tc.total || len(result.Checks) != 6 {
			t.Errorf("failed check %q, expected %d, got %#v, %v", tc.feature, tc.total, result, err)
			continue
		}
		for i, max := range []int{15, 20, 20, 20, 15, 10} {
			c := result.Checks[i]
			if c.Max != max || c.Earned > max || c.Reason == "" {
				t.Errorf("unexpected breakdown %#v", c)
			}
		}
	}
	static, err := ParseJudgment(reviewJSON(t, 5), false)
	if err != nil || static.Score != 80 || static.Checks[3].Earned != 0 || !strings.Contains(static.Checks[3].Reason, "未检测到运动") {
		t.Fatalf("identical frames must override the model's claim of motion: %#v, %v", static, err)
	}
}

func TestParseJudgmentRejectsIncompleteEvidence(t *testing.T) {
	good := reviewJSON(t, 4)
	for _, bad := range []string{
		"not JSON", "null", good + good, reviewJSON(t, 6), reviewJSON(t, -1),
		strings.Replace(good, "pelican_eye", "unknown", 1),
		strings.Replace(good, "true", "null", 1),
		strings.Replace(good, "true", "1", 1),
		strings.Replace(good, "prompt_fidelity", "unrelated", 1),
		strings.Replace(good, `"score":4`, `"score":null`, 1),
		strings.Replace(good, `"score":4`, `"score":true`, 1),
		strings.Replace(good, "依据4", " ", 1),
		strings.Replace(good, "观察4", "", 1),
	} {
		if _, err := ParseJudgment(bad, true); err == nil {
			t.Errorf("accepted malformed result: %s", bad)
		}
	}
}

func TestCombineJudgmentsRepresentativeAndTotal(t *testing.T) {
	var items []Judgment
	for _, score := range []int{2, 5, 3} {
		j, err := ParseJudgment(reviewJSON(t, score), true)
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, j)
	}
	got := CombineJudgments(items)
	if got.Score != 67 || got.Summary != "观察3" {
		t.Fatalf("expected 67 and the closest review's observations: %#v", got)
	}
	sum := 0
	for _, c := range got.Checks {
		if !strings.Contains(c.Reason, "依据3") {
			t.Errorf("reason from a different review: %#v", c)
		}
		sum += c.Earned
	}
	if sum != got.Score || items[2].Checks[1].Earned != 12 {
		t.Fatal("breakdown does not add up or original review was overwritten")
	}
}
