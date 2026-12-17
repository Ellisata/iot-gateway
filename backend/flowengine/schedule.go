// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"iot-gateway/logger"
	"iot-gateway/model/po"
)

// ScheduleLauncher 定时调度拉起能力。生产实现是 *service.FlowService。
//
// 与 triggerrule.FlowLauncher 同签名但分开声明：flowengine 不能 import service，
// 由 main 在启动前 BindScheduleLauncher(deps.FlowService)。
type ScheduleLauncher interface {
	StartFlow(ctx context.Context, flowID string, params map[string]any, source, operator string) (runID string, err error)
}

// scheduleState 一条启用中调度的运行期状态（调度协程本地）。
type scheduleState struct {
	row  po.FlowSchedule
	spec *CronSpec
	next time.Time
}

const (
	// scheduleReloadInterval 兜底重新加载调度表的间隔（服务层 CRUD 后会立即
	// 通过 RefreshSchedules 通知，这里只兜外部直接改库）。
	scheduleReloadInterval = 10 * time.Second
	// scheduleFireTimeout 拉起一次流程的执行时限。
	scheduleFireTimeout = 15 * time.Second
)

// RefreshSchedules 通知调度协程重新加载定时调度配置（服务层 CRUD 后调用）。
func (e *Engine) RefreshSchedules() {
	e.startMu.Lock()
	ch := e.schedRefreshCh
	e.startMu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

// reloadSchedules 重新加载启用的调度表并计算每条的下一触发时刻（调度协程/
// Start 调用）。cron 表达式非法的行跳过并记日志；配置未变且已有 next 的保留
// 原来的 next，避免重载把即将到点的触发推迟一个周期。
func (e *Engine) reloadSchedules() {
	now := e.now()
	e.schedLoadedAt = now
	if e.db == nil {
		e.schedules = map[string]*scheduleState{}
		return
	}
	var rows []po.FlowSchedule
	if err := e.db.Where("status = ?", 1).Order("id ASC").Find(&rows).Error; err != nil {
		logger.Warn("flowengine: load schedules failed: %v", err)
		return
	}
	existing := e.schedules
	next := make(map[string]*scheduleState, len(rows))
	for i := range rows {
		row := rows[i]
		spec, err := ParseCron(row.CronExpr)
		if err != nil {
			logger.Warn("flowengine: schedule %s cron invalid, skipped: %v", row.ID, err)
			continue
		}
		st := &scheduleState{row: row, spec: spec}
		if old := existing[row.ID]; old != nil && old.row.CronExpr == row.CronExpr && !old.next.IsZero() {
			st.next = old.next
		} else {
			nextAt, ok := spec.Next(now)
			if !ok {
				logger.Warn("flowengine: schedule %s has no future fire time, skipped", row.ID)
				continue
			}
			st.next = nextAt
		}
		next[row.ID] = st
	}
	e.schedules = next
}

// maybeReloadSchedules 周期兜底重载（调度协程内调用）。
func (e *Engine) maybeReloadSchedules() {
	if e.now().Sub(e.schedLoadedAt) >= scheduleReloadInterval {
		e.reloadSchedules()
	}
}

// checkSchedules 触发到点的调度（调度协程内调用）。先把 next 推进到下一次
// 再发起拉起，保证不会因为拉起耗时/失败在同一分钟重复触发。
func (e *Engine) checkSchedules() {
	if len(e.schedules) == 0 {
		return
	}
	now := e.now()
	ids := make([]string, 0, len(e.schedules))
	for id := range e.schedules {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		st := e.schedules[id]
		if st == nil || now.Before(st.next) {
			continue
		}
		fireAt := st.next
		nextAt, ok := st.spec.Next(now)
		if !ok {
			delete(e.schedules, id)
			continue
		}
		st.next = nextAt
		row := st.row
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			e.fireSchedule(row, fireAt)
		}()
	}
}

// fireSchedule 在工作协程里拉起一次流程执行，并回写最近一次触发结果。
func (e *Engine) fireSchedule(row po.FlowSchedule, fireAt time.Time) {
	launcher := e.getScheduleLauncher()
	runID, errMsg := "", ""
	if launcher == nil {
		errMsg = "流程拉起能力未绑定"
	} else {
		params := map[string]any{}
		if strings.TrimSpace(row.ParamsJSON) != "" {
			var parsed map[string]any
			if err := json.Unmarshal([]byte(row.ParamsJSON), &parsed); err != nil {
				errMsg = "调度参数不是合法 JSON: " + err.Error()
			} else if parsed != nil {
				params = parsed
			}
		}
		if errMsg == "" {
			params["scheduleId"] = row.ID
			params["scheduleName"] = row.Name
			params["firedAt"] = fireAt.Format("2006-01-02 15:04:05.000")
			ctx, cancel := context.WithTimeout(context.Background(), scheduleFireTimeout)
			var err error
			runID, err = launcher.StartFlow(ctx, row.FlowID, params, "cron", row.Name)
			cancel()
			if err != nil {
				errMsg = err.Error()
				runID = ""
			}
		}
	}

	now := e.now()
	updates := map[string]any{
		"last_fired_at_ms": fireAt.UnixMilli(),
		"last_run_id":      runID,
		"last_error":       errMsg,
		"updated_at":       now.Format(dbTimeLayout),
	}
	if err := e.db.Model(&po.FlowSchedule{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
		logger.Warn("flowengine: update schedule %s last fire failed: %v", row.ID, err)
	}
	if errMsg != "" {
		logger.Warn("flowengine: schedule %s (%s) fire failed: %s", row.ID, row.Name, errMsg)
		return
	}
	logger.Info("flowengine: schedule %s (%s) started flow run %s", row.ID, row.Name, runID)
}
