package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Wei-Shaw/sub2api/internal/service/qualitysvg"
)

// Quality plans are opt-in active measurements. They never write scheduler
// scores, IQ verdicts or passive monitor aggregates.
type QualitySettings struct {
	GroupID     int64  `json:"group_id"`
	KeyID       int64  `json:"api_key_id"`
	Model       string `json:"model"`
	JudgeKeyID  int64  `json:"judge_key_id"`
	JudgeModel  string `json:"judge_model"`
	Interval    int    `json:"interval_minutes"`
	Enabled     bool   `json:"enabled"`
	Published   bool   `json:"published"`
	Confirm     bool   `json:"confirm_cost,omitempty"`
	Participate *bool  `json:"participate,omitempty"`
}

const qualityHistoryLimit = 12
const qualityVisualTask = "pelican-svg-vision-v1"
const qualityDrop = 15

type QualitySample struct {
	CheckedAt time.Time          `json:"checked_at"`
	Score     *int               `json:"score"`
	Status    string             `json:"status"`
	Checks    []qualitysvg.Check `json:"checks,omitempty"`
	PreviewID string             `json:"preview_id,omitempty"`
	Task      string             `json:"task,omitempty"`
	Motion    string             `json:"motion,omitempty"`
	Moving    *bool              `json:"moving,omitempty"`
	HasFrames bool               `json:"has_frames,omitempty"`
	ScaleID   string             `json:"scale_id,omitempty"`
	Reviews   int                `json:"reviews,omitempty"`
	Summary   string             `json:"summary,omitempty"`
	preview   string             // Image and source are fetched on demand, never in the plan list.
	frames    string             // The time-labelled PNG sent to the reviewer.
}

type QualityReport struct {
	ScaleID   string          `json:"scale_id,omitempty"`
	GroupID   int64           `json:"group_id"`
	GroupName string          `json:"group_name"`
	Model     string          `json:"model"`
	Status    string          `json:"status"`
	Baseline  *float64        `json:"baseline"`
	History   []QualitySample `json:"history"`
}

type QualityPlan struct {
	QualityReport
	ID            int64      `json:"id"`
	KeyID         int64      `json:"api_key_id"`
	JudgeKeyID    int64      `json:"judge_key_id"`
	JudgeModel    string     `json:"judge_model"`
	Interval      int        `json:"interval_minutes"`
	Enabled       bool       `json:"enabled"`
	Published     bool       `json:"published"`
	CanEdit       bool       `json:"can_edit"`
	Participating bool       `json:"participating"`
	Running       bool       `json:"running"`
	Next          *time.Time `json:"next_run_at"`
	LastError     string     `json:"last_error"`
}

type qualityKeyReader interface {
	GetByID(context.Context, int64) (*APIKey, error)
}

type QualityMonitor struct {
	db       *sql.DB
	keys     qualityKeyReader
	monitor  *ChannelMonitorV2Service
	client   *http.Client
	endpoint string
	renderer string
	wake     chan struct{}
	cancel   context.CancelFunc
	done     chan struct{}
}

// Use the preceding accepted scores, never the sample being checked.
// Hold the reference during a drop so a sustained regression cannot silently
// become the new normal. Failed/invalid calls break a streak but are not zeros.
func qualityBaseline(scores []int) *float64 {
	if len(scores) < 3 {
		return nil
	}
	ordered := slices.Clone(scores)
	slices.Sort(ordered)
	mid := len(ordered) / 2
	value := float64(ordered[mid]+ordered[(len(ordered)-1)/2]) / 2
	return &value
}

func recordQuality(history []QualitySample, scores []int, sample QualitySample) ([]QualitySample, []int) {
	// Keep old drawings in the timeline, but never compare two different prompts.
	newTask := len(history) > 0 && (history[0].Task != sample.Task || history[0].ScaleID != sample.ScaleID)
	if newTask {
		scores = nil
	}
	if sample.Score != nil {
		ref := qualityBaseline(scores)
		sample.Status = "normal"
		if ref == nil {
			sample.Status = "baseline"
		}
		if ref != nil && *ref-float64(*sample.Score) >= qualityDrop {
			sample.Status = "watch"
			if !newTask && len(history) > 0 && (history[0].Status == "watch" || history[0].Status == "decline") {
				sample.Status = "decline"
			}
		} else {
			scores = append([]int{*sample.Score}, scores[:min(len(scores), 6)]...)
		}
	}
	return append([]QualitySample{sample}, history[:min(len(history), qualityHistoryLimit-1)]...), scores
}

// Only an explicit choice to publish can expose a report. The public query
// additionally enforces the monitor's group, platform and model visibility.
func qualityInScope(cfg *ChannelMonitorV2Config, id int64, platform, model string, public bool) bool {
	if cfg == nil || !cfg.Enabled || (len(cfg.GroupIDs) > 0 && !slices.Contains(cfg.GroupIDs, id)) {
		return false
	}
	for _, p := range cfg.Platforms {
		if p.Enabled && strings.EqualFold(p.Platform, platform) {
			return !public || len(p.Models) == 0 || slices.Contains(p.Models, model)
		}
	}
	return false
}

func (q *QualityMonitor) activeConfig(ctx context.Context) (*ChannelMonitorV2Config, error) {
	if q.monitor.settings == nil || !q.monitor.settings.GetChannelMonitorRuntime(ctx).PassiveAggregationAllowed() {
		return nil, ErrChannelMonitorDisabled
	}
	return q.monitor.getEnabledConfig(ctx)
}

func (q *QualityMonitor) Plans(ctx context.Context, viewer int64, allowed []int64, public bool) ([]QualityPlan, error) {
	plans := []QualityPlan{}
	var cfg *ChannelMonitorV2Config
	if public {
		if len(allowed) == 0 {
			return plans, nil
		}
		var err error
		cfg, err = q.activeConfig(ctx)
		if err != nil {
			return nil, err
		}
	}
	rows, err := q.db.QueryContext(ctx, `SELECT p.id, p.owner_id, p.api_key_id, p.group_id, g.name, g.platform, p.model, p.interval_minutes,
        p.enabled,p.published,p.next_run_at, (p.queued_at IS NOT NULL OR COALESCE(p.lease_until>now(),false)),
        p.history,p.reference_scores,p.last_error,p.participating,p.judge_key_id,p.judge_model,p.scale_id::text
        FROM channel_quality_plans p JOIN groups g ON p.group_id=g.id
        WHERE NOT $1 OR (p.published AND g.deleted_at IS NULL AND g.status='active')
        ORDER BY g.name,p.model`, public)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var owner int64
		var platform string
		var history, reference []byte
		var plan QualityPlan
		if err := rows.Scan(&plan.ID, &owner, &plan.KeyID, &plan.GroupID, &plan.GroupName, &platform, &plan.Model, &plan.Interval,
			&plan.Enabled, &plan.Published, &plan.Next, &plan.Running, &history, &reference, &plan.LastError, &plan.Participating,
			&plan.JudgeKeyID, &plan.JudgeModel, &plan.ScaleID); err != nil {
			return nil, err
		}
		if public && (!slices.Contains(allowed, plan.GroupID) || !qualityInScope(cfg, plan.GroupID, platform, plan.Model, true)) {
			continue
		}
		var scores []int
		if err := json.Unmarshal(history, &plan.History); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(reference, &scores); err != nil {
			return nil, err
		}
		plan.CanEdit = owner == viewer
		if !plan.CanEdit {
			plan.JudgeKeyID, plan.JudgeModel = 0, ""
		}
		plan.Status = "pending"
		if len(plan.History) > 0 && plan.History[0].Task == qualityVisualTask && plan.History[0].ScaleID == plan.ScaleID {
			plan.Baseline = qualityBaseline(scores)
			plan.Status = plan.History[0].Status
			if time.Since(plan.History[0].CheckedAt) > time.Duration(2*plan.Interval+5)*time.Minute {
				plan.Status = "stale"
			}
		}
		plans = append(plans, plan)
	}
	return plans, rows.Err()
}

// The user endpoint cannot serialize key IDs, plan details or diagnostic errors.
func (q *QualityMonitor) PublicReports(ctx context.Context, allowed []int64) ([]QualityReport, error) {
	plans, err := q.Plans(ctx, 0, allowed, true)
	if err != nil {
		return nil, err
	}
	result := make([]QualityReport, 0, len(plans))
	for _, plan := range plans {
		if len(plan.History) == 0 {
			continue
		}
		for i := range plan.History {
			if plan.History[i].Task != qualityVisualTask {
				plan.History[i].Checks = nil
			}
		}
		result = append(result, plan.QualityReport)
	}
	return result, nil
}

var (
	ErrQualityInput    = errors.New("请核对分组、密钥、模型和巡检间隔（30 至 10080 分钟）")
	ErrQualityCost     = errors.New("请先确认巡检会使用所选密钥并正常计费")
	ErrQualityKey      = errors.New("请选择本人在该分组下有效的计费密钥")
	ErrQualityJudge    = errors.New("请选择本人有效的评审密钥和支持多图输入的评审模型")
	ErrQualityScope    = errors.New("请在 V2 中启用该分组和平台，公开时还需符合模型展示范围")
	ErrQualityConflict = errors.New("同一分组和模型只能有一个巡检计划")
	ErrQualityBusy     = errors.New("计划不存在、归属已变或正在巡检，请刷新后重试")
	ErrQualityExcluded = errors.New("该分组未勾选参与巡检，请先勾选分组")
	ErrQualityPreview  = errors.New("本次巡检暂无可查看的图片，或记录已过期")
)

func (q *QualityMonitor) billingKey(ctx context.Context, owner, id int64) (*APIKey, error) {
	k, err := q.keys.GetByID(ctx, id)
	if err != nil || k == nil || k.ID != id || k.Key == "" || k.UserID != owner || k.GroupID == nil ||
		k.User == nil || !k.User.IsAdmin() || !k.User.IsActive() || k.Group == nil || !k.Group.IsActive() ||
		!k.IsActive() || k.IsExpired() || k.IsQuotaExhausted() {
		return nil, ErrQualityKey
	}
	return k, nil
}

func (q *QualityMonitor) resolve(ctx context.Context, owner int64, in QualitySettings) (*APIKey, error) {
	cfg, err := q.activeConfig(ctx)
	if err != nil {
		return nil, err
	}
	k, err := q.billingKey(ctx, owner, in.KeyID)
	if err != nil || *k.GroupID != in.GroupID {
		return nil, ErrQualityKey
	}
	if !qualityInScope(cfg, in.GroupID, k.Group.Platform, in.Model, in.Published) {
		return nil, ErrQualityScope
	}
	return k, nil
}

func (q *QualityMonitor) Save(ctx context.Context, owner, id int64, in QualitySettings) error {
	in.Model = strings.TrimSpace(in.Model)
	in.JudgeModel = strings.TrimSpace(in.JudgeModel)
	if in.JudgeKeyID < 0 || (in.JudgeKeyID == 0) != (in.JudgeModel == "") || len(in.JudgeModel) > 160 ||
		in.JudgeModel == ChannelMonitorV2OtherModel || strings.IndexFunc(in.JudgeModel, unicode.IsControl) >= 0 {
		return ErrQualityJudge
	}
	if owner <= 0 || id < 0 || in.KeyID <= 0 || in.GroupID <= 0 || len(in.Model) == 0 || len(in.Model) > 160 || in.Model == ChannelMonitorV2OtherModel ||
		strings.IndexFunc(in.Model, unicode.IsControl) >= 0 || in.Interval < 30 || in.Interval > 10080 {
		return ErrQualityInput
	}
	if in.Enabled && in.Participate != nil && *in.Participate && !in.Confirm {
		return ErrQualityCost
	}
	// A stop must still work if the key has expired or has since been revoked.
	if id > 0 && !in.Enabled {
		res, err := q.db.ExecContext(ctx, `UPDATE channel_quality_plans SET enabled=false, next_run_at=NULL, queued_at=NULL,
            published=$7 WHERE id=$1 AND owner_id=$2 AND group_id=$3 AND api_key_id=$4 AND model=$5 AND interval_minutes=$6
            AND (published OR NOT $7) AND judge_key_id=$8 AND judge_model=$9`,
			id, owner, in.GroupID, in.KeyID, in.Model, in.Interval, in.Published, in.JudgeKeyID, in.JudgeModel)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			return nil
		}
	}
	if _, err := q.resolve(ctx, owner, in); err != nil {
		return err
	}
	var judgeGroup int64
	if in.JudgeKeyID > 0 {
		judge, err := q.billingKey(ctx, owner, in.JudgeKeyID)
		if err != nil {
			return ErrQualityJudge
		}
		judgeGroup = *judge.GroupID
	}
	tx, err := q.lockPlans(ctx, owner)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// An added model inherits the owner's existing group switch. A plan
	// editor may never switch on the other models as a side effect.
	var participating bool
	err = tx.QueryRowContext(ctx, `SELECT participating FROM channel_quality_plans
		WHERE owner_id=$1 AND group_id=$2 LIMIT 1`, owner, in.GroupID).Scan(&participating)
	if errors.Is(err, sql.ErrNoRows) {
		participating = in.Participate != nil && *in.Participate
	} else if err != nil {
		return err
	} else if in.Participate != nil && *in.Participate != participating {
		return ErrQualityBusy
	}
	if participating && in.Enabled && !in.Confirm {
		return ErrQualityCost
	}
	var res sql.Result
	args := []any{owner, in.GroupID, in.KeyID, in.Model, in.Interval, in.Enabled, in.Published, participating, in.JudgeKeyID, in.JudgeModel, judgeGroup}
	if id == 0 {
		res, err = tx.ExecContext(ctx, `INSERT INTO channel_quality_plans
            (owner_id,group_id,api_key_id,model,interval_minutes,enabled,published,participating,judge_key_id,judge_model,judge_group_id,next_run_at)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,CASE WHEN $6 AND $8 THEN now()+$5::int*interval '1 minute' END)
            ON CONFLICT (group_id,model) DO NOTHING`, args...)
	} else {
		res, err = tx.ExecContext(ctx, `UPDATE channel_quality_plans SET
            group_id=$2,api_key_id=$3,model=$4::text,interval_minutes=$5,enabled=$6,published=$7,participating=$8,
            judge_key_id=$9,judge_model=$10::text,judge_group_id=$11,
            scale_id=CASE WHEN (group_id,api_key_id,model,judge_key_id,judge_model,judge_group_id)=($2,$3,$4::text,$9,$10::text,$11)
                THEN scale_id ELSE gen_random_uuid() END,
            next_run_at=CASE WHEN $6 AND $8 THEN now()+$5::int*interval '1 minute' END, queued_at=NULL,
            history=CASE WHEN (group_id,api_key_id,model)=($2,$3,$4::text) THEN history ELSE '[]'::jsonb END,
            previews=CASE WHEN (group_id,api_key_id,model)=($2,$3,$4::text) THEN previews ELSE '{}'::jsonb END,
            reference_scores=CASE WHEN (group_id,api_key_id,model,judge_key_id,judge_model,judge_group_id)=($2,$3,$4::text,$9,$10::text,$11) THEN reference_scores ELSE '[]'::jsonb END,
            last_error=CASE WHEN (group_id,api_key_id,model,judge_key_id,judge_model,judge_group_id)=($2,$3,$4::text,$9,$10::text,$11) THEN last_error ELSE '' END
            WHERE id=$12 AND owner_id=$1 AND (lease_until IS NULL OR lease_until<=now()) AND queued_at IS NULL`, append(args, id)...)
	}
	if err != nil {
		var dbErr interface{ SQLState() string }
		if errors.As(err, &dbErr) && dbErr.SQLState() == "23505" {
			return ErrQualityConflict
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if id == 0 {
			return ErrQualityConflict
		}
		return ErrQualityBusy
	}
	return tx.Commit()
}

func (q *QualityMonitor) Delete(ctx context.Context, id int64) error {
	res, err := q.db.ExecContext(ctx, "DELETE FROM channel_quality_plans WHERE id=$1", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrQualityBusy
	}
	return nil
}

func (q *QualityMonitor) Queue(ctx context.Context, owner, id int64, confirm bool) error {
	if !confirm {
		return ErrQualityCost
	}
	if _, err := q.activeConfig(ctx); err != nil {
		return err
	}
	res, err := q.db.ExecContext(ctx, `UPDATE channel_quality_plans SET queued_at=now() WHERE id=$1 AND owner_id=$2 AND participating
        AND queued_at IS NULL AND (lease_until IS NULL OR lease_until<=now())`, id, owner)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var selected bool
		if err := q.db.QueryRowContext(ctx, "SELECT participating FROM channel_quality_plans WHERE id=$1 AND owner_id=$2", id, owner).Scan(&selected); err == nil && !selected {
			return ErrQualityExcluded
		}
		return ErrQualityBusy
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return nil
}

func (q *QualityMonitor) TaskPlans(ctx context.Context, viewer int64) ([]QualityPlan, error) {
	if _, err := q.activeConfig(ctx); err != nil {
		return nil, err
	}
	return q.Plans(ctx, viewer, nil, false)
}
