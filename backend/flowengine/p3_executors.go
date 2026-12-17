// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"iot-gateway/alarm"
	"iot-gateway/logger"
	"iot-gateway/model/po"
	"iot-gateway/notify"
)

// startSubFlow 创建一个子流程执行（同步步骤；wait=true 时转入轮询，见 pollSubFlow）。
func (e *Engine) startSubFlow(ctx context.Context, j stepJob) stepResult {
	var cfg SubFlowConfig
	if err := json.Unmarshal(j.step.Config, &cfg); err != nil || strings.TrimSpace(cfg.FlowID) == "" {
		return stepFailed("子流程配置不合法")
	}
	launcher := e.getScheduleLauncher()
	if launcher == nil {
		return stepFailed("流程引擎未绑定流程拉起能力")
	}
	params := map[string]any{}
	if len(cfg.Params) > 0 {
		data, err := j.env.templateData()
		if err != nil {
			return stepFailed("参数模板渲染失败: " + err.Error())
		}
		rendered, err := renderJSONRaw(cfg.Params, data)
		if err != nil {
			return stepFailed("子流程参数模板渲染失败: " + err.Error())
		}
		m, ok := rendered.(map[string]any)
		if !ok {
			return stepFailed("子流程参数必须是 JSON 对象")
		}
		params = m
	}
	operator := j.operator
	if operator == "" {
		operator = flowActor
	}
	runID, err := launcher.StartFlow(ctx, cfg.FlowID, params, "sub_flow", operator)
	if err != nil {
		return stepFailed("子流程下发失败: " + err.Error())
	}
	wait := true
	if cfg.Wait != nil {
		wait = *cfg.Wait
	}
	if !wait {
		return stepResult{
			status: po.FlowStepSucceeded,
			output: map[string]any{"flowId": cfg.FlowID, "flowRunId": runID, "wait": false},
		}
	}
	return stepResult{
		status:      po.FlowStepRunning,
		externalRef: runID,
		message:     "等待子流程完成",
	}
}

// pollSubFlow 查询子流程执行记录状态并映射为步骤结果。
func (e *Engine) pollSubFlow(ctx context.Context, j stepJob) stepResult {
	var run po.FlowRun
	if err := e.db.WithContext(ctx).Where("id = ?", j.externalRef).Limit(1).Find(&run).Error; err != nil {
		// 查询失败（数据库忙等）保持 RUNNING，下一轮重试。
		return stepResult{status: po.FlowStepRunning, message: "查询子流程失败: " + err.Error()}
	}
	if run.ID == "" {
		return stepFailed("子流程执行记录不存在: " + j.externalRef)
	}
	switch run.Status {
	case po.FlowPending, po.FlowRunning:
		return stepResult{status: po.FlowStepRunning}
	case po.FlowSucceeded:
		out := map[string]any{"flowRunId": run.ID, "flowId": run.FlowID}
		if strings.TrimSpace(run.ContextJSON) != "" {
			var ctxObj map[string]any
			if err := decodeJSONUseNumber([]byte(run.ContextJSON), &ctxObj); err == nil {
				out["context"] = ctxObj
				if steps, ok := ctxObj["steps"]; ok {
					out["steps"] = steps
				}
			}
		}
		return stepResult{status: po.FlowStepSucceeded, output: out}
	case po.FlowCancelled:
		return stepFailed("子流程已取消")
	default: // FAILED
		msg := strings.TrimSpace(run.FailureReason)
		if msg == "" {
			msg = strings.TrimSpace(run.Message)
		}
		if msg == "" {
			msg = "子流程执行失败"
		}
		return stepFailed(msg)
	}
}

// cancelSubFlow 尽力取消仍在执行的子流程（失败只记日志）。
func (e *Engine) cancelSubFlow(runID, operator string) {
	if runID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), defaultOpTimeout)
	defer cancel()
	if err := e.Cancel(ctx, runID, operator); err != nil && err != ErrRunNotActive {
		logger.Warn("flowengine: cancel sub flow %s failed: %v", runID, err)
	}
}

// flowHTTPClient http 步骤共用客户端：不加全局 Timeout，由步骤 ctx 控制时限。
var flowHTTPClient = &http.Client{}

// startHTTP 执行一次 HTTP 请求（同步步骤）。
func (e *Engine) startHTTP(ctx context.Context, j stepJob) stepResult {
	var cfg HTTPConfig
	if err := json.Unmarshal(j.step.Config, &cfg); err != nil {
		return stepFailed("HTTP 配置不合法")
	}
	data, err := j.env.templateData()
	if err != nil {
		return stepFailed("参数模板渲染失败: " + err.Error())
	}
	url, err := renderString(cfg.URL, data)
	if err != nil {
		return stepFailed("HTTP url 模板渲染失败: " + err.Error())
	}
	if err := validateHTTPURL(url); err != nil {
		return stepFailed("HTTP url 不合法: " + err.Error())
	}
	body, err := renderString(cfg.Body, data)
	if err != nil {
		return stepFailed("HTTP 请求体模板渲染失败: " + err.Error())
	}
	method := strings.ToUpper(strings.TrimSpace(cfg.Method))
	if method == "" {
		method = http.MethodGet
	}
	var bodyReader io.Reader
	if body != "" {
		bodyReader = bytes.NewReader([]byte(body))
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return stepFailed("HTTP 请求构造失败: " + err.Error())
	}
	for k, v := range cfg.Headers {
		val, err := renderString(v, data)
		if err != nil {
			return stepFailed("HTTP 请求头模板渲染失败: " + err.Error())
		}
		req.Header.Set(k, val)
	}

	resp, err := flowHTTPClient.Do(req)
	if err != nil {
		return stepFailed("HTTP 请求失败: " + err.Error())
	}
	defer resp.Body.Close()

	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, MaxHTTPResponseBytes+1))
	if readErr != nil {
		return stepFailed("读取 HTTP 响应失败: " + readErr.Error())
	}
	truncated := false
	if len(raw) > MaxHTTPResponseBytes {
		raw = raw[:MaxHTTPResponseBytes]
		truncated = true
	}

	if !httpStatusAccepted(resp.StatusCode, cfg.SuccessStatus) {
		preview := string(raw)
		if runes := []rune(preview); len(runes) > 200 {
			preview = string(runes[:200]) + "…"
		}
		return stepFailed(fmt.Sprintf("HTTP 请求失败（状态码 %d）: %s", resp.StatusCode, preview))
	}

	out := map[string]any{
		"statusCode": resp.StatusCode,
		"body":       string(raw),
	}
	if truncated {
		out["truncated"] = true
	}
	if len(raw) > 0 {
		var parsed any
		if err := decodeJSONUseNumber(raw, &parsed); err == nil {
			out["json"] = parsed
		}
	}
	return stepResult{status: po.FlowStepSucceeded, output: out}
}

func httpStatusAccepted(code int, successStatus []int) bool {
	if len(successStatus) > 0 {
		for _, s := range successStatus {
			if code == s {
				return true
			}
		}
		return false
	}
	return code >= 200 && code < 300
}

// startNotify 通过报警 Webhook 同步发送一条通知（同步步骤）。
func (e *Engine) startNotify(ctx context.Context, j stepJob) stepResult {
	var cfg NotifyConfig
	if err := json.Unmarshal(j.step.Config, &cfg); err != nil {
		return stepFailed("通知配置不合法")
	}
	data, err := j.env.templateData()
	if err != nil {
		return stepFailed("参数模板渲染失败: " + err.Error())
	}
	title, err := renderString(cfg.Title, data)
	if err != nil {
		return stepFailed("通知标题模板渲染失败: " + err.Error())
	}
	content, err := renderString(cfg.Content, data)
	if err != nil {
		return stepFailed("通知内容模板渲染失败: " + err.Error())
	}
	level, err := renderString(cfg.Level, data)
	if err != nil {
		return stepFailed("通知级别模板渲染失败: " + err.Error())
	}
	title = strings.TrimSpace(title)
	content = strings.TrimSpace(content)
	level = strings.TrimSpace(level)
	if content == "" {
		return stepFailed("通知内容为空")
	}
	if level == "" {
		level = "warning"
	}

	var webhooks []po.AlarmWebhook
	if cfg.WebhookID != "" {
		var wh po.AlarmWebhook
		if err := e.db.WithContext(ctx).Where("id = ?", cfg.WebhookID).Limit(1).Find(&wh).Error; err != nil {
			return stepFailed("查询报警 Webhook 失败: " + err.Error())
		}
		if wh.ID == "" {
			return stepFailed("报警 Webhook 不存在: " + cfg.WebhookID)
		}
		if wh.Status != 1 {
			return stepFailed("报警 Webhook 已停用: " + wh.Name)
		}
		webhooks = []po.AlarmWebhook{wh}
	} else {
		if err := e.db.WithContext(ctx).Where("status = ?", 1).Order("created_at ASC, id ASC").Find(&webhooks).Error; err != nil {
			return stepFailed("查询报警 Webhook 失败: " + err.Error())
		}
		if len(webhooks) == 0 {
			return stepFailed("没有启用的报警 Webhook")
		}
	}

	nowStr := e.now().Format(dbTimeLayout)
	targetName := title
	if targetName == "" {
		targetName = j.env.flowName
	}
	if targetName == "" {
		targetName = j.runID
	}
	ev := alarm.Event{
		AlarmID:        "flow:" + j.runID + ":" + j.step.ID,
		TargetID:       j.runID,
		TargetName:     targetName,
		TargetType:     alarm.TypeFlow,
		AlarmType:      alarm.TypeFlowNotify,
		Level:          level,
		Content:        content,
		Status:         alarm.StatusActive,
		FirstOccurTime: nowStr,
		LastOccurTime:  nowStr,
		OccurredAt:     e.now(),
	}

	sent := 0
	var failures []string
	ids := make([]string, 0, len(webhooks))
	for i := range webhooks {
		ids = append(ids, webhooks[i].ID)
		if err := notify.SendOnceContext(ctx, &webhooks[i], ev); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %s", webhooks[i].Name, err.Error()))
			continue
		}
		sent++
	}
	out := map[string]any{
		"sent":       sent,
		"failed":     len(failures),
		"webhookIds": ids,
	}
	if len(failures) > 0 {
		detail := strings.Join(failures, "; ")
		if runes := []rune(detail); len(runes) > 300 {
			detail = string(runes[:300]) + "…"
		}
		return stepResult{
			status:  po.FlowStepFailed,
			output:  out,
			message: fmt.Sprintf("通知发送失败（成功 %d / 共 %d）: %s", sent, len(webhooks), detail),
		}
	}
	return stepResult{status: po.FlowStepSucceeded, output: out}
}
