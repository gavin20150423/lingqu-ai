package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/release"
	"github.com/Wei-Shaw/sub2api/internal/service/qualitysvg"
	"github.com/google/uuid"
)

func newQualityMonitor(db *sql.DB, keys qualityKeyReader, monitor *ChannelMonitorV2Service, port int) *QualityMonitor {
	ctx, cancel := context.WithCancel(context.Background())
	q := &QualityMonitor{
		db: db, keys: keys, monitor: monitor, endpoint: fmt.Sprintf("http://127.0.0.1:%d/v1/chat/completions", port),
		renderer: "http://quality-renderer:8081/render",
		client: &http.Client{
			Transport:     &http.Transport{MaxIdleConnsPerHost: 1, IdleConnTimeout: 30 * time.Second},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Timeout:       5 * time.Minute,
		},
		wake: make(chan struct{}, 1), cancel: cancel, done: make(chan struct{}),
	}
	go q.loop(ctx)
	return q
}

func (q *QualityMonitor) Stop() {
	q.cancel()
	<-q.done
	q.client.CloseIdleConnections()
}

// Bound active work to one paid request per instance. Skip missed intervals
// instead of replaying a backlog, including after restarts.
func (q *QualityMonitor) loop(ctx context.Context) {
	defer close(q.done)
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-q.wake:
		case <-timer.C:
		}
		delay := 30 * time.Second
		if ran, err := q.runNext(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("channel quality job could not be processed", "kind", fmt.Sprintf("%T", err))
		} else if ran {
			delay = time.Second
		}
		timer.Reset(delay)
	}
}

type qualityJob struct {
	QualitySettings
	id, owner, generation int64
	judgeGroup            int64
	scaleID               string
	history               []QualitySample
	scores                []int
}

func (q *QualityMonitor) runNext(ctx context.Context) (bool, error) {
	if !release.ProcessTasks.Begin() {
		return false, nil
	}
	defer release.ProcessTasks.Done()
	claimCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if _, err := q.activeConfig(claimCtx); err != nil {
		if errors.Is(err, ErrChannelMonitorDisabled) {
			return false, nil
		}
		return false, err
	}
	// An atomic claim prevents duplicate charges across replicas. Advance the
	// schedule before sending and never automatically replay a manual run.
	var job qualityJob
	var history, scores []byte
	// Do not spend on a stale one-off request after downtime or a long pause
	// in V2 monitoring. A due periodic job remains eligible on the next tick.
	err := q.db.QueryRowContext(claimCtx, `WITH expired AS (
        UPDATE channel_quality_plans SET queued_at=NULL, last_error='手动巡检等待超过 10 分钟，已取消'
        WHERE queued_at < now()-interval '10 minutes'
    ), due AS (
        SELECT id FROM channel_quality_plans
        WHERE participating AND ((enabled AND next_run_at<=now() AND queued_at IS NULL) OR queued_at >= now()-interval '10 minutes')
            AND (lease_until IS NULL OR lease_until<=now())
        ORDER BY queued_at NULLS LAST, next_run_at, id
        FOR UPDATE SKIP LOCKED LIMIT 1
    ) UPDATE channel_quality_plans p SET lease_until=now()+interval '12 minutes', generation=generation+1, queued_at=NULL,
        next_run_at=CASE WHEN enabled THEN now()+interval_minutes*interval '1 minute' END
        FROM due WHERE p.id=due.id RETURNING p.id,owner_id,group_id,api_key_id,model,published,generation,history,reference_scores,
        judge_key_id,judge_model,judge_group_id,scale_id::text`).
		Scan(&job.id, &job.owner, &job.GroupID, &job.KeyID, &job.Model, &job.Published, &job.generation, &history, &scores,
			&job.JudgeKeyID, &job.JudgeModel, &job.judgeGroup, &job.scaleID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err = json.Unmarshal(history, &job.history); err != nil {
		return false, err
	}
	if err = json.Unmarshal(scores, &job.scores); err != nil {
		return false, err
	}
	runCtx, end := context.WithTimeout(ctx, 11*time.Minute)
	defer end()
	sample, message := q.probe(runCtx, job)
	if message == ErrQualityExcluded.Error() {
		// Deselected while resolving the key. No request was made.
		_, err = q.db.ExecContext(runCtx, "UPDATE channel_quality_plans SET lease_until=NULL WHERE id=$1 AND generation=$2", job.id, job.generation)
		return true, err
	}
	sample.CheckedAt = time.Now().UTC()
	sample.Task = qualityVisualTask
	sample.ScaleID = job.scaleID
	job.history, job.scores = recordQuality(job.history, job.scores, sample)
	history, err = json.Marshal(job.history)
	if err != nil {
		return true, err
	}
	scores, err = json.Marshal(job.scores)
	if err != nil {
		return true, err
	}
	newImages := map[string]string{}
	if sample.PreviewID != "" {
		newImages[sample.PreviewID] = sample.preview
		if sample.HasFrames {
			newImages["frames:"+sample.PreviewID] = sample.frames
		}
	}
	images, err := json.Marshal(newImages)
	if err != nil {
		return true, err
	}
	finishCtx, stop := context.WithTimeout(ctx, 6*time.Second)
	defer stop()
	// Evict each image with its sample, including when a failed run enters
	// the 12-entry window. Neither the claim nor list queries read image data.
	_, err = q.db.ExecContext(finishCtx, `UPDATE channel_quality_plans SET lease_until=NULL,history=$3::jsonb,reference_scores=$4::jsonb,last_error=$5,
        previews=COALESCE((SELECT jsonb_object_agg(pic.key,pic.value)
            FROM jsonb_each(previews || $9::jsonb) AS pic
            WHERE EXISTS (SELECT 1 FROM jsonb_array_elements($3::jsonb) AS item
                WHERE pic.key = item->>'preview_id' OR pic.key = 'frames:' || (item->>'preview_id'))), '{}'::jsonb)
        WHERE id=$1 AND generation=$2 AND api_key_id=$6 AND group_id=$7 AND model=$8`,
		job.id, job.generation, string(history), string(scores), message, job.KeyID, job.GroupID, job.Model, string(images))
	return true, err
}

func (q *QualityMonitor) probe(ctx context.Context, job qualityJob) (QualitySample, string) {
	failed := QualitySample{Status: "failed"}
	key, err := q.resolve(ctx, job.owner, job.QualitySettings)
	if err != nil {
		if errors.Is(err, ErrQualityKey) || errors.Is(err, ErrQualityScope) {
			return failed, err.Error()
		}
		return failed, "未能确认监控配置，已跳过请求"
	}
	// Use ordinary gateway auth, group routing, rate limits and billing. The
	// destination and prompt are fixed; no user-supplied URL or headers.
	body, err := json.Marshal(map[string]any{"model": job.Model, "stream": false,
		"messages": []map[string]string{{"role": "user", "content": qualitysvg.Prompt}}})
	if err != nil {
		return failed, "生成巡检请求失败"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.endpoint, bytes.NewReader(body))
	if err != nil {
		return failed, "本地网关地址不可用"
	}
	req.Header.Set("Authorization", "Bearer "+key.Key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Lingqu-Quality/1.0")
	if !q.selected(ctx, job) {
		return failed, ErrQualityExcluded.Error()
	}
	resp, err := q.client.Do(req)
	if err != nil {
		return failed, "网关请求失败或超时"
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return failed, fmt.Sprintf("网关返回 HTTP %d", resp.StatusCode)
	}
	var answer struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Finish string `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&answer) != nil || len(answer.Choices) == 0 {
		return failed, "未收到对话结果"
	}
	if answer.Choices[0].Finish == "length" {
		return QualitySample{Status: "invalid"}, "上游截断了输出，未评分"
	}
	result, err := qualitysvg.EvaluateAnimation(answer.Choices[0].Message.Content)
	if err != nil {
		return QualitySample{Status: "invalid"}, err.Error()
	}
	sample := QualitySample{Status: "unscored", Motion: result.Motion, PreviewID: uuid.NewString(), preview: result.Document}
	if job.JudgeKeyID == 0 {
		return sample, ""
	}
	return q.review(ctx, job, sample)
}

func (q *QualityMonitor) selected(ctx context.Context, job qualityJob) bool {
	if job.generation == 0 {
		return true // isolated probe without a claimed plan
	}
	var selected bool
	err := q.db.QueryRowContext(ctx, `SELECT participating FROM channel_quality_plans
		WHERE id=$1 AND generation=$2 AND owner_id=$3 AND group_id=$4 AND lease_until>now()`,
		job.id, job.generation, job.owner, job.GroupID).Scan(&selected)
	return err == nil && selected
}
