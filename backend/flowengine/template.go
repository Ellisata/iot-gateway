// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"text/template"
)

// 参数模板（flowengine P3）
//
// 步骤配置里的字符串字段可用 Go text/template 语法引用触发参数与已完成步骤
// 的输出，例如：
//
//	{"value":"{{params.bin}}"}
//	{"url":"http://mes/api/jobs/{{steps.load.robotTaskRunId}}"}
//
// 可用变量：
//   - params：流程触发参数（flow_run.params_json）
//   - steps： 已完成步骤的输出（flow_run.context_json.steps.<stepId>）
//   - run：   当前执行的基本信息（id / flowId / flowName / source / operator）
//
// 缺失的键按错误处理（missingkey=error），避免拼错参数名被静默渲染成空串。
// 保存定义时只做语法校验（validateTemplateSyntax），引用是否存在要到执行时才知道。

// parseTemplate 解析模板。data 为 nil 时仅用于语法校验（变量函数返回 nil）。
//
// text/template 把裸标识符当函数调用，因此这里把 params/steps/run 注册成
// 零参函数返回对应数据，使配置里可直接写 {{params.bin}} / {{steps.prev.ok}}；
// 也支持显式写法 {{.params.bin}}（点号直接取模板数据根）。
func parseTemplate(tpl string, data map[string]any) (*template.Template, error) {
	get := func(key string) any {
		if data == nil {
			return nil
		}
		return data[key]
	}
	funcs := template.FuncMap{
		// json 把任意值序列化为 JSON 字符串，便于在文本类字段（如 HTTP body）里拼装。
		"json": func(v any) (string, error) {
			b, err := json.Marshal(v)
			if err != nil {
				return "", err
			}
			return string(b), nil
		},
		"params": func() any { return get("params") },
		"steps":  func() any { return get("steps") },
		"run":    func() any { return get("run") },
	}
	return template.New("tpl").Option("missingkey=error").Funcs(funcs).Parse(tpl)
}

// validateTemplateSyntax 检查模板语法（只解析不执行）。无模板标记时直接通过。
func validateTemplateSyntax(tpl string) error {
	if !strings.Contains(tpl, "{{") {
		return nil
	}
	_, err := parseTemplate(tpl, nil)
	return err
}

// validateJSONTemplateStrings 递归校验一段 JSON 里所有字符串值的模板语法。
func validateJSONTemplateStrings(raw []byte) error {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return err
	}
	return validateTemplateValue(v)
}

func validateTemplateValue(v any) error {
	switch tv := v.(type) {
	case string:
		return validateTemplateSyntax(tv)
	case []any:
		for _, item := range tv {
			if err := validateTemplateValue(item); err != nil {
				return err
			}
		}
	case map[string]any:
		for _, item := range tv {
			if err := validateTemplateValue(item); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateHTTPURL 校验不含模板的静态 URL：仅接受 http/https 且包含主机名。
func validateHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("仅支持 http/https 协议")
	}
	if u.Host == "" {
		return fmt.Errorf("缺少主机名")
	}
	return nil
}

// templateData 从执行环境构造模板数据。
func (env scriptEnv) templateData() (map[string]any, error) {
	params := map[string]any{}
	if strings.TrimSpace(env.paramsJSON) != "" {
		if err := decodeJSONUseNumber([]byte(env.paramsJSON), &params); err != nil {
			return nil, fmt.Errorf("流程参数不是合法 JSON: %w", err)
		}
	}
	steps := map[string]any{}
	if strings.TrimSpace(env.contextJSON) != "" {
		var ctx map[string]any
		if err := decodeJSONUseNumber([]byte(env.contextJSON), &ctx); err == nil {
			if s, ok := ctx["steps"].(map[string]any); ok {
				steps = s
			}
		}
	}
	return map[string]any{
		"params": params,
		"steps":  steps,
		"run": map[string]any{
			"id":       env.runID,
			"flowId":   env.flowID,
			"flowName": env.flowName,
			"source":   env.source,
			"operator": env.operator,
		},
	}, nil
}

// renderString 渲染单个模板字符串。无模板标记时原样返回。
func renderString(tpl string, data map[string]any) (string, error) {
	if !strings.Contains(tpl, "{{") {
		return tpl, nil
	}
	t, err := parseTemplate(tpl, data)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// renderJSONValue 递归渲染 JSON 值里的字符串叶子，返回渲染后的值。
func renderJSONValue(v any, data map[string]any) (any, error) {
	switch tv := v.(type) {
	case string:
		return renderString(tv, data)
	case []any:
		out := make([]any, len(tv))
		for i, item := range tv {
			r, err := renderJSONValue(item, data)
			if err != nil {
				return nil, err
			}
			out[i] = r
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(tv))
		for k, item := range tv {
			r, err := renderJSONValue(item, data)
			if err != nil {
				return nil, err
			}
			out[k] = r
		}
		return out, nil
	default:
		return v, nil
	}
}

// renderJSONRaw 解析一段 JSON 并递归渲染其中的模板字符串。
func renderJSONRaw(raw []byte, data map[string]any) (any, error) {
	var v any
	if err := decodeJSONUseNumber(raw, &v); err != nil {
		return nil, err
	}
	return renderJSONValue(v, data)
}

func decodeJSONUseNumber(raw []byte, out any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(out)
}
