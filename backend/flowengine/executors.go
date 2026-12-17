// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"iot-gateway/model/dto"
	"iot-gateway/model/po"
	"iot-gateway/model/vo"
)

// Writer 控制下发入口。生产实现是 *service.ControlService。
type Writer interface {
	Write(ctx context.Context, req *dto.ControlDTO, source, operator string) (*vo.ControlResultVO, error)
}

// RobotTaskRunner 机器人任务能力。生产实现是 *service.RobotTaskService。
//
// 流程里的 robot_task 步骤通过它提交任务并轮询执行记录终态；取消流程时
// 也会尽力取消仍在执行的机器人任务。
type RobotTaskRunner interface {
	Execute(ctx context.Context, req *dto.ExecuteRobotTaskRunDTO, source, operator string) (*vo.RobotTaskRunVO, error)
	GetRun(ctx context.Context, id string) (*vo.RobotTaskRunVO, error)
	Cancel(ctx context.Context, id, operator string) error
}

// flowActor 流程引擎作为调用方时写入控制审计/任务来源的标识。
const flowActor = "flow"

// startRobotTask 提交机器人任务并立即返回 RUNNING（异步步骤）。
//
// 任务定义/设备/点位校验由 RobotTaskService.Execute 完成；机器人忙（同一
// 机器人只允许一条未结束任务）等错误会作为步骤失败返回，交由失败分支处理。
func (e *Engine) startRobotTask(ctx context.Context, j stepJob) stepResult {
	var cfg RobotTaskConfig
	if err := json.Unmarshal(j.step.Config, &cfg); err != nil || strings.TrimSpace(cfg.TaskDefID) == "" {
		return stepFailed("机器人任务配置不合法")
	}
	rt := e.getRobotTask()
	if rt == nil {
		return stepFailed("流程引擎未绑定机器人任务执行器")
	}
	req := &dto.ExecuteRobotTaskRunDTO{TaskDefID: cfg.TaskDefID}
	if len(cfg.Goal) > 0 {
		data, err := j.env.templateData()
		if err != nil {
			return stepFailed("参数模板渲染失败: " + err.Error())
		}
		rendered, err := renderJSONRaw(cfg.Goal, data)
		if err != nil {
			return stepFailed("goal 模板渲染失败: " + err.Error())
		}
		b, err := json.Marshal(rendered)
		if err != nil {
			return stepFailed("goal 序列化失败: " + err.Error())
		}
		req.GoalOverride = b
	}
	run, err := rt.Execute(ctx, req, flowActor, j.operator)
	if err != nil {
		return stepFailed("机器人任务下发失败: " + err.Error())
	}
	if run == nil || run.ID == "" {
		return stepFailed("机器人任务下发失败: 未返回执行记录")
	}
	return stepResult{status: po.FlowStepRunning, externalRef: run.ID}
}

// pollRobotTask 查询机器人任务执行记录的当前状态。
func (e *Engine) pollRobotTask(ctx context.Context, j stepJob) stepResult {
	rt := e.getRobotTask()
	if rt == nil {
		return stepFailed("流程引擎未绑定机器人任务执行器")
	}
	run, err := rt.GetRun(ctx, j.externalRef)
	if err != nil {
		// 查询失败（数据库忙等）不判失败：保持 RUNNING，下一轮重试，
		// 最坏由步骤超时/机器人任务自身超时兜底。
		return stepResult{status: po.FlowStepRunning, message: "查询机器人任务失败: " + err.Error()}
	}
	switch run.Status {
	case po.RobotTaskPending, po.RobotTaskRunning:
		return stepResult{status: po.FlowStepRunning}
	case po.RobotTaskSucceeded:
		out := map[string]any{"robotTaskRunId": run.ID}
		if run.GoalID != "" {
			out["goalId"] = run.GoalID
		}
		if run.ResultJSON != "" {
			out["resultJson"] = run.ResultJSON
		}
		return stepResult{status: po.FlowStepSucceeded, output: out}
	case po.RobotTaskCancelled:
		return stepFailed("机器人任务已取消")
	default: // FAILED / TIMEOUT
		msg := strings.TrimSpace(run.Message)
		if msg == "" {
			msg = "机器人任务状态 " + run.Status
		} else {
			msg = fmt.Sprintf("机器人任务 %s: %s", run.Status, msg)
		}
		return stepFailed(msg)
	}
}

// startWritePoint 下发一组点位值（同步步骤）。
func (e *Engine) startWritePoint(ctx context.Context, j stepJob) stepResult {
	var cfg WritePointConfig
	if err := json.Unmarshal(j.step.Config, &cfg); err != nil || cfg.DeviceID == "" || len(cfg.Items) == 0 {
		return stepFailed("点位下发配置不合法")
	}
	w := e.getWriter()
	if w == nil {
		return stepFailed("流程引擎未绑定控制下发器")
	}
	data, err := j.env.templateData()
	if err != nil {
		return stepFailed("参数模板渲染失败: " + err.Error())
	}
	req := &dto.ControlDTO{
		DeviceID:  cfg.DeviceID,
		RequestID: "flow:" + j.runID + ":" + j.step.ID,
		Items:     make([]dto.ControlItemDTO, 0, len(cfg.Items)),
	}
	for _, it := range cfg.Items {
		val, err := renderString(it.Value, data)
		if err != nil {
			return stepFailed("下发值模板渲染失败: " + err.Error())
		}
		req.Items = append(req.Items, dto.ControlItemDTO{
			DeviceAddressID: it.DeviceAddressID,
			Value:           val,
		})
	}
	res, err := w.Write(ctx, req, flowActor, j.operator)
	if err != nil {
		return stepFailed("点位下发失败: " + err.Error())
	}
	if res != nil {
		for _, r := range res.Results {
			if !r.OK {
				msg := r.Message
				if msg == "" {
					msg = "设备拒绝了写入"
				}
				return stepFailed("点位下发被拒绝: " + msg)
			}
		}
	}
	return stepResult{
		status: po.FlowStepSucceeded,
		output: map[string]any{"deviceId": cfg.DeviceID, "count": len(cfg.Items)},
	}
}

// startDelay 等待指定毫秒（同步步骤，可被 ctx 超时中断）。
func (e *Engine) startDelay(ctx context.Context, j stepJob) stepResult {
	var cfg DelayConfig
	if err := json.Unmarshal(j.step.Config, &cfg); err != nil || cfg.DurationMS <= 0 {
		return stepFailed("延时配置不合法")
	}
	timer := time.NewTimer(time.Duration(cfg.DurationMS) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return stepFailed("步骤执行超时")
	case <-timer.C:
		return stepResult{status: po.FlowStepSucceeded}
	}
}

func stepFailed(message string) stepResult {
	return stepResult{status: po.FlowStepFailed, message: message}
}
