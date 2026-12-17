// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"iot-gateway/alarm"
	"iot-gateway/logger"
	"iot-gateway/model/po"
)

// 报警触发流程（flowengine P3）
//
// Engine 实现 alarm.NotifySink：报警状态机在报警/恢复边沿回调 Notify，只做一次
// 非阻塞入队（绝不碰数据库或网络，遵守 NotifySink 契约）；调度协程消费事件队列，
// 按内存中的启用配置（flow_alarm_trigger）匹配过滤条件，再在工作协程里调用
// FlowLauncher 拉起流程并回写 last_* 字段。
//
// 配置由服务层 CRUD 后调用 RefreshAlarmTriggers 立即重载，另有 10s 兜底重载。

// alarmTriggerState 一条启用中报警触发配置的运行期状态（调度协程本地）。
type alarmTriggerState struct {
	row         po.FlowAlarmTrigger
	alarmTypes  map[string]struct{}
	targetTypes map[string]struct{}
	levels      map[string]struct{}
}

const (
	// AlarmOnActive 报警发生（active）触发；AlarmOnCleared 恢复（cleared）触发；AlarmOnAny 两者都触发。
	AlarmOnActive  = "active"
	AlarmOnCleared = "cleared"
	AlarmOnAny     = "any"
)

// alarmEventQueueSize 报警事件入口队列容量（满时丢弃并计数，不阻塞报警状态机）。
const alarmEventQueueSize = 256

// Notify 实现 alarm.NotifySink：非阻塞入队，绝不阻塞报警状态机。
func (e *Engine) Notify(ev alarm.Event) {
	e.startMu.Lock()
	ch := e.alarmEvents
	e.startMu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- ev:
	default:
		logger.Warn("flowengine: alarm event queue full, dropped event for %s/%s", ev.TargetType, ev.TargetName)
	}
}

// RefreshAlarmTriggers 通知调度协程重新加载报警触发配置（服务层 CRUD 后调用）。
func (e *Engine) RefreshAlarmTriggers() {
	e.startMu.Lock()
	ch := e.alarmRefreshCh
	e.startMu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

// reloadAlarmTriggers 重新加载启用的报警触发配置（调度协程/Start 调用）。
func (e *Engine) reloadAlarmTriggers() {
	e.alarmLoadedAt = e.now()
	if e.db == nil {
		e.alarmTriggers = map[string]*alarmTriggerState{}
		return
	}
	var rows []po.FlowAlarmTrigger
	if err := e.db.Where("status = ?", 1).Order("id ASC").Find(&rows).Error; err != nil {
		logger.Warn("flowengine: load alarm triggers failed: %v", err)
		return
	}
	next := make(map[string]*alarmTriggerState, len(rows))
	for i := range rows {
		row := rows[i]
		alarmTypes, err := parseAlarmFilterList(row.AlarmTypesJSON)
		if err != nil {
			logger.Warn("flowengine: alarm trigger %s alarmTypes invalid, skipped: %v", row.ID, err)
			continue
		}
		targetTypes, err := parseAlarmFilterList(row.TargetTypesJSON)
		if err != nil {
			logger.Warn("flowengine: alarm trigger %s targetTypes invalid, skipped: %v", row.ID, err)
			continue
		}
		levels, err := parseAlarmFilterList(row.LevelsJSON)
		if err != nil {
			logger.Warn("flowengine: alarm trigger %s levels invalid, skipped: %v", row.ID, err)
			continue
		}
		next[row.ID] = &alarmTriggerState{
			row:         row,
			alarmTypes:  toSet(alarmTypes),
			targetTypes: toSet(targetTypes),
			levels:      toSet(levels),
		}
	}
	e.alarmTriggers = next
}

// maybeReloadAlarmTriggers 周期兜底重载（调度协程内调用）。
func (e *Engine) maybeReloadAlarmTriggers() {
	if e.now().Sub(e.alarmLoadedAt) >= scheduleReloadInterval {
		e.reloadAlarmTriggers()
	}
}

// handleAlarmEvent 匹配并触发所有命中的报警触发配置（调度协程内调用）。
func (e *Engine) handleAlarmEvent(ev alarm.Event) {
	if len(e.alarmTriggers) == 0 {
		return
	}
	ids := make([]string, 0, len(e.alarmTriggers))
	for id := range e.alarmTriggers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		st := e.alarmTriggers[id]
		if st == nil || !matchAlarmTrigger(st, ev) {
			continue
		}
		row := st.row
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			e.fireAlarmTrigger(row, ev)
		}()
	}
}

func matchAlarmTrigger(st *alarmTriggerState, ev alarm.Event) bool {
	switch strings.ToLower(strings.TrimSpace(st.row.OnStatus)) {
	case AlarmOnAny, "":
	case AlarmOnCleared:
		if ev.Status != alarm.StatusCleared && ev.AlarmType != alarm.TypeRecover {
			return false
		}
	default: // active
		if ev.Status != alarm.StatusActive && ev.AlarmType == alarm.TypeRecover {
			return false
		}
	}
	if len(st.alarmTypes) > 0 {
		if _, ok := st.alarmTypes[ev.AlarmType]; !ok {
			return false
		}
	}
	if len(st.targetTypes) > 0 {
		if _, ok := st.targetTypes[ev.TargetType]; !ok {
			return false
		}
	}
	if len(st.levels) > 0 {
		if _, ok := st.levels[ev.Level]; !ok {
			return false
		}
	}
	return true
}

// fireAlarmTrigger 拉起一次流程执行并回写最近触发结果（工作协程）。
func (e *Engine) fireAlarmTrigger(row po.FlowAlarmTrigger, ev alarm.Event) {
	launcher := e.getScheduleLauncher()
	runID, errMsg := "", ""
	if launcher == nil {
		errMsg = "流程拉起能力未绑定"
	} else {
		params := map[string]any{}
		if strings.TrimSpace(row.ParamsJSON) != "" {
			var parsed map[string]any
			if err := json.Unmarshal([]byte(row.ParamsJSON), &parsed); err != nil {
				errMsg = "触发参数不是合法 JSON: " + err.Error()
			} else if parsed != nil {
				params = parsed
			}
		}
		if errMsg == "" {
			occurred := ""
			if !ev.OccurredAt.IsZero() {
				occurred = ev.OccurredAt.Format("2006-01-02 15:04:05.000")
			}
			params["alarmTriggerId"] = row.ID
			params["alarmTriggerName"] = row.Name
			params["alarmId"] = ev.AlarmID
			params["alarmType"] = ev.AlarmType
			params["targetId"] = ev.TargetID
			params["targetName"] = ev.TargetName
			params["targetType"] = ev.TargetType
			params["level"] = ev.Level
			params["content"] = ev.Content
			params["status"] = ev.Status
			params["firstOccurTime"] = ev.FirstOccurTime
			params["lastOccurTime"] = ev.LastOccurTime
			params["clearTime"] = ev.ClearTime
			params["occurredAt"] = occurred
			ctx, cancel := context.WithTimeout(context.Background(), scheduleFireTimeout)
			var err error
			runID, err = launcher.StartFlow(ctx, row.FlowID, params, "alarm", row.Name)
			cancel()
			if err != nil {
				errMsg = err.Error()
				runID = ""
			}
		}
	}

	now := e.now()
	updates := map[string]any{
		"last_fired_at_ms": now.UnixMilli(),
		"last_run_id":      runID,
		"last_error":       errMsg,
		"updated_at":       now.Format(dbTimeLayout),
	}
	if err := e.db.Model(&po.FlowAlarmTrigger{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
		logger.Warn("flowengine: update alarm trigger %s last fire failed: %v", row.ID, err)
	}
	if errMsg != "" {
		logger.Warn("flowengine: alarm trigger %s (%s) fire failed: %s", row.ID, row.Name, errMsg)
		return
	}
	logger.Info("flowengine: alarm trigger %s (%s) started flow run %s", row.ID, row.Name, runID)
}

// parseAlarmFilterList 解析过滤 JSON 数组；空串/null/[] 返回 nil（表示不限制）。
func parseAlarmFilterList(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" || trimmed == "[]" {
		return nil, nil
	}
	var list []string
	if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(list))
	for _, v := range list {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out, nil
}

func toSet(list []string) map[string]struct{} {
	if len(list) == 0 {
		return nil
	}
	out := make(map[string]struct{}, len(list))
	for _, v := range list {
		out[v] = struct{}{}
	}
	return out
}
