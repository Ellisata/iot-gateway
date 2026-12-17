// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

// Package flowengine 通用任务调度引擎。
//
// 它把一份流程定义（步骤序列 + 可选的失败分支）变成可跟踪的执行生命周期：
//   - flow_def 保存可复用定义，flow_run 保存每次执行的参数/定义快照；
//   - 调度协程用固定节拍扫描 PENDING/RUNNING 的执行，逐步推进；
//   - 步骤 I/O 在工作协程里执行（不阻塞调度），结果回传后由调度协程串行落库；
//   - 步骤类型：robot_task / write_point / delay / wait_point / script；
//   - robot_task 步骤是异步的：Start 快速提交机器人任务并记录 external_ref，
//     之后每轮巡检按 external_ref 查询机器人任务终态；
//   - wait_point 步骤等待点位满足 DNF 条件：采集记录由 PushRecords 喂入内存
//     样本（时间戳晚于步骤开始才计入），调度协程每轮检查条件；
//   - 流程定义可声明互斥资源（Resources + ResourcePolicy）：PENDING 执行在
//     资源全部可用时才进入 RUNNING，终态/取消时释放，避免同一机器人/工位并发；
//   - 定时调度（flow_schedule）按 5 段 cron 表达式拉起流程；
//   - 网关重启后：PENDING 执行继续；RUNNING 的 robot_task 步骤按 external_ref
//     恢复跟踪、wait_point 步骤继续等待新样本，其余执行中的步骤判失败
//     （无法确认是否已触达设备）。
//
// 引擎不直接依赖 service：写点与机器人任务能力由 main 通过 BindWriter /
// BindRobotTask 延迟绑定，定时调度拉起能力由 BindScheduleLauncher 绑定，
// 避免 collector → sink → engine → service → collector 的构造环（与 taskengine 同构）。
package flowengine

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"iot-gateway/triggerrule"
)

// 步骤类型。
const (
	StepTypeRobotTask  = "robot_task"
	StepTypeWritePoint = "write_point"
	StepTypeDelay      = "delay"
	StepTypeWaitPoint  = "wait_point"
	StepTypeScript     = "script"
	StepTypeSubFlow    = "sub_flow"
	StepTypeHTTP       = "http"
	StepTypeNotify     = "notify"
	StepTypeFork       = "fork"
	StepTypeJoin       = "join"
	StepTypeForEach    = "for_each"
	StepTypeActionGoal = "action_goal"
	StepTypeCondition  = "condition"
)

// 资源占用策略：资源不可用时排队等待（默认）或直接失败。
const (
	ResourcePolicyQueue  = "queue"
	ResourcePolicyReject = "reject"
)

// MaxSteps 单个流程的步骤上限。
const MaxSteps = 50

// MaxWriteItems write_point 步骤单次下发点位上限（与 ControlService 的单项上限一致）。
const MaxWriteItems = 50

// MaxTimeoutMS 单步骤超时上限（24 小时）。
const MaxTimeoutMS = 86400000

// MaxResources 单个流程声明的互斥资源名上限。
const MaxResources = 10

// MaxScriptBytes script 步骤脚本源码上限。
const MaxScriptBytes = 64 * 1024

// MaxScriptOutputBytes script 步骤返回值序列化后的上限。
const MaxScriptOutputBytes = 64 * 1024

// MaxHTTPBodyBytes http 步骤请求体上限；MaxHTTPResponseBytes 响应体读取上限（超出截断）。
const (
	MaxHTTPBodyBytes     = 64 * 1024
	MaxHTTPResponseBytes = 64 * 1024
)

// MaxNotifyBytes notify 步骤通知正文上限；MaxRobotGoalBytes robot_task 覆盖 goal 上限；
// MaxConditionBytes condition 步骤条件表达式上限。
const (
	MaxNotifyBytes    = 8 * 1024
	MaxRobotGoalBytes = 64 * 1024
	MaxConditionBytes = 2048
)

// P4 限制：并行分支数 / for_each 迭代数 / for_each 并发度上限。
const (
	MaxForkBranches    = 8
	MaxForEachItems    = 20
	MaxForEachParallel = 8
)

// join 汇合策略：all（全部分支成功，默认）/ any（任一分支成功即可）。
const (
	JoinModeAll = "all"
	JoinModeAny = "any"
)

var stepIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

var resourceNamePattern = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}_.:-]{0,63}$`)

// Definition 流程定义：steps 是步骤集合，执行顺序由每个步骤的 Next 显式决定
// （空串表示该步骤成功后流程结束）；OnFailure 可指向任意步骤作为失败分支入口。
// 不再按数组顺序自动补 Next —— 否则无法表达"成功即结束"，失败分支步骤也会被
// 串进主路径。
//
// Resources 是流程级互斥资源名集合（自由命名，如 robot-a / cnc-1）：执行进入
// RUNNING 前一次性整体占用，全部可用才启动；流程结束或取消时释放。
// ResourcePolicy 决定资源不可用时的行为：queue（默认，PENDING 排队等待）或
// reject（立即以失败结束，message 说明被占用的资源）。
type Definition struct {
	Steps          []StepDef `json:"steps"`
	Resources      []string  `json:"resources,omitempty"`
	ResourcePolicy string    `json:"resourcePolicy,omitempty"`
}

// StepDef 单个步骤定义。
type StepDef struct {
	ID        string          `json:"id"`
	Name      string          `json:"name,omitempty"`
	Type      string          `json:"type"`
	Config    json.RawMessage `json:"config,omitempty"`
	TimeoutMS int             `json:"timeoutMs,omitempty"`
	Next      string          `json:"next,omitempty"`
	// ElseNext 仅 condition 步骤使用：条件为假时的下一步（为空表示流程结束）。
	ElseNext  string `json:"elseNext,omitempty"`
	OnFailure string `json:"onFailure,omitempty"`
}

// RobotTaskConfig robot_task 步骤配置：按任务定义 ID 执行一次机器人任务。
// Goal 可选：覆盖任务定义里保存的 goal（支持参数模板，见 template.go）。
type RobotTaskConfig struct {
	TaskDefID string          `json:"taskDefId"`
	Goal      json.RawMessage `json:"goal,omitempty"`
}

// WritePointItem 一条点位下发项。
type WritePointItem struct {
	DeviceAddressID string `json:"deviceAddressId"`
	Value           string `json:"value"`
}

// WritePointConfig write_point 步骤配置：向一台设备下发一组点位值。
type WritePointConfig struct {
	DeviceID string           `json:"deviceId"`
	Items    []WritePointItem `json:"items"`
}

// DelayConfig delay 步骤配置：等待指定毫秒数。
type DelayConfig struct {
	DurationMS int `json:"durationMs"`
}

// WaitPointConfig wait_point 步骤配置：等待点位满足 DNF 条件（组间 OR、组内
// AND，与事件触发规则的条件结构一致，复用 triggerrule 的比较语义）。
//
// 只有步骤开始之后到达的采集记录才计入样本；条件中的任一点位样本陈旧
// （超过 3 个采集周期）或质量不可用都按不满足处理。
type WaitPointConfig struct {
	Conditions triggerrule.Conditions `json:"conditions"`
}

// ScriptConfig script 步骤配置：在 goja 沙箱里执行 function run(ctx)。
//
// ctx 提供 run（执行信息）、params（触发参数）、steps（已完成步骤输出）、
// log(...)；抛异常即步骤失败，返回值作为步骤输出（对象直接作为输出对象，
// 其他值放在 result 字段）。
type ScriptConfig struct {
	Script string `json:"script"`
}

// SubFlowConfig sub_flow 步骤配置：调用另一个流程定义。
//
// Wait 缺省 true：子流程执行到终态时步骤才结束（失败按钮走 onFailure）；
// Wait=false 只创建子流程执行并立即成功，返回子流程执行 ID。Params 是传给
// 子流程的参数 JSON 对象（字符串值支持模板，见 template.go）。
type SubFlowConfig struct {
	FlowID string          `json:"flowId"`
	Params json.RawMessage `json:"params,omitempty"`
	Wait   *bool           `json:"wait,omitempty"`
}

// HTTPConfig http 步骤配置：发起一次 HTTP 请求。
//
// 默认 2xx 为成功；SuccessStatus 可指定额外/精确的期望状态码。URL、headers
// 值、body 均支持参数模板。
type HTTPConfig struct {
	Method        string            `json:"method"`
	URL           string            `json:"url"`
	Headers       map[string]string `json:"headers,omitempty"`
	Body          string            `json:"body,omitempty"`
	SuccessStatus []int             `json:"successStatus,omitempty"`
}

// NotifyConfig notify 步骤配置：通过报警 Webhook 发送一条通知。
//
// WebhookID 为空时发送到全部启用的报警 Webhook；Title 显示为通知的目标名称，
// Content 为正文，Level 缺省 warning；三者都支持参数模板。
type NotifyConfig struct {
	WebhookID string `json:"webhookId,omitempty"`
	Title     string `json:"title,omitempty"`
	Content   string `json:"content"`
	Level     string `json:"level,omitempty"`
}

// ForkConfig fork 步骤配置：并行启动多条分支，每条分支从 branches 里的步骤 ID
// 开始沿 next 执行，必须到达 join 指向的 join 步骤；fork 自身立即完成。
// fork 步骤的 next 必须为空（后续主路径由 join 步骤的 next 接管）。
type ForkConfig struct {
	Branches []string `json:"branches"`
	Join     string   `json:"join"`
}

// JoinConfig join 步骤配置：等待 forkId 对应的并行分支。
// Mode 取 all（全部分支成功才继续，任一分失败则 join 失败）或 any（任一分支
// 成功即继续并取消其余分支；全部分支失败则 join 失败）。
type JoinConfig struct {
	ForkID string `json:"forkId"`
	Mode   string `json:"mode,omitempty"`
}

// ForEachConfig for_each 步骤配置：对 items 数组逐项启动子流程执行并等待全部完成。
//
// Items 可以是 JSON 数组（元素任意，字符串内支持参数模板），也可以是渲染后得到
// JSON 数组文本的模板字符串（如引用 params.bins）。每个子流程参数为 Params
// （按父流程参数渲染）附加 item / index / total。Parallel 为并发子流程数（默认 1，
// 最大 8）；ContinueOnError 为 true 时单个子流程失败不使步骤失败，只在输出汇总。
type ForEachConfig struct {
	FlowID          string          `json:"flowId"`
	Items           json.RawMessage `json:"items"`
	Params          json.RawMessage `json:"params,omitempty"`
	Parallel        int             `json:"parallel,omitempty"`
	ContinueOnError bool            `json:"continueOnError,omitempty"`
}

// ConditionConfig condition 步骤配置：Expr 是 Go text/template 表达式（数据同
// 参数模板：params / steps / run），渲染结果必须为布尔文本（true/false、1/0、
// yes/no、on/off），其中 true 走 next，false 走 elseNext。例如：
//
//	{{eq (index params "bin") "A"}}
//	{{if gt (index steps.prev "count") 3}}true{{else}}false{{end}}
type ConditionConfig struct {
	Expr string `json:"expr"`
}

// ActionGoalConfig action_goal 步骤配置：直接把一条 goal 提交给设备协议动作
// （driver.Actioner），无需预先创建机器人任务定义。复用机器人任务执行记录与
// 状态跟踪（externalRef 为 robotTaskRun.id）；Goal 为 JSON 对象且支持参数模板。
type ActionGoalConfig struct {
	DeviceID        string          `json:"deviceId"`
	ActionName      string          `json:"actionName"`
	Goal            json.RawMessage `json:"goal,omitempty"`
	TaskTimeoutMS   int             `json:"taskTimeoutMs,omitempty"`
	StatusAddressID string          `json:"statusAddressId,omitempty"`
	CancelAddressID string          `json:"cancelAddressId,omitempty"`
}

// ParseDefinition 解析并校验流程定义的结构，返回归一化后的定义。
//
// 这里只做与数据库无关的结构与图校验（步骤 ID 唯一、类型/配置形态、引用目标
// 存在、无循环、全部步骤可达）；引用到的设备/点位/任务定义是否存在由服务层校验。
func ParseDefinition(raw []byte) (*Definition, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, fmt.Errorf("流程定义不能为空")
	}
	var def Definition
	if err := json.Unmarshal(raw, &def); err != nil {
		return nil, fmt.Errorf("流程定义不是合法 JSON: %w", err)
	}
	if len(def.Steps) == 0 {
		return nil, fmt.Errorf("至少需要一个步骤")
	}
	if len(def.Steps) > MaxSteps {
		return nil, fmt.Errorf("步骤不能超过 %d 个", MaxSteps)
	}

	byID := make(map[string]int, len(def.Steps))
	for i := range def.Steps {
		st := &def.Steps[i]
		st.ID = strings.TrimSpace(st.ID)
		st.Name = strings.TrimSpace(st.Name)
		st.Type = strings.TrimSpace(st.Type)
		st.Next = strings.TrimSpace(st.Next)
		st.ElseNext = strings.TrimSpace(st.ElseNext)
		st.OnFailure = strings.TrimSpace(st.OnFailure)
		if st.ID == "" {
			return nil, fmt.Errorf("第 %d 个步骤缺少 id", i+1)
		}
		if !stepIDPattern.MatchString(st.ID) {
			return nil, fmt.Errorf("步骤 id「%s」不合法（字母/数字开头，仅字母/数字/下划线/短横线，最长 64）", st.ID)
		}
		if _, dup := byID[st.ID]; dup {
			return nil, fmt.Errorf("步骤 id「%s」重复", st.ID)
		}
		byID[st.ID] = i
		if st.TimeoutMS < 0 || st.TimeoutMS > MaxTimeoutMS {
			return nil, fmt.Errorf("步骤「%s」超时时间必须在 0-%d 毫秒之间", st.ID, MaxTimeoutMS)
		}
		if err := validateStepConfig(st); err != nil {
			return nil, err
		}
	}

	// Next / OnFailure 引用校验：Next 为空表示流程在该步骤成功后结束。
	for i := range def.Steps {
		st := &def.Steps[i]
		if st.Next != "" {
			if _, ok := byID[st.Next]; !ok {
				return nil, fmt.Errorf("步骤「%s」的 next 指向不存在的步骤「%s」", st.ID, st.Next)
			}
			if st.Next == st.ID {
				return nil, fmt.Errorf("步骤「%s」的 next 不能指向自己", st.ID)
			}
		}
		if st.ElseNext != "" {
			if st.Type != StepTypeCondition {
				return nil, fmt.Errorf("步骤「%s」不是 condition 步骤，不能设置 elseNext", st.ID)
			}
			if _, ok := byID[st.ElseNext]; !ok {
				return nil, fmt.Errorf("步骤「%s」的 elseNext 指向不存在的步骤「%s」", st.ID, st.ElseNext)
			}
			if st.ElseNext == st.ID {
				return nil, fmt.Errorf("步骤「%s」的 elseNext 不能指向自己", st.ID)
			}
		}
		if st.OnFailure != "" {
			if _, ok := byID[st.OnFailure]; !ok {
				return nil, fmt.Errorf("步骤「%s」的 onFailure 指向不存在的步骤「%s」", st.ID, st.OnFailure)
			}
			if st.OnFailure == st.ID {
				return nil, fmt.Errorf("步骤「%s」的 onFailure 不能指向自己", st.ID)
			}
		}
	}

	// fork/join 交叉校验与分支路径检查。
	if err := validateForkJoin(&def, byID); err != nil {
		return nil, err
	}

	// 流程级资源：归一化、去重、校验命名与策略。
	def.ResourcePolicy = strings.TrimSpace(def.ResourcePolicy)
	if def.ResourcePolicy == "" {
		def.ResourcePolicy = ResourcePolicyQueue
	}
	if def.ResourcePolicy != ResourcePolicyQueue && def.ResourcePolicy != ResourcePolicyReject {
		return nil, fmt.Errorf("resourcePolicy 不支持「%s」（支持 queue / reject）", def.ResourcePolicy)
	}
	if len(def.Resources) > MaxResources {
		return nil, fmt.Errorf("资源不能超过 %d 个", MaxResources)
	}
	if len(def.Resources) > 0 {
		seenRes := make(map[string]struct{}, len(def.Resources))
		normalized := make([]string, 0, len(def.Resources))
		for i := range def.Resources {
			name := strings.TrimSpace(def.Resources[i])
			if name == "" {
				return nil, fmt.Errorf("第 %d 个资源名为空", i+1)
			}
			if !resourceNamePattern.MatchString(name) {
				return nil, fmt.Errorf("资源名「%s」不合法（字母/数字/中文开头，最长 64 位）", name)
			}
			if _, dup := seenRes[name]; dup {
				return nil, fmt.Errorf("资源「%s」重复", name)
			}
			seenRes[name] = struct{}{}
			normalized = append(normalized, name)
		}
		def.Resources = normalized
	}

	// 无环 + 全部步骤从第一个步骤可达（沿 next 与 onFailure 边走）。
	const (
		unvisited = 0
		visiting  = 1
		done      = 2
	)
	color := make(map[string]int, len(def.Steps))
	reachable := 0
	var dfs func(id string) error
	dfs = func(id string) error {
		switch color[id] {
		case visiting:
			return fmt.Errorf("步骤「%s」存在循环引用（next/onFailure）", id)
		case done:
			return nil
		}
		color[id] = visiting
		reachable++
		st := &def.Steps[byID[id]]
		for _, target := range stepEdges(st) {
			if target == "" {
				continue
			}
			if err := dfs(target); err != nil {
				return err
			}
		}
		color[id] = done
		return nil
	}
	if err := dfs(def.Steps[0].ID); err != nil {
		return nil, err
	}
	if reachable != len(def.Steps) {
		for i := range def.Steps {
			if color[def.Steps[i].ID] == unvisited {
				return nil, fmt.Errorf("步骤「%s」不可达：无法从第一个步骤经 next/onFailure 到达", def.Steps[i].ID)
			}
		}
	}
	return &def, nil
}

func validateStepConfig(st *StepDef) error {
	raw := strings.TrimSpace(string(st.Config))
	switch st.Type {
	case StepTypeRobotTask:
		var cfg RobotTaskConfig
		if raw == "" || json.Unmarshal([]byte(raw), &cfg) != nil {
			return fmt.Errorf("步骤「%s」的机器人任务配置不合法", st.ID)
		}
		cfg.TaskDefID = strings.TrimSpace(cfg.TaskDefID)
		if cfg.TaskDefID == "" {
			return fmt.Errorf("步骤「%s」缺少 taskDefId", st.ID)
		}
		if len(cfg.Goal) > 0 {
			goal := strings.TrimSpace(string(cfg.Goal))
			if goal == "" || goal == "null" {
				cfg.Goal = nil
			} else {
				if len(goal) > MaxRobotGoalBytes {
					return fmt.Errorf("步骤「%s」的 goal 超过 %d 字节上限", st.ID, MaxRobotGoalBytes)
				}
				var obj map[string]json.RawMessage
				if err := json.Unmarshal([]byte(goal), &obj); err != nil || obj == nil {
					return fmt.Errorf("步骤「%s」的 goal 必须是 JSON 对象", st.ID)
				}
				if err := validateJSONTemplateStrings(cfg.Goal); err != nil {
					return fmt.Errorf("步骤「%s」的 goal 模板不合法: %s", st.ID, err.Error())
				}
				cfg.Goal = json.RawMessage(goal)
			}
		}
		st.Config = mustNormalizeJSON(cfg)
	case StepTypeWritePoint:
		var cfg WritePointConfig
		if raw == "" || json.Unmarshal([]byte(raw), &cfg) != nil {
			return fmt.Errorf("步骤「%s」的点位下发配置不合法", st.ID)
		}
		cfg.DeviceID = strings.TrimSpace(cfg.DeviceID)
		if cfg.DeviceID == "" {
			return fmt.Errorf("步骤「%s」缺少 deviceId", st.ID)
		}
		if len(cfg.Items) == 0 {
			return fmt.Errorf("步骤「%s」至少需要一个下发点位", st.ID)
		}
		if len(cfg.Items) > MaxWriteItems {
			return fmt.Errorf("步骤「%s」下发点位不能超过 %d 个", st.ID, MaxWriteItems)
		}
		seen := make(map[string]struct{}, len(cfg.Items))
		for j := range cfg.Items {
			cfg.Items[j].DeviceAddressID = strings.TrimSpace(cfg.Items[j].DeviceAddressID)
			if cfg.Items[j].DeviceAddressID == "" {
				return fmt.Errorf("步骤「%s」第 %d 个下发点位缺少 deviceAddressId", st.ID, j+1)
			}
			if _, dup := seen[cfg.Items[j].DeviceAddressID]; dup {
				return fmt.Errorf("步骤「%s」下发点位 %s 重复", st.ID, cfg.Items[j].DeviceAddressID)
			}
			if err := validateTemplateSyntax(cfg.Items[j].Value); err != nil {
				return fmt.Errorf("步骤「%s」第 %d 个下发值模板不合法: %s", st.ID, j+1, err.Error())
			}
			seen[cfg.Items[j].DeviceAddressID] = struct{}{}
		}
		st.Config = mustNormalizeJSON(cfg)
	case StepTypeDelay:
		var cfg DelayConfig
		if raw == "" || json.Unmarshal([]byte(raw), &cfg) != nil {
			return fmt.Errorf("步骤「%s」的延时配置不合法", st.ID)
		}
		if cfg.DurationMS <= 0 || cfg.DurationMS > MaxTimeoutMS {
			return fmt.Errorf("步骤「%s」的 durationMs 必须在 1-%d 之间", st.ID, MaxTimeoutMS)
		}
		st.Config = mustNormalizeJSON(cfg)
	case StepTypeWaitPoint:
		var rawCfg struct {
			Conditions json.RawMessage `json:"conditions"`
		}
		if raw == "" || json.Unmarshal([]byte(raw), &rawCfg) != nil ||
			len(strings.TrimSpace(string(rawCfg.Conditions))) == 0 {
			return fmt.Errorf("步骤「%s」的等待条件配置不合法", st.ID)
		}
		conds, err := triggerrule.ParseConditions(rawCfg.Conditions)
		if err != nil {
			return fmt.Errorf("步骤「%s」的等待条件不合法: %s", st.ID, err.Error())
		}
		st.Config = mustNormalizeJSON(WaitPointConfig{Conditions: conds})
	case StepTypeScript:
		var cfg ScriptConfig
		if raw == "" || json.Unmarshal([]byte(raw), &cfg) != nil {
			return fmt.Errorf("步骤「%s」的脚本配置不合法", st.ID)
		}
		if strings.TrimSpace(cfg.Script) == "" {
			return fmt.Errorf("步骤「%s」的脚本不能为空", st.ID)
		}
		if len(cfg.Script) > MaxScriptBytes {
			return fmt.Errorf("步骤「%s」的脚本超过 %d 字节上限", st.ID, MaxScriptBytes)
		}
		st.Config = mustNormalizeJSON(cfg)
	case StepTypeSubFlow:
		var cfg SubFlowConfig
		if raw == "" || json.Unmarshal([]byte(raw), &cfg) != nil {
			return fmt.Errorf("步骤「%s」的子流程配置不合法", st.ID)
		}
		cfg.FlowID = strings.TrimSpace(cfg.FlowID)
		if cfg.FlowID == "" {
			return fmt.Errorf("步骤「%s」缺少 flowId", st.ID)
		}
		if len(cfg.Params) > 0 {
			paramsRaw := strings.TrimSpace(string(cfg.Params))
			if paramsRaw == "" || paramsRaw == "null" {
				cfg.Params = nil
			} else {
				var obj map[string]json.RawMessage
				if err := json.Unmarshal([]byte(paramsRaw), &obj); err != nil || obj == nil {
					return fmt.Errorf("步骤「%s」的 params 必须是 JSON 对象", st.ID)
				}
				if err := validateJSONTemplateStrings(cfg.Params); err != nil {
					return fmt.Errorf("步骤「%s」的 params 模板不合法: %s", st.ID, err.Error())
				}
				cfg.Params = json.RawMessage(paramsRaw)
			}
		}
		st.Config = mustNormalizeJSON(cfg)
	case StepTypeHTTP:
		var cfg HTTPConfig
		if raw == "" || json.Unmarshal([]byte(raw), &cfg) != nil {
			return fmt.Errorf("步骤「%s」的 HTTP 配置不合法", st.ID)
		}
		cfg.Method = strings.ToUpper(strings.TrimSpace(cfg.Method))
		if cfg.Method == "" {
			cfg.Method = "GET"
		}
		switch cfg.Method {
		case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD":
		default:
			return fmt.Errorf("步骤「%s」的 HTTP 方法「%s」不支持", st.ID, cfg.Method)
		}
		cfg.URL = strings.TrimSpace(cfg.URL)
		if cfg.URL == "" {
			return fmt.Errorf("步骤「%s」缺少 HTTP url", st.ID)
		}
		if len(cfg.URL) > 2048 {
			return fmt.Errorf("步骤「%s」的 HTTP url 过长", st.ID)
		}
		if err := validateTemplateSyntax(cfg.URL); err != nil {
			return fmt.Errorf("步骤「%s」的 HTTP url 模板不合法: %s", st.ID, err.Error())
		}
		if !strings.Contains(cfg.URL, "{{") {
			if err := validateHTTPURL(cfg.URL); err != nil {
				return fmt.Errorf("步骤「%s」的 HTTP url 不合法: %s", st.ID, err.Error())
			}
		}
		if len(cfg.Headers) > 30 {
			return fmt.Errorf("步骤「%s」的 HTTP 请求头不能超过 30 个", st.ID)
		}
		if len(cfg.Headers) > 0 {
			normalized := make(map[string]string, len(cfg.Headers))
			for k, v := range cfg.Headers {
				name := strings.TrimSpace(k)
				if name == "" || len(name) > 128 || strings.ContainsAny(name, "\r\n:") {
					return fmt.Errorf("步骤「%s」的 HTTP 请求头名称「%s」不合法", st.ID, k)
				}
				if len(v) > 4096 || strings.ContainsAny(v, "\r\n") {
					return fmt.Errorf("步骤「%s」的 HTTP 请求头「%s」值不合法", st.ID, name)
				}
				if err := validateTemplateSyntax(v); err != nil {
					return fmt.Errorf("步骤「%s」的 HTTP 请求头「%s」模板不合法: %s", st.ID, name, err.Error())
				}
				normalized[name] = v
			}
			cfg.Headers = normalized
		}
		if len(cfg.Body) > MaxHTTPBodyBytes {
			return fmt.Errorf("步骤「%s」的 HTTP 请求体超过 %d 字节上限", st.ID, MaxHTTPBodyBytes)
		}
		if err := validateTemplateSyntax(cfg.Body); err != nil {
			return fmt.Errorf("步骤「%s」的 HTTP 请求体模板不合法: %s", st.ID, err.Error())
		}
		if len(cfg.SuccessStatus) > 20 {
			return fmt.Errorf("步骤「%s」的成功状态码不能超过 20 个", st.ID)
		}
		for _, code := range cfg.SuccessStatus {
			if code < 100 || code > 599 {
				return fmt.Errorf("步骤「%s」的成功状态码 %d 不合法", st.ID, code)
			}
		}
		st.Config = mustNormalizeJSON(cfg)
	case StepTypeNotify:
		var cfg NotifyConfig
		if raw == "" || json.Unmarshal([]byte(raw), &cfg) != nil {
			return fmt.Errorf("步骤「%s」的通知配置不合法", st.ID)
		}
		cfg.WebhookID = strings.TrimSpace(cfg.WebhookID)
		cfg.Title = strings.TrimSpace(cfg.Title)
		cfg.Content = strings.TrimSpace(cfg.Content)
		cfg.Level = strings.TrimSpace(cfg.Level)
		if cfg.Level == "" {
			cfg.Level = "warning"
		}
		if cfg.Content == "" {
			return fmt.Errorf("步骤「%s」的通知内容不能为空", st.ID)
		}
		if len(cfg.Content) > MaxNotifyBytes {
			return fmt.Errorf("步骤「%s」的通知内容超过 %d 字节上限", st.ID, MaxNotifyBytes)
		}
		if len(cfg.Title) > 256 || len(cfg.Level) > 32 || len(cfg.WebhookID) > 64 {
			return fmt.Errorf("步骤「%s」的通知字段过长", st.ID)
		}
		for _, tpl := range []string{cfg.Title, cfg.Content, cfg.Level} {
			if err := validateTemplateSyntax(tpl); err != nil {
				return fmt.Errorf("步骤「%s」的通知模板不合法: %s", st.ID, err.Error())
			}
		}
		st.Config = mustNormalizeJSON(cfg)
	case StepTypeFork:
		var cfg ForkConfig
		if raw == "" || json.Unmarshal([]byte(raw), &cfg) != nil {
			return fmt.Errorf("步骤「%s」的并行分支配置不合法", st.ID)
		}
		if strings.TrimSpace(st.Next) != "" {
			return fmt.Errorf("fork 步骤「%s」的 next 必须为空（后续路径由 join 步骤的 next 接管）", st.ID)
		}
		cfg.Join = strings.TrimSpace(cfg.Join)
		if cfg.Join == "" {
			return fmt.Errorf("步骤「%s」缺少 join 步骤", st.ID)
		}
		if len(cfg.Branches) == 0 {
			return fmt.Errorf("步骤「%s」至少需要一个并行分支", st.ID)
		}
		if len(cfg.Branches) > MaxForkBranches {
			return fmt.Errorf("步骤「%s」的并行分支不能超过 %d 条", st.ID, MaxForkBranches)
		}
		seenBranch := make(map[string]struct{}, len(cfg.Branches))
		branches := make([]string, 0, len(cfg.Branches))
		for i := range cfg.Branches {
			b := strings.TrimSpace(cfg.Branches[i])
			if b == "" {
				return fmt.Errorf("步骤「%s」第 %d 条分支起始步骤为空", st.ID, i+1)
			}
			if _, dup := seenBranch[b]; dup {
				return fmt.Errorf("步骤「%s」的分支起始步骤「%s」重复", st.ID, b)
			}
			seenBranch[b] = struct{}{}
			branches = append(branches, b)
		}
		cfg.Branches = branches
		st.Config = mustNormalizeJSON(cfg)
	case StepTypeJoin:
		var cfg JoinConfig
		if raw == "" || json.Unmarshal([]byte(raw), &cfg) != nil {
			return fmt.Errorf("步骤「%s」的 join 配置不合法", st.ID)
		}
		cfg.ForkID = strings.TrimSpace(cfg.ForkID)
		if cfg.ForkID == "" {
			return fmt.Errorf("步骤「%s」缺少 forkId", st.ID)
		}
		cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
		if cfg.Mode == "" {
			cfg.Mode = JoinModeAll
		}
		if cfg.Mode != JoinModeAll && cfg.Mode != JoinModeAny {
			return fmt.Errorf("步骤「%s」的 join 模式「%s」不支持（支持 all / any）", st.ID, cfg.Mode)
		}
		st.Config = mustNormalizeJSON(cfg)
	case StepTypeForEach:
		var cfg ForEachConfig
		if raw == "" || json.Unmarshal([]byte(raw), &cfg) != nil {
			return fmt.Errorf("步骤「%s」的 for_each 配置不合法", st.ID)
		}
		cfg.FlowID = strings.TrimSpace(cfg.FlowID)
		if cfg.FlowID == "" {
			return fmt.Errorf("步骤「%s」缺少 flowId", st.ID)
		}
		itemsRaw := strings.TrimSpace(string(cfg.Items))
		if itemsRaw == "" || itemsRaw == "null" {
			return fmt.Errorf("步骤「%s」缺少 items", st.ID)
		}
		if err := validateForEachItems(cfg.Items); err != nil {
			return fmt.Errorf("步骤「%s」的 items 不合法: %s", st.ID, err.Error())
		}
		if len(cfg.Params) > 0 {
			paramsRaw := strings.TrimSpace(string(cfg.Params))
			if paramsRaw == "" || paramsRaw == "null" {
				cfg.Params = nil
			} else {
				var obj map[string]json.RawMessage
				if err := json.Unmarshal([]byte(paramsRaw), &obj); err != nil || obj == nil {
					return fmt.Errorf("步骤「%s」的 params 必须是 JSON 对象", st.ID)
				}
				if err := validateJSONTemplateStrings(cfg.Params); err != nil {
					return fmt.Errorf("步骤「%s」的 params 模板不合法: %s", st.ID, err.Error())
				}
				cfg.Params = json.RawMessage(paramsRaw)
			}
		}
		if cfg.Parallel == 0 {
			cfg.Parallel = 1
		}
		if cfg.Parallel < 1 || cfg.Parallel > MaxForEachParallel {
			return fmt.Errorf("步骤「%s」的 parallel 必须在 1-%d 之间", st.ID, MaxForEachParallel)
		}
		st.Config = mustNormalizeJSON(cfg)
	case StepTypeActionGoal:
		var cfg ActionGoalConfig
		if raw == "" || json.Unmarshal([]byte(raw), &cfg) != nil {
			return fmt.Errorf("步骤「%s」的 action_goal 配置不合法", st.ID)
		}
		cfg.DeviceID = strings.TrimSpace(cfg.DeviceID)
		cfg.ActionName = strings.TrimSpace(cfg.ActionName)
		cfg.StatusAddressID = strings.TrimSpace(cfg.StatusAddressID)
		cfg.CancelAddressID = strings.TrimSpace(cfg.CancelAddressID)
		if cfg.DeviceID == "" {
			return fmt.Errorf("步骤「%s」缺少 deviceId", st.ID)
		}
		if cfg.ActionName == "" || len(cfg.ActionName) > 128 {
			return fmt.Errorf("步骤「%s」缺少 actionName 或过长", st.ID)
		}
		if cfg.TaskTimeoutMS < 0 || cfg.TaskTimeoutMS > MaxTimeoutMS {
			return fmt.Errorf("步骤「%s」的 taskTimeoutMs 必须在 0-%d 之间", st.ID, MaxTimeoutMS)
		}
		if len(cfg.Goal) > 0 {
			goal := strings.TrimSpace(string(cfg.Goal))
			if goal == "" || goal == "null" {
				cfg.Goal = nil
			} else {
				if len(goal) > MaxRobotGoalBytes {
					return fmt.Errorf("步骤「%s」的 goal 超过 %d 字节上限", st.ID, MaxRobotGoalBytes)
				}
				var obj map[string]json.RawMessage
				if err := json.Unmarshal([]byte(goal), &obj); err != nil || obj == nil {
					return fmt.Errorf("步骤「%s」的 goal 必须是 JSON 对象", st.ID)
				}
				if err := validateJSONTemplateStrings(cfg.Goal); err != nil {
					return fmt.Errorf("步骤「%s」的 goal 模板不合法: %s", st.ID, err.Error())
				}
				cfg.Goal = json.RawMessage(goal)
			}
		}
		st.Config = mustNormalizeJSON(cfg)
	case StepTypeCondition:
		var cfg ConditionConfig
		if raw == "" || json.Unmarshal([]byte(raw), &cfg) != nil {
			return fmt.Errorf("步骤「%s」的条件配置不合法", st.ID)
		}
		cfg.Expr = strings.TrimSpace(cfg.Expr)
		if cfg.Expr == "" {
			return fmt.Errorf("步骤「%s」缺少条件表达式 expr", st.ID)
		}
		if len(cfg.Expr) > MaxConditionBytes {
			return fmt.Errorf("步骤「%s」的条件表达式超过 %d 字节上限", st.ID, MaxConditionBytes)
		}
		if err := validateTemplateSyntax(cfg.Expr); err != nil {
			return fmt.Errorf("步骤「%s」的条件表达式模板不合法: %s", st.ID, err.Error())
		}
		st.Config = mustNormalizeJSON(cfg)
	default:
		return fmt.Errorf("步骤「%s」的类型「%s」不支持（支持 robot_task / write_point / delay / wait_point / script / sub_flow / http / notify / fork / join / for_each / action_goal / condition）", st.ID, st.Type)
	}
	return nil
}

func mustNormalizeJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

// StepByID 按 ID 查步骤定义。
func (d *Definition) StepByID(id string) *StepDef {
	if d == nil {
		return nil
	}
	for i := range d.Steps {
		if d.Steps[i].ID == id {
			return &d.Steps[i]
		}
	}
	return nil
}

// EffectiveTimeout 返回步骤的网关侧超时。
//
// 显式配置的 timeoutMs 优先；未配置时按步骤类型取合理默认：
//   - delay：durationMs + 5s 宽限；
//   - write_point：15s；
//   - wait_point：5 分钟；
//   - script：2s（同时作为 goja 执行中断时限）；
//   - robot_task：0（不额外设限，由机器人任务自身的 timeoutMs 兜底终态）。
func EffectiveTimeout(st *StepDef) time.Duration {
	if st == nil {
		return 0
	}
	if st.TimeoutMS > 0 {
		return time.Duration(st.TimeoutMS) * time.Millisecond
	}
	switch st.Type {
	case StepTypeDelay:
		var cfg DelayConfig
		if json.Unmarshal(st.Config, &cfg) == nil && cfg.DurationMS > 0 {
			return time.Duration(cfg.DurationMS)*time.Millisecond + 5*time.Second
		}
		return 0
	case StepTypeWritePoint:
		return 15 * time.Second
	case StepTypeWaitPoint:
		return 5 * time.Minute
	case StepTypeScript, StepTypeCondition:
		return 2 * time.Second
	case StepTypeHTTP:
		return 10 * time.Second
	case StepTypeNotify:
		return 15 * time.Second
	default:
		return 0
	}
}

// stepEdges 返回一个步骤在可达性/环检测中的后继边：next / elseNext / onFailure，
// fork 额外包含分支起始步骤与 join（fork 自身 next 为空）。
func stepEdges(st *StepDef) []string {
	if st.Type == StepTypeFork {
		var cfg ForkConfig
		if json.Unmarshal(st.Config, &cfg) == nil {
			edges := make([]string, 0, len(cfg.Branches)+2)
			edges = append(edges, st.OnFailure, cfg.Join)
			edges = append(edges, cfg.Branches...)
			return edges
		}
	}
	return []string{st.Next, st.ElseNext, st.OnFailure}
}

// validateForkJoin 校验 fork/join 交叉引用与分支路径：
//   - fork 的 join 必须指向 join 步骤，且 join.forkId 与之一致；一个 join 只能被一个 fork 引用；
//   - 每条分支从起始步骤沿 next 必须到达 join；分支之间步骤不重叠、不嵌套 fork/join、
//     不支持 onFailure；每个 join 都必须被某个 fork 引用。
func validateForkJoin(def *Definition, byID map[string]int) error {
	type joinInfo struct {
		st   *StepDef
		cfg  JoinConfig
		used bool
	}
	joins := make(map[string]*joinInfo)
	for i := range def.Steps {
		st := &def.Steps[i]
		if st.Type != StepTypeJoin {
			continue
		}
		var cfg JoinConfig
		_ = json.Unmarshal(st.Config, &cfg)
		joins[st.ID] = &joinInfo{st: st, cfg: cfg}
	}
	owner := make(map[string]string) // step ID -> branch key
	for i := range def.Steps {
		st := &def.Steps[i]
		if st.Type != StepTypeFork {
			continue
		}
		var cfg ForkConfig
		if err := json.Unmarshal(st.Config, &cfg); err != nil {
			return fmt.Errorf("步骤「%s」的并行分支配置不合法", st.ID)
		}
		ji, ok := joins[cfg.Join]
		if !ok {
			return fmt.Errorf("fork 步骤「%s」的 join 指向的步骤「%s」不是 join 步骤", st.ID, cfg.Join)
		}
		if ji.cfg.ForkID != st.ID {
			return fmt.Errorf("join 步骤「%s」的 forkId「%s」与 fork 步骤「%s」不一致", ji.st.ID, ji.cfg.ForkID, st.ID)
		}
		if ji.used {
			return fmt.Errorf("join 步骤「%s」被多个 fork 步骤引用", ji.st.ID)
		}
		ji.used = true
		for bi, start := range cfg.Branches {
			branchKey := fmt.Sprintf("%s#%d", st.ID, bi)
			cur := start
			seen := make(map[string]struct{})
			for {
				if cur == cfg.Join {
					break
				}
				if _, ok := byID[cur]; !ok {
					return fmt.Errorf("fork 步骤「%s」的分支步骤「%s」不存在", st.ID, cur)
				}
				if _, loop := seen[cur]; loop {
					return fmt.Errorf("fork 步骤「%s」的分支「%s」存在循环", st.ID, start)
				}
				seen[cur] = struct{}{}
				bst := &def.Steps[byID[cur]]
				if bst.Type == StepTypeFork || bst.Type == StepTypeJoin {
					return fmt.Errorf("fork 步骤「%s」的分支内不能包含 fork/join 步骤「%s」", st.ID, cur)
				}
				if bst.Type == StepTypeCondition {
					return fmt.Errorf("fork 步骤「%s」的分支内不能包含 condition 步骤「%s」（条件分支放在并行分支之外）", st.ID, cur)
				}
				if bst.OnFailure != "" {
					return fmt.Errorf("fork 分支步骤「%s」不支持 onFailure（分支失败由 join 统一处理）", cur)
				}
				if prev, dup := owner[cur]; dup {
					return fmt.Errorf("步骤「%s」同时属于两个并行分支（%s 与 %s）", cur, prev, branchKey)
				}
				owner[cur] = branchKey
				if bst.Next == "" {
					return fmt.Errorf("fork 步骤「%s」的分支「%s」未到达 join 步骤「%s」", st.ID, start, cfg.Join)
				}
				cur = bst.Next
			}
		}
	}
	for id, ji := range joins {
		if !ji.used {
			return fmt.Errorf("join 步骤「%s」没有被任何 fork 步骤引用", id)
		}
	}
	return nil
}

// validateForEachItems 校验 for_each 的 items：JSON 数组（≤ MaxForEachItems，字符串
// 内模板语法合法）或渲染后为 JSON 数组文本的模板字符串。
func validateForEachItems(raw json.RawMessage) error {
	var v any
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return err
	}
	switch tv := v.(type) {
	case string:
		return validateTemplateSyntax(tv)
	case []any:
		if len(tv) == 0 {
			return fmt.Errorf("items 不能为空数组")
		}
		if len(tv) > MaxForEachItems {
			return fmt.Errorf("items 不能超过 %d 项", MaxForEachItems)
		}
		return validateTemplateValue(tv)
	default:
		return fmt.Errorf("items 必须是 JSON 数组或得到数组文本的模板字符串")
	}
}
