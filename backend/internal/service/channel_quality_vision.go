package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service/qualitysvg"
)

type qualityFrames struct {
	First  string `json:"first"`
	Frames string `json:"frames"`
	Motion *bool  `json:"motion"`
}

func qualityPNG(data string) bool {
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return false
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	return err == nil && cfg.Width > 0 && cfg.Width <= 4096 && cfg.Height > 0 && cfg.Height <= 4096
}

// The renderer only receives the SVG itself. It runs on an internal Docker
// network with no credentials, proxy, or access to the gateway's storage.
func (q *QualityMonitor) render(ctx context.Context, svg string) (qualityFrames, error) {
	ctx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	var result qualityFrames
	unavailable := errors.New("动画渲染服务不可用，请检查 quality-renderer")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.renderer, strings.NewReader(svg))
	if err != nil {
		return result, unavailable
	}
	req.Header.Set("Content-Type", "image/svg+xml")
	res, err := q.client.Do(req)
	if err != nil {
		return result, unavailable
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusUnprocessableEntity {
		return result, errors.New("动画为空白或含渲染器不支持的内容，已保留作品")
	}
	if res.StatusCode != http.StatusOK {
		return result, unavailable
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (8<<20)+1))
	if err != nil || len(data) > 8<<20 || json.Unmarshal(data, &result) != nil ||
		result.Motion == nil || !qualityPNG(result.First) || !qualityPNG(result.Frames) {
		return result, errors.New("渲染画面不完整，未请求评审模型")
	}
	return result, nil
}

// Use the same gateway and cost path as a normal multimodal chat request.
// Revalidate both enrollment and billing scope before every billable review.
func (q *QualityMonitor) judgeOnce(ctx context.Context, job qualityJob, body []byte, moving bool) (qualitysvg.Judgment, error) {
	var empty qualitysvg.Judgment
	ctx, cancel := context.WithTimeout(ctx, 100*time.Second)
	defer cancel()
	key, err := q.billingKey(ctx, job.owner, job.JudgeKeyID)
	if err != nil || *key.GroupID != job.judgeGroup {
		return empty, ErrQualityJudge
	}
	if _, err = q.resolve(ctx, job.owner, job.QualitySettings); err != nil || !q.selected(ctx, job) {
		return empty, errors.New("分组、计费密钥或巡检范围已变更，已停止评审")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.endpoint, bytes.NewReader(body))
	if err != nil {
		return empty, errors.New("本地评审网关不可用")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Lingqu-Quality-Review/1.0")
	req.Header.Set("Authorization", "Bearer "+key.Key)
	res, err := q.client.Do(req)
	if err != nil {
		return empty, errors.New("视觉评审请求失败或超时")
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return empty, fmt.Errorf("评审网关返回 HTTP %d，请检查评审密钥及模型是否支持多图", res.StatusCode)
	}
	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Finish string `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&result) != nil || len(result.Choices) == 0 ||
		(result.Choices[0].Finish != "" && result.Choices[0].Finish != "stop") {
		return empty, errors.New("视觉评审未返回完整结果")
	}
	return qualitysvg.ParseJudgment(result.Choices[0].Message.Content, moving)
}

func (q *QualityMonitor) review(ctx context.Context, job qualityJob, sample QualitySample) (QualitySample, string) {
	pictures, err := q.render(ctx, sample.preview)
	if err != nil {
		sample.Status = "render_failed"
		return sample, err.Error()
	}
	sample.Moving = pictures.Motion
	sample.HasFrames, sample.frames = true, pictures.Frames
	sample.Status = "judge_failed"
	body, err := qualitysvg.JudgeRequest(job.JudgeModel, pictures.First, pictures.Frames)
	if err != nil {
		return sample, err.Error()
	}
	first, err := q.judgeOnce(ctx, job, body, *pictures.Motion)
	if err != nil {
		return sample, err.Error()
	}
	sample.Reviews = 1
	accepted := first
	ref := qualityBaseline(job.scores)
	// Never pay for a repeat because the old static or HTML rubric scored
	// differently. Re-score the same rendered work, never regenerate it.
	if len(job.history) > 0 && job.history[0].Task == qualityVisualTask && job.history[0].ScaleID == job.scaleID &&
		ref != nil && *ref-float64(first.Score) >= qualityDrop {
		votes := []qualitysvg.Judgment{first}
		for len(votes) < 3 {
			next, err := q.judgeOnce(ctx, job, body, *pictures.Motion)
			if err != nil {
				return sample, "复评未完成，本次不计入趋势。" + err.Error()
			}
			sample.Reviews++
			votes = append(votes, next)
		}
		accepted = qualitysvg.CombineJudgments(votes)
	}
	sample.Status = ""
	sample.Score = &accepted.Score
	sample.Checks = accepted.Checks
	sample.Summary = accepted.Summary
	return sample, ""
}
