// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"encoding/json"
	"fmt"
	"strings"

	"iot-gateway/logger"
	"iot-gateway/model/po"
)

// 并行分支（flowengine P4）
//
// fork 步骤本身立即成功并清空主游标；调度循环为每条分支的起始步骤创建带
// branch_id（"<forkId>#<分支序号>"）的 step_run 并独立推进，分支步骤成功时
// 立即启动同一分支的下一步骤，直到某步骤的 next 指向 join 步骤（到达汇合）。
// join 步骤由 evaluateJoin 汇总分支状态：
//   - all（默认）：全部分支到达 join 才继续；任一分支出错则 join 步骤失败并
//     取消其余仍在运行的分支步骤；
//   - any：任一分支到达 join 即继续，并取消其他分支的进行中步骤；全部分支
//     失败才判 join 失败。
//
// 分支步骤失败不直接结束流程，失败信息留在 step_run 上由 join 汇总；定义校验
// 保证分支步骤不配置 onFailure、不嵌套 fork/join，且每条分支沿 next 必须到达 join。

func branchKey(forkID string, idx int) string {
	return fmt.Sprintf("%s#%d", forkID, idx)
}

// ensureForkBranches 为已成功的 fork 步骤幂等补齐各分支起始步骤的 step_run。
func (e *Engine) ensureForkBranches(run *po.FlowRun, def *Definition, forkSt *StepDef) {
	var cfg ForkConfig
	if err := json.Unmarshal(forkSt.Config, &cfg); err != nil {
		return
	}
	for idx, startID := range cfg.Branches {
		start := def.StepByID(startID)
		if start == nil {
			logger.Warn("flowengine: fork %s branch start step %s missing", forkSt.ID, startID)
			continue
		}
		var existing po.FlowStepRun
		err := e.db.Where("run_id = ? AND step_id = ?", run.ID, startID).Limit(1).Find(&existing).Error
		if err == nil && existing.ID != "" {
			continue
		}
		e.startStepRun(run, def, start, branchKey(forkSt.ID, idx))
	}
}

type forkBranchStatus struct {
	key     string
	arrived bool
	failed  bool
	running bool
	message string
}

// evaluateJoin 汇总 fork 各分支状态并推进 join 步骤。
func (e *Engine) evaluateJoin(run *po.FlowRun, def *Definition, joinSt *StepDef, byStep map[string]*po.FlowStepRun) {
	var jcfg JoinConfig
	if err := json.Unmarshal(joinSt.Config, &jcfg); err != nil {
		return
	}
	forkSt := def.StepByID(jcfg.ForkID)
	if forkSt == nil || forkSt.Type != StepTypeFork {
		return
	}
	var fcfg ForkConfig
	if err := json.Unmarshal(forkSt.Config, &fcfg); err != nil {
		return
	}
	if forkSR := byStep[forkSt.ID]; forkSR == nil || forkSR.Status != po.FlowStepSucceeded {
		return // fork 尚未完成
	}
	joinSR := byStep[joinSt.ID]

	byBranch := make(map[string][]*po.FlowStepRun)
	for _, sr := range byStep {
		if sr.BranchID != "" {
			byBranch[sr.BranchID] = append(byBranch[sr.BranchID], sr)
		}
	}
	branches := make([]forkBranchStatus, 0, len(fcfg.Branches))
	for idx, start := range fcfg.Branches {
		bi := forkBranchStatus{key: branchKey(forkSt.ID, idx)}
		for _, sr := range byBranch[bi.key] {
			switch sr.Status {
			case po.FlowStepRunning:
				bi.running = true
			case po.FlowStepFailed, po.FlowStepCancelled:
				bi.failed = true
				if bi.message == "" {
					msg := strings.TrimSpace(sr.Message)
					if msg == "" {
						msg = sr.Status
					}
					bi.message = fmt.Sprintf("分支「%s」步骤 %s 失败: %s", start, sr.StepID, msg)
				}
			case po.FlowStepSucceeded:
				if stDef := def.StepByID(sr.StepID); stDef != nil && stDef.Next == joinSt.ID {
					bi.arrived = true
				}
			}
		}
		branches = append(branches, bi)
	}

	allArrived, anyArrived, anyFailed, allFailed := true, false, false, true
	succeededCount := 0
	var failedMsgs []string
	for _, b := range branches {
		if !b.arrived {
			allArrived = false
		} else {
			anyArrived = true
			succeededCount++
		}
		if b.failed {
			anyFailed = true
			failedMsgs = append(failedMsgs, b.message)
		}
		if !b.failed && !b.arrived {
			allFailed = false
		}
	}
	failDetail := strings.Join(failedMsgs, "; ")
	if len([]rune(failDetail)) > 400 {
		failDetail = string([]rune(failDetail)[:400]) + "…"
	}

	// join 尚未创建：满足条件时创建，失败条件满足时创建后立即判失败。
	if joinSR == nil {
		if jcfg.Mode == JoinModeAny {
			if anyArrived {
				keep := make(map[string]struct{})
				for _, b := range branches {
					if b.arrived {
						keep[b.key] = struct{}{}
					}
				}
				e.cancelForkBranchesExcept(run, forkSt.ID, keep)
				e.startStepRun(run, def, joinSt, "")
				return
			}
			if allFailed {
				e.startStepRun(run, def, joinSt, "")
				e.failJoinStep(run, def, joinSt, "并行分支全部失败: "+failDetail)
			}
			return
		}
		// 默认 all 模式
		if allArrived {
			e.startStepRun(run, def, joinSt, "")
			return
		}
		if anyFailed {
			e.cancelForkBranchesExcept(run, forkSt.ID, nil)
			e.startStepRun(run, def, joinSt, "")
			e.failJoinStep(run, def, joinSt, "并行分支执行失败: "+failDetail)
		}
		return
	}

	if joinSR.Status != po.FlowStepRunning {
		return
	}
	if e.stepTimedOut(joinSt, joinSR) {
		e.cancelForkBranchesExcept(run, forkSt.ID, nil)
		e.terminalizeStep(run, def, joinSt, joinSR, po.FlowStepFailed, nil,
			fmt.Sprintf("步骤执行超时（%d ms）", EffectiveTimeout(joinSt).Milliseconds()))
		return
	}
	switch jcfg.Mode {
	case JoinModeAny:
		if anyArrived {
			e.terminalizeStep(run, def, joinSt, joinSR, po.FlowStepSucceeded, map[string]any{
				"forkId": forkSt.ID, "mode": JoinModeAny, "succeeded": succeededCount,
			}, "")
		}
	default:
		if allArrived {
			e.terminalizeStep(run, def, joinSt, joinSR, po.FlowStepSucceeded, map[string]any{
				"forkId": forkSt.ID, "mode": JoinModeAll, "succeeded": succeededCount,
			}, "")
		} else if anyFailed {
			e.cancelForkBranchesExcept(run, forkSt.ID, nil)
			e.terminalizeStep(run, def, joinSt, joinSR, po.FlowStepFailed, nil,
				"并行分支执行失败: "+failDetail)
		}
	}
}

// failJoinStep 在刚创建的 join 步骤记录上直接判失败（携带失败原因）。
func (e *Engine) failJoinStep(run *po.FlowRun, def *Definition, joinSt *StepDef, message string) {
	var sr po.FlowStepRun
	if err := e.db.Where("run_id = ? AND step_id = ?", run.ID, joinSt.ID).Limit(1).Find(&sr).Error; err != nil || sr.ID == "" {
		return
	}
	e.terminalizeStep(run, def, joinSt, &sr, po.FlowStepFailed, nil, message)
}

// cancelForkBranchesExcept 取消某 fork 下不在 keep 集合里的分支仍在运行的步骤。
func (e *Engine) cancelForkBranchesExcept(run *po.FlowRun, forkID string, keep map[string]struct{}) {
	var running []po.FlowStepRun
	if err := e.db.Where("run_id = ? AND status = ?", run.ID, po.FlowStepRunning).Find(&running).Error; err != nil {
		return
	}
	prefix := forkID + "#"
	now := e.now()
	nowMS := now.UnixMilli()
	for i := range running {
		sr := &running[i]
		if !strings.HasPrefix(sr.BranchID, prefix) {
			continue
		}
		if _, ok := keep[sr.BranchID]; ok {
			continue
		}
		res := e.db.Model(&po.FlowStepRun{}).
			Where("id = ? AND status = ?", sr.ID, po.FlowStepRunning).
			Updates(map[string]any{
				"status":         po.FlowStepCancelled,
				"message":        "并行分支已结束（其他分支已汇合或失败）",
				"finished_at_ms": nowMS,
				"updated_at":     now.Format(dbTimeLayout),
			})
		if res.Error != nil || res.RowsAffected == 0 {
			continue
		}
		e.addEvent(run.ID, sr.StepID, po.FlowStepRunning, po.FlowStepCancelled, "并行分支已结束")
		e.removeWaiter(run.ID, sr.StepID)
		e.cancelStepExternal(sr.StepType, sr.ExternalRef, run.Operator)
	}
}
