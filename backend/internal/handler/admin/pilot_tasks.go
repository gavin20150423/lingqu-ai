package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pilot/engine"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// The V2 scheduler exclusively owns opt-ins, billing keys, leases and runs.
// Never enqueue a second copy of a plan from the Pilot task loop.
func qualityTask(plans []service.QualityPlan, err error) engine.Task {
	d := engine.Task{ID: "pelican", Label: "鹈鹕骑车巡检", Description: "按分组、模型与计费密钥独立管理。", Href: "/admin/channels/monitor?tab=quality", History: []engine.TaskRun{}}
	if err != nil {
		d.Reason = "巡检计划读取失败"
		if errors.Is(err, service.ErrChannelMonitorDisabled) {
			d.Reason = "需开启 V2 渠道监控"
		}
		return d
	}
	d.Available = true
	active := 0
	for _, p := range plans {
		d.Running = d.Running || p.Running
		if p.Enabled && p.Participating {
			active++
			if p.Next != nil && (d.NextAt == 0 || p.Next.Unix() < d.NextAt) {
				d.NextAt = p.Next.Unix()
			}
		}
		for _, s := range p.History {
			if s.CheckedAt.IsZero() {
				continue
			}
			r := engine.TaskRun{Checked: 1, Attempted: 1, FinishedAt: s.CheckedAt.Unix(), Message: p.GroupName + " · " + p.Model}
			if s.Score != nil {
				r.Status = "success"
				r.Succeeded = 1
				r.Message += fmt.Sprintf(" · %d 分", *s.Score)
				if s.Status == "watch" || s.Status == "decline" {
					r.Message += " · 评分下降"
				}
			} else {
				r.Status = "failed"
				r.Failed = 1
				switch s.Status {
				case "invalid":
					r.Message += " · 返回的动画无效"
				case "unscored":
					r.Status, r.Succeeded, r.Failed = "success", 1, 0
					r.Message += " · 仅生成作品"
				case "render_failed", "judge_failed":
					r.Status = "partial"
					r.Message += " · 已生成动画，未完成评分"
				default:
					r.Message += " · 巡检失败"
				}
			}
			d.History = append(d.History, r)
		}
	}
	d.Enabled = active > 0
	d.Description = fmt.Sprintf("%d 个计划中 %d 个参与定时巡检。按分组和模型管理。", len(plans), active)
	slices.SortStableFunc(d.History, func(a, b engine.TaskRun) int {
		if a.FinishedAt > b.FinishedAt {
			return -1
		}
		if a.FinishedAt < b.FinishedAt {
			return 1
		}
		return 0
	})
	if len(d.History) > 0 {
		d.History = d.History[:min(len(d.History), 12)]
		d.Last = &d.History[0]
	}
	return d
}

func (p *PilotAdmin) Tasks(quality func(context.Context, int64) ([]service.QualityPlan, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		subject, ok := middleware.GetAuthSubjectFromContext(c)
		if !ok || subject.UserID <= 0 {
			response.Forbidden(c, "请使用管理员账号登录")
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		var tasks []engine.Task
		embedded := p.local != nil && p.local.instance != nil
		if embedded {
			tasks = p.local.instance.Tasks(ctx)
			for i := range tasks {
				if !p.manage {
					tasks[i].CanToggle = false
					tasks[i].CanEditInterval = false
					tasks[i].CanRun = false
				}
			}
		}
		tasks = append(tasks, qualityTask(quality(ctx, subject.UserID)))
		response.Success(c, gin.H{"isolated": p.isolated, "embedded": embedded, "gateway_dispatch": embedded && p.local.dispatch, "background": embedded && p.local.background, "tasks": tasks})
	}
}

type pilotTaskRequest struct {
	Action  string `json:"action"`
	Confirm bool   `json:"confirm"`
	Enabled *bool  `json:"enabled"`
	Minutes *int   `json:"interval_minutes"`
}

func (p *PilotAdmin) ChangeTask(c *gin.Context) {
	if !p.manage || p.local == nil || p.local.instance == nil {
		response.Forbidden(c, "当前连接不允许管理后台任务")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Forbidden(c, "请使用管理员账号登录")
		return
	}
	var cmd pilotTaskRequest
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&cmd) != nil || dec.Decode(new(any)) != io.EOF || !cmd.Confirm ||
		(cmd.Action != "run" && cmd.Action != "configure") || (cmd.Action == "run") != (cmd.Enabled == nil && cmd.Minutes == nil) {
		response.BadRequest(c, "请检查操作参数并确认执行")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	id := c.Param("task")
	e := p.local.instance
	// Match existing editor permissions and destination checks on manual requests
	// and when enabling/updating outbound tasks. Disabling must always be safe.
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.isolated && (cmd.Enabled == nil || *cmd.Enabled) {
		switch id {
		case "balance":
			overview := p.opsRead(c, "channel-balances/overview")
			if overview == nil {
				return
			}
			rows, ok := overview["items"].([]any)
			if !ok {
				pilotFailure(c)
				return
			}
			if !p.balanceDestinationsAllowed(c, rows, cmd.Action == "run", true) {
				return
			}
		}
	}
	var err error
	if cmd.Action == "run" {
		err = e.RunTask(ctx, id)
	} else {
		err = e.ConfigureTask(ctx, id, cmd.Enabled, cmd.Minutes)
	}
	switch {
	case err == nil:
		response.Success(c, gin.H{"accepted": true})
	case errors.Is(err, engine.ErrTaskBusy):
		response.Error(c, http.StatusConflict, "任务正在执行，请勿重复操作")
	case errors.Is(err, engine.ErrTaskInvalid):
		response.BadRequest(c, "不支持该任务或间隔超出范围")
	case errors.Is(err, engine.ErrTaskDisabled):
		response.Forbidden(c, "当前环境不允许执行此操作")
	default:
		pilotFailure(c)
	}
}
