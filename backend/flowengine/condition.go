// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"iot-gateway/model/po"
)

// condition 步骤（流程条件分支）
//
// 表达式用与参数模板相同的 Go text/template 语法（params / steps / run），
// 渲染结果必须是布尔文本：true 走 next，false 走 elseNext（为空表示流程结束）。
// 与 fork/join 不同，condition 是顺序分支：每次只走一条路径，两条路径汇合到同一
// 步骤不需要 join。

// runConditionStep 渲染条件表达式并转成布尔结果。
func (e *Engine) runConditionStep(_ context.Context, j stepJob) stepResult {
	var cfg ConditionConfig
	if err := json.Unmarshal(j.step.Config, &cfg); err != nil || strings.TrimSpace(cfg.Expr) == "" {
		return stepFailed("条件配置不合法")
	}
	data, err := j.env.templateData()
	if err != nil {
		return stepFailed(err.Error())
	}
	rendered, err := renderString(cfg.Expr, data)
	if err != nil {
		return stepFailed("条件表达式渲染失败: " + err.Error())
	}
	result, err := parseConditionResult(rendered)
	if err != nil {
		return stepFailed(err.Error())
	}
	return stepResult{
		status: po.FlowStepSucceeded,
		output: map[string]any{"result": result},
	}
}

// parseConditionResult 把渲染后的条件文本解析为布尔值。
func parseConditionResult(rendered string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(rendered)) {
	case "true", "1", "yes", "on":
		return true, nil
	case "false", "0", "no", "off":
		return false, nil
	case "":
		return false, fmt.Errorf("条件表达式渲染结果为空（应输出 true / false）")
	default:
		return false, fmt.Errorf("条件表达式结果「%s」不是布尔值（应输出 true / false）", strings.TrimSpace(rendered))
	}
}
