// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/Ellisata/iot-gateway-sdk/driver"

	"iot-gateway/collector"
	"iot-gateway/logger"
	"iot-gateway/model/po"
	"iot-gateway/triggerrule"
)

// waiterSample 等待步骤看到的最新点位样本。
type waiterSample struct {
	value   string
	kind    string
	quality int
	at      time.Time
}

// pointWaiter wait_point 步骤的内存等待上下文。
//
// 只收集步骤开始之后到达的采集记录（PushRecords 收到记录时的时间戳必然晚于
// 等待者注册时刻 / 步骤 started_at_ms），按 DNF 条件 + 样本新鲜度判定。
type pointWaiter struct {
	runID      string
	stepID     string
	startAt    time.Time
	conditions triggerrule.Conditions
	// intervals 条件点位实际生效的采集周期（用于样本陈旧判定）。
	intervals map[string]time.Duration
	samples   map[string]waiterSample
}

// PushRecords 实现 collector.RecordSink：把采集记录喂给正在等待的 wait_point
// 步骤，并唤醒调度协程重新判定条件。
//
// 只做内存写 + 非阻塞唤醒，不做 DB/网络；没有等待者时直接返回。实现方约定
// 不得阻塞采集：慢的判定/落库都在调度协程里完成。
func (e *Engine) PushRecords(records []collector.CollectedRecord) {
	if len(records) == 0 {
		return
	}
	e.waitMu.Lock()
	if len(e.waitersByAddr) == 0 {
		e.waitMu.Unlock()
		return
	}
	now := e.now()
	touched := false
	for i := range records {
		r := &records[i]
		set := e.waitersByAddr[r.DeviceAddressID]
		if len(set) == 0 {
			continue
		}
		for _, w := range set {
			w.samples[r.DeviceAddressID] = waiterSample{
				value:   r.Value,
				kind:    r.Kind,
				quality: r.Quality,
				at:      now,
			}
		}
		touched = true
	}
	e.waitMu.Unlock()
	if touched {
		e.wake()
	}
}

func waiterKey(runID, stepID string) string {
	return inFlightKey(runID, stepID)
}

// ensureWaiter 取得或注册 wait_point 等待者。
//
// 首次注册时从数据库加载条件点位的采集周期元数据（用于样本陈旧判定）；重启
// 恢复时从步骤记录的 started_at_ms 还原开始时刻，等下一轮采集记录即可继续判定。
func (e *Engine) ensureWaiter(run *po.FlowRun, st *StepDef, sr *po.FlowStepRun) (*pointWaiter, error) {
	key := waiterKey(run.ID, st.ID)
	e.waitMu.Lock()
	if w := e.waiters[key]; w != nil {
		e.waitMu.Unlock()
		return w, nil
	}
	e.waitMu.Unlock()

	var cfg WaitPointConfig
	if err := json.Unmarshal(st.Config, &cfg); err != nil || len(cfg.Conditions.Groups) == 0 {
		return nil, errWaitConfig
	}
	intervals, err := e.loadWaitIntervals(cfg.Conditions)
	if err != nil {
		return nil, err
	}
	startAt := e.now()
	if sr.StartedAtMS > 0 {
		startAt = time.UnixMilli(sr.StartedAtMS)
	}
	w := &pointWaiter{
		runID:      run.ID,
		stepID:     st.ID,
		startAt:    startAt,
		conditions: cfg.Conditions,
		intervals:  intervals,
		samples:    make(map[string]waiterSample),
	}

	e.waitMu.Lock()
	defer e.waitMu.Unlock()
	if existing := e.waiters[key]; existing != nil {
		return existing, nil
	}
	if e.waiters == nil {
		e.waiters = make(map[string]*pointWaiter)
	}
	if e.waitersByAddr == nil {
		e.waitersByAddr = make(map[string]map[string]*pointWaiter)
	}
	e.waiters[key] = w
	for _, g := range w.conditions.Groups {
		for _, c := range g.Conditions {
			set := e.waitersByAddr[c.AddressID]
			if set == nil {
				set = make(map[string]*pointWaiter)
				e.waitersByAddr[c.AddressID] = set
			}
			set[key] = w
		}
	}
	return w, nil
}

// errWaitConfig 等待条件配置无法解析（保存期已校验，仅在直接改库时出现）。
var errWaitConfig = errors.New("等待条件配置不合法")

// loadWaitIntervals 加载条件点位实际生效的采集周期；点位缺失时兜底 1s。
func (e *Engine) loadWaitIntervals(conds triggerrule.Conditions) (map[string]time.Duration, error) {
	seeded := make(map[string]time.Duration)
	ids := make([]string, 0)
	for _, g := range conds.Groups {
		for _, c := range g.Conditions {
			if _, seen := seeded[c.AddressID]; seen {
				continue
			}
			seeded[c.AddressID] = time.Second
			ids = append(ids, c.AddressID)
		}
	}
	if len(ids) == 0 {
		return seeded, nil
	}
	var addrs []po.DeviceAddress
	if err := e.db.Where("id IN ?", ids).Find(&addrs).Error; err != nil {
		return nil, err
	}
	var groups []po.CollectorGroup
	if err := e.db.Find(&groups).Error; err != nil {
		return nil, err
	}
	groupByID := make(map[string]po.CollectorGroup, len(groups))
	for _, g := range groups {
		groupByID[g.ID] = g
	}
	for _, a := range addrs {
		seeded[a.ID] = triggerrule.EffectiveInterval(a, groupByID)
	}
	return seeded, nil
}

// removeWaiter 清理等待者（步骤终态/取消/流程结束时调用）。可重复调用。
func (e *Engine) removeWaiter(runID, stepID string) {
	key := waiterKey(runID, stepID)
	e.waitMu.Lock()
	defer e.waitMu.Unlock()
	w := e.waiters[key]
	if w == nil {
		return
	}
	delete(e.waiters, key)
	for _, g := range w.conditions.Groups {
		for _, c := range g.Conditions {
			if set := e.waitersByAddr[c.AddressID]; set != nil {
				delete(set, key)
				if len(set) == 0 {
					delete(e.waitersByAddr, c.AddressID)
				}
			}
		}
	}
}

// resetWaiters 清空全部等待者（Start/Stop 时调用）。
func (e *Engine) resetWaiters() {
	e.waitMu.Lock()
	e.waiters = make(map[string]*pointWaiter)
	e.waitersByAddr = make(map[string]map[string]*pointWaiter)
	e.waitMu.Unlock()
}

// waiterResultLocked 判定等待条件是否满足；调用方持有 waitMu。
//
// 组间 OR、组内 AND；缺失/陈旧（超过 3 个采集周期）/质量不可用/不可判定的
// 样本一律按不满足处理（wait_point 只关心"现在是否成立"，不需要三值语义）。
func (e *Engine) waiterResultLocked(w *pointWaiter, now time.Time) (bool, map[string]any) {
	matched := false
	for _, g := range w.conditions.Groups {
		if len(g.Conditions) == 0 {
			continue
		}
		groupOK := true
		for _, c := range g.Conditions {
			s, ok := w.samples[c.AddressID]
			if !ok {
				groupOK = false
				break
			}
			interval := w.intervals[c.AddressID]
			if interval <= 0 {
				interval = time.Second
			}
			if now.Sub(s.at) > triggerrule.StaleFactor*interval {
				groupOK = false
				break
			}
			if !driver.QualityUsable(s.quality) {
				groupOK = false
				break
			}
			met, determinate := triggerrule.Compare(s.value, s.kind, c.Op, c.Values)
			if !determinate || !met {
				groupOK = false
				break
			}
		}
		if groupOK {
			matched = true
			break
		}
	}
	if !matched {
		return false, nil
	}
	samples := make(map[string]any, len(w.samples))
	for addr, s := range w.samples {
		samples[addr] = map[string]any{
			"value": s.value,
			"atMs":  s.at.UnixMilli(),
		}
	}
	return true, map[string]any{
		"matchedAtMs": now.UnixMilli(),
		"samples":     samples,
	}
}

// tryCompleteWaiter 在调度协程里判定等待条件；满足则把步骤推进到终态。
// 条件未满足或元数据加载失败（DB 暂时不可用）都保持 RUNNING，下一轮重试，
// 最坏由步骤超时兜底。
func (e *Engine) tryCompleteWaiter(run *po.FlowRun, def *Definition, st *StepDef, sr *po.FlowStepRun) {
	w, err := e.ensureWaiter(run, st, sr)
	if err != nil {
		logger.Warn("flowengine: register wait_point %s/%s failed: %v", run.ID, st.ID, err)
		return
	}
	now := e.now()
	e.waitMu.Lock()
	matched, output := e.waiterResultLocked(w, now)
	e.waitMu.Unlock()
	if !matched {
		return
	}
	e.terminalizeStep(run, def, st, sr, po.FlowStepSucceeded, output, "")
}
