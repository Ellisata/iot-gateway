// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dop251/goja"

	"iot-gateway/logger"
	"iot-gateway/model/po"
)

const (
	// scriptMaxLogLines 单次脚本执行里 ctx.log 最多输出的行数。
	scriptMaxLogLines = 50
	// defaultScriptTimeout 步骤没有显式 timeoutMs 时的 goja 中断时限。
	defaultScriptTimeout = 2 * time.Second
)

var errScriptTimeout = errors.New("script timeout")

// ValidateScript 校验脚本源码（语法层，不执行脚本）。保存流程定义时调用；
// 运行期由 executeJob 在独立的 goja VM 里执行 function run(ctx)。
func ValidateScript(src string) error {
	if strings.TrimSpace(src) == "" {
		return errors.New("脚本不能为空")
	}
	if len(src) > MaxScriptBytes {
		return fmt.Errorf("脚本超过 %d 字节上限", MaxScriptBytes)
	}
	if _, err := goja.Compile("flow-script.js", src, false); err != nil {
		return fmt.Errorf("脚本语法错误: %s", cleanScriptError(err))
	}
	return nil
}

// runScriptStep 在一次性 goja VM 里执行脚本步骤。
//
// 沙箱约束与 parser/script 一致：只注入 ctx 普通对象（run/params/steps/log），
// 不提供 require/文件/网络/Go 对象；有硬超时（goja Interrupt），超时后该 VM
// 即废弃；每次执行新建 VM（不同流程的脚本步骤可能并发）。
//
// 契约：脚本必须定义 function run(ctx)。抛异常 → 步骤失败；返回对象直接作为
// 步骤输出，返回其他 JSON 值放在 output.result 下，返回 undefined/null 无输出。
func (e *Engine) runScriptStep(ctx context.Context, j stepJob) (res stepResult) {
	defer func() {
		if r := recover(); r != nil {
			res = stepFailed(fmt.Sprintf("脚本执行异常: %v", r))
		}
	}()

	var cfg ScriptConfig
	if err := json.Unmarshal(j.step.Config, &cfg); err != nil || strings.TrimSpace(cfg.Script) == "" {
		return stepFailed("脚本配置不合法")
	}
	if len(cfg.Script) > MaxScriptBytes {
		return stepFailed(fmt.Sprintf("脚本超过 %d 字节上限", MaxScriptBytes))
	}

	timeout := EffectiveTimeout(&j.step)
	if timeout <= 0 {
		timeout = defaultScriptTimeout
	}
	if deadline, ok := ctx.Deadline(); ok {
		if d := time.Until(deadline); d > 0 && d < timeout {
			timeout = d
		}
	}

	program, err := goja.Compile("flow-script.js", cfg.Script, false)
	if err != nil {
		return stepFailed("脚本编译失败: " + cleanScriptError(err))
	}
	vm := goja.New()
	if _, err := vm.RunProgram(program); err != nil {
		return stepFailed("脚本加载失败: " + cleanScriptError(err))
	}
	fnVal := vm.Get("run")
	if fnVal == nil || goja.IsUndefined(fnVal) || goja.IsNull(fnVal) {
		return stepFailed("脚本必须定义 function run(ctx)")
	}
	fn, ok := goja.AssertFunction(fnVal)
	if !ok {
		return stepFailed("脚本的 run 不是函数")
	}

	runObj := vm.NewObject()
	_ = runObj.Set("id", j.env.runID)
	_ = runObj.Set("flowId", j.env.flowID)
	_ = runObj.Set("flowName", j.env.flowName)
	_ = runObj.Set("source", j.env.source)
	_ = runObj.Set("operator", j.env.operator)

	ctxObj := vm.NewObject()
	_ = ctxObj.Set("run", runObj)
	_ = ctxObj.Set("params", scriptJSONValue(vm, j.env.paramsJSON))
	_ = ctxObj.Set("steps", scriptContextSteps(vm, j.env.contextJSON))
	logCount := 0
	_ = ctxObj.Set("log", func(call goja.FunctionCall) goja.Value {
		logCount++
		if logCount <= scriptMaxLogLines {
			args := make([]string, 0, len(call.Arguments))
			for _, a := range call.Arguments {
				args = append(args, a.String())
			}
			logger.Info("flow script [%s/%s]: %s", j.runID, j.step.ID, strings.Join(args, " "))
			if logCount == scriptMaxLogLines {
				logger.Warn("flow script [%s/%s]: 日志超过 %d 条，后续输出已抑制", j.runID, j.step.ID, scriptMaxLogLines)
			}
		}
		return goja.Undefined()
	})

	interrupted := make(chan struct{})
	timer := time.AfterFunc(timeout, func() {
		vm.Interrupt(errScriptTimeout)
		close(interrupted)
	})
	val, callErr := fn(goja.Undefined(), ctxObj)
	if !timer.Stop() {
		<-interrupted
	}
	vm.ClearInterrupt()

	if callErr != nil {
		var ie *goja.InterruptedError
		if errors.As(callErr, &ie) && ie.Value() == errScriptTimeout {
			return stepFailed(fmt.Sprintf("脚本执行超时（%s）", timeout))
		}
		return stepFailed("脚本执行失败: " + cleanScriptError(callErr))
	}
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return stepResult{status: po.FlowStepSucceeded}
	}

	exported := val.Export()
	var output map[string]any
	if obj, ok := exported.(map[string]any); ok {
		output = obj
	} else {
		output = map[string]any{"result": exported}
	}
	raw, err := json.Marshal(output)
	if err != nil {
		return stepFailed("脚本返回值无法序列化为 JSON: " + err.Error())
	}
	if len(raw) > MaxScriptOutputBytes {
		return stepFailed(fmt.Sprintf("脚本返回值超过 %d 字节上限", MaxScriptOutputBytes))
	}
	var normalized map[string]any
	if err := json.Unmarshal(raw, &normalized); err != nil {
		return stepFailed("脚本返回值无法序列化为 JSON: " + err.Error())
	}
	return stepResult{status: po.FlowStepSucceeded, output: normalized}
}

// scriptJSONValue 把 JSON 文本解码成 goja 值；空串/坏 JSON 退化为空对象。
func scriptJSONValue(vm *goja.Runtime, raw string) goja.Value {
	if strings.TrimSpace(raw) == "" {
		return vm.NewObject()
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return vm.NewObject()
	}
	if v == nil {
		return goja.Null()
	}
	return toScriptValue(vm, v)
}

// scriptContextSteps 取出流程上下文里的 steps 对象（未定义时返回空对象）。
func scriptContextSteps(vm *goja.Runtime, contextJSON string) goja.Value {
	val := scriptJSONValue(vm, contextJSON)
	obj, ok := val.(*goja.Object)
	if !ok {
		return vm.NewObject()
	}
	steps := obj.Get("steps")
	if steps == nil || goja.IsUndefined(steps) || goja.IsNull(steps) {
		return vm.NewObject()
	}
	return steps
}

// toScriptValue 把 UseNumber 解码出的 JSON 转成 goja 值：整数能放进 int64 就
// 用 int64，避免设备 ID / 大时间戳经 float64 失真（与 parser/script 同口径）。
func toScriptValue(vm *goja.Runtime, v any) goja.Value {
	switch t := v.(type) {
	case map[string]any:
		obj := vm.NewObject()
		for k, val := range t {
			_ = obj.Set(k, toScriptValue(vm, val))
		}
		return obj
	case []any:
		arr := make([]any, len(t))
		for i, val := range t {
			arr[i] = toScriptValue(vm, val)
		}
		return vm.ToValue(arr)
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return vm.ToValue(i)
		}
		if f, err := t.Float64(); err == nil {
			return vm.ToValue(f)
		}
		return vm.ToValue(t.String())
	default:
		return vm.ToValue(v)
	}
}

// cleanScriptError 去掉 goja 异常里的超长堆栈，只保留首行与位置信息。
func cleanScriptError(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
