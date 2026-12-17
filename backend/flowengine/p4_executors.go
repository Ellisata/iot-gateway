// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"iot-gateway/model/dto"
	"iot-gateway/model/po"
)

// startActionGoal 提交一条原生动作 goal（复用机器人任务执行记录与跟踪）。
func (e *Engine) startActionGoal(ctx context.Context, j stepJob) stepResult {
	var cfg ActionGoalConfig
	if err := json.Unmarshal(j.step.Config, &cfg); err != nil ||
		strings.TrimSpace(cfg.DeviceID) == "" || strings.TrimSpace(cfg.ActionName) == "" {
		return stepFailed("动作配置不合法")
	}
	rt := e.getRobotTask()
	if rt == nil {
		return stepFailed("流程引擎未绑定机器人任务执行器")
	}
	var goal json.RawMessage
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
		goal = b
	}
	name := strings.TrimSpace(j.step.Name)
	if name == "" {
		name = "action_" + j.step.ID
	}
	if runes := []rune(name); len(runes) > 64 {
		name = string(runes[:64])
	}
	req := &dto.ExecuteRobotTaskRunDTO{
		TaskName:        name,
		TargetDeviceID:  cfg.DeviceID,
		ActionName:      cfg.ActionName,
		Goal:            goal,
		TimeoutMS:       cfg.TaskTimeoutMS,
		StatusAddressID: cfg.StatusAddressID,
		CancelAddressID: cfg.CancelAddressID,
	}
	run, err := rt.Execute(ctx, req, flowActor, j.operator)
	if err != nil {
		return stepFailed("动作下发失败: " + err.Error())
	}
	if run == nil || run.ID == "" {
		return stepFailed("动作下发失败: 未返回执行记录")
	}
	return stepResult{status: po.FlowStepRunning, externalRef: run.ID}
}

// ---------- for_each ----------

// forEachState 是 for_each 步骤持久化在 flow_step_run.external_ref 里的进度状态。
type forEachState struct {
	Total    int                 `json:"total"`
	Next     int                 `json:"next"`
	Children []forEachChildState `json:"children"`
}

type forEachChildState struct {
	Index  int    `json:"i"`
	RunID  string `json:"r"`
	Done   bool   `json:"d,omitempty"`
	Status string `json:"s,omitempty"`
	Error  string `json:"e,omitempty"`
}

func encodeForEachState(st *forEachState) string {
	b, err := json.Marshal(st)
	if err != nil {
		return ""
	}
	return string(b)
}

func decodeForEachState(raw string) (*forEachState, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("缺少进度状态")
	}
	var st forEachState
	if err := json.Unmarshal([]byte(trimmed), &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// resolveForEachItems 渲染 items：JSON 数组（字符串内模板已渲染）或渲染后得到
// JSON 数组文本的模板字符串。
func resolveForEachItems(raw json.RawMessage, data map[string]any) ([]any, error) {
	rendered, err := renderJSONRaw(raw, data)
	if err != nil {
		return nil, err
	}
	var arr []any
	switch v := rendered.(type) {
	case []any:
		arr = v
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil, fmt.Errorf("items 渲染结果为空")
		}
		var parsed []any
		dec := json.NewDecoder(bytes.NewReader([]byte(trimmed)))
		dec.UseNumber()
		if err := dec.Decode(&parsed); err != nil || parsed == nil {
			return nil, fmt.Errorf("items 模板渲染结果不是 JSON 数组")
		}
		arr = parsed
	default:
		return nil, fmt.Errorf("items 必须是 JSON 数组或得到数组文本的模板字符串")
	}
	if len(arr) > MaxForEachItems {
		return nil, fmt.Errorf("items 不能超过 %d 项", MaxForEachItems)
	}
	return arr, nil
}

func renderForEachBaseParams(raw json.RawMessage, data map[string]any) (map[string]any, error) {
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	rendered, err := renderJSONRaw(raw, data)
	if err != nil {
		return nil, err
	}
	if rendered == nil {
		return map[string]any{}, nil
	}
	m, ok := rendered.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("params 必须是 JSON 对象")
	}
	return m, nil
}

func forEachActiveCount(st *forEachState) int {
	n := 0
	for i := range st.Children {
		if !st.Children[i].Done {
			n++
		}
	}
	return n
}

func forEachAllDone(st *forEachState) bool {
	if st.Next < st.Total {
		return false
	}
	for i := range st.Children {
		if !st.Children[i].Done {
			return false
		}
	}
	return true
}

// launchForEachChild 启动一个迭代的子流程。失败时返回错误，由调用方决定是否
// 记为该迭代失败（continueOnError）或取消已启动子流程并失败步骤。
func (e *Engine) launchForEachChild(ctx context.Context, launcher ScheduleLauncher, j stepJob,
	st *forEachState, cfg ForEachConfig, items []any, baseParams map[string]any) (forEachChildState, error) {
	if launcher == nil {
		return forEachChildState{}, fmt.Errorf("流程引擎未绑定流程拉起能力")
	}
	idx := st.Next
	child := forEachChildState{Index: idx}
	childParams := make(map[string]any, len(baseParams)+3)
	for k, v := range baseParams {
		childParams[k] = v
	}
	childParams["item"] = items[idx]
	childParams["index"] = idx
	childParams["total"] = len(items)
	operator := j.operator
	if operator == "" {
		operator = flowActor
	}
	runID, err := launcher.StartFlow(ctx, cfg.FlowID, childParams, "for_each", operator)
	if err != nil {
		child.Done = true
		child.Status = po.FlowFailed
		child.Error = err.Error()
		return child, err
	}
	child.RunID = runID
	return child, nil
}

// startForEach 启动首批子流程并返回 RUNNING 进度状态。
func (e *Engine) startForEach(ctx context.Context, j stepJob) stepResult {
	var cfg ForEachConfig
	if err := json.Unmarshal(j.step.Config, &cfg); err != nil || strings.TrimSpace(cfg.FlowID) == "" {
		return stepFailed("for_each 配置不合法")
	}
	launcher := e.getScheduleLauncher()
	if launcher == nil {
		return stepFailed("流程引擎未绑定流程拉起能力")
	}
	data, err := j.env.templateData()
	if err != nil {
		return stepFailed("参数模板渲染失败: " + err.Error())
	}
	items, err := resolveForEachItems(cfg.Items, data)
	if err != nil {
		return stepFailed("for_each items 渲染失败: " + err.Error())
	}
	baseParams, err := renderForEachBaseParams(cfg.Params, data)
	if err != nil {
		return stepFailed("for_each 参数模板渲染失败: " + err.Error())
	}
	st := &forEachState{Total: len(items)}
	if len(items) == 0 {
		return stepResult{
			status: po.FlowStepSucceeded,
			output: map[string]any{"total": 0, "succeeded": 0, "failed": 0, "results": []any{}},
		}
	}
	parallel := cfg.Parallel
	if parallel < 1 {
		parallel = 1
	}
	for st.Next < st.Total && forEachActiveCount(st) < parallel {
		child, err := e.launchForEachChild(ctx, launcher, j, st, cfg, items, baseParams)
		st.Children = append(st.Children, child)
		st.Next++
		if err != nil && !cfg.ContinueOnError {
			// 启动失败且不允许部分失败：尽力取消已启动的子流程后失败。
			for _, c := range st.Children {
				if c.RunID != "" && !c.Done {
					e.cancelSubFlow(c.RunID, j.operator)
				}
			}
			return stepFailed("for_each 启动子流程失败: " + err.Error())
		}
	}
	return stepResult{
		status:      po.FlowStepRunning,
		externalRef: encodeForEachState(st),
		message:     fmt.Sprintf("for_each 进度 %d/%d", st.Next, st.Total),
	}
}

// pollForEach 推进 for_each：查询已启动子流程状态、按并发度补充启动、全部
// 结束后汇总输出。
func (e *Engine) pollForEach(ctx context.Context, j stepJob) stepResult {
	var cfg ForEachConfig
	if err := json.Unmarshal(j.step.Config, &cfg); err != nil {
		return stepFailed("for_each 配置不合法")
	}
	st, err := decodeForEachState(j.externalRef)
	if err != nil {
		return stepFailed("for_each 进度状态不合法: " + err.Error())
	}
	parallel := cfg.Parallel
	if parallel < 1 {
		parallel = 1
	}

	for i := range st.Children {
		c := &st.Children[i]
		if c.Done {
			continue
		}
		var run po.FlowRun
		err := e.db.WithContext(ctx).Where("id = ?", c.RunID).Limit(1).Find(&run).Error
		if err != nil {
			return stepResult{status: po.FlowStepRunning, message: "查询 for_each 子流程失败: " + err.Error(), externalRef: encodeForEachState(st)}
		}
		if run.ID == "" {
			c.Done = true
			c.Status = po.FlowFailed
			c.Error = "子流程执行记录不存在"
			continue
		}
		switch run.Status {
		case po.FlowPending, po.FlowRunning:
		case po.FlowSucceeded:
			c.Done = true
			c.Status = po.FlowSucceeded
		case po.FlowCancelled:
			c.Done = true
			c.Status = po.FlowCancelled
			c.Error = "子流程已取消"
		default:
			c.Done = true
			c.Status = po.FlowFailed
			msg := strings.TrimSpace(run.FailureReason)
			if msg == "" {
				msg = strings.TrimSpace(run.Message)
			}
			if msg == "" {
				msg = "子流程执行失败"
			}
			c.Error = msg
		}
	}

	// 还有未启动的迭代：按并发度补充启动。
	if st.Next < st.Total && forEachActiveCount(st) < parallel {
		data, err := j.env.templateData()
		if err != nil {
			return stepFailed("参数模板渲染失败: " + err.Error())
		}
		items, err := resolveForEachItems(cfg.Items, data)
		if err != nil {
			return stepFailed("for_each items 渲染失败: " + err.Error())
		}
		if len(items) != st.Total {
			return stepFailed("for_each items 与启动时数量不一致")
		}
		baseParams, err := renderForEachBaseParams(cfg.Params, data)
		if err != nil {
			return stepFailed("for_each 参数模板渲染失败: " + err.Error())
		}
		launcher := e.getScheduleLauncher()
		if launcher == nil {
			return stepFailed("流程引擎未绑定流程拉起能力")
		}
		for st.Next < st.Total && forEachActiveCount(st) < parallel {
			child, err := e.launchForEachChild(ctx, launcher, j, st, cfg, items, baseParams)
			st.Children = append(st.Children, child)
			st.Next++
			if err != nil && !cfg.ContinueOnError {
				for _, c := range st.Children {
					if c.RunID != "" && !c.Done {
						e.cancelSubFlow(c.RunID, j.operator)
					}
				}
				return stepFailed("for_each 启动子流程失败: " + err.Error())
			}
		}
	}

	if !forEachAllDone(st) {
		return stepResult{
			status:      po.FlowStepRunning,
			externalRef: encodeForEachState(st),
			message:     fmt.Sprintf("for_each 进度 %d/%d", st.Next, st.Total),
		}
	}

	// 全部结束：汇总结果。
	succeeded, failed := 0, 0
	results := make([]any, 0, len(st.Children))
	var failures []string
	for i := range st.Children {
		c := st.Children[i]
		item := map[string]any{
			"index":     c.Index,
			"flowRunId": c.RunID,
			"status":    c.Status,
		}
		if c.Status == po.FlowSucceeded {
			succeeded++
			var run po.FlowRun
			if err := e.db.WithContext(ctx).Where("id = ?", c.RunID).Limit(1).Find(&run).Error; err == nil && run.ID != "" {
				if strings.TrimSpace(run.ContextJSON) != "" {
					var ctxObj map[string]any
					if err := decodeJSONUseNumber([]byte(run.ContextJSON), &ctxObj); err == nil {
						item["context"] = ctxObj
						if steps, ok := ctxObj["steps"]; ok {
							item["steps"] = steps
						}
					}
				}
			}
		} else {
			failed++
			if c.Error != "" {
				item["error"] = c.Error
				failures = append(failures, fmt.Sprintf("#%d: %s", c.Index, c.Error))
			} else {
				failures = append(failures, fmt.Sprintf("#%d: %s", c.Index, c.Status))
			}
		}
		results = append(results, item)
	}
	out := map[string]any{
		"total":     st.Total,
		"succeeded": succeeded,
		"failed":    failed,
		"results":   results,
	}
	if failed > 0 && !cfg.ContinueOnError {
		detail := strings.Join(failures, "; ")
		if runes := []rune(detail); len(runes) > 300 {
			detail = string(runes[:300]) + "…"
		}
		return stepResult{
			status:  po.FlowStepFailed,
			output:  out,
			message: fmt.Sprintf("for_each 存在失败子流程（成功 %d / 共 %d）: %s", succeeded, st.Total, detail),
		}
	}
	return stepResult{status: po.FlowStepSucceeded, output: out}
}

// cancelForEach 尽力取消 for_each 仍在执行的子流程。
func (e *Engine) cancelForEach(ref, operator string) {
	st, err := decodeForEachState(ref)
	if err != nil {
		return
	}
	for i := range st.Children {
		c := st.Children[i]
		if !c.Done && c.RunID != "" {
			e.cancelSubFlow(c.RunID, operator)
		}
	}
}
