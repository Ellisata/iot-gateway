// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package vo

import (
	"encoding/json"
	"strings"

	"iot-gateway/model/po"
)

// FlowStepVO 流程定义中的步骤（响应投影）。
type FlowStepVO struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Type      string          `json:"type"`
	Config    json.RawMessage `json:"config,omitempty"`
	TimeoutMS int             `json:"timeoutMs"`
	Next      string          `json:"next"`
	ElseNext  string          `json:"elseNext,omitempty"`
	OnFailure string          `json:"onFailure"`
}

// FlowDefVO 流程定义响应。
type FlowDefVO struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Status      int          `json:"status"`
	Version     int          `json:"version"`
	Steps       []FlowStepVO `json:"steps"`
	// Resources / ResourcePolicy 流程级互斥资源与占用策略（queue/reject）。
	Resources      []string `json:"resources,omitempty"`
	ResourcePolicy string   `json:"resourcePolicy,omitempty"`
	// ConditionAddresses wait_point 步骤引用的条件点位元信息（仅详情接口填充），
	// 前端据此把 addressId 还原成「设备 + 点位」并决定可用算子。
	ConditionAddresses []TriggerRuleAddressVO `json:"conditionAddresses,omitempty"`
	CreatedAt          string                 `json:"createdAt"`
	UpdatedAt          string                 `json:"updatedAt"`
}

// FlowStepRunVO 步骤执行记录。
type FlowStepRunVO struct {
	ID           string          `json:"id"`
	StepID       string          `json:"stepId"`
	StepName     string          `json:"stepName"`
	StepType     string          `json:"stepType"`
	Status       string          `json:"status"`
	Attempt      int             `json:"attempt"`
	BranchID     string          `json:"branchId,omitempty"`
	Config       json.RawMessage `json:"config,omitempty"`
	OutputJSON   string          `json:"outputJson"`
	ExternalRef  string          `json:"externalRef"`
	Message      string          `json:"message"`
	StartedAtMS  int64           `json:"startedAtMs"`
	FinishedAtMS int64           `json:"finishedAtMs"`
	CreatedAt    string          `json:"createdAt"`
	UpdatedAt    string          `json:"updatedAt"`
}

// FlowRunVO 流程执行记录详情。
type FlowRunVO struct {
	ID            string          `json:"id"`
	FlowID        string          `json:"flowId"`
	FlowName      string          `json:"flowName"`
	Status        string          `json:"status"`
	CurrentStepID string          `json:"currentStepId"`
	ParamsJSON    string          `json:"paramsJson"`
	ContextJSON   string          `json:"contextJson"`
	FailureReason string          `json:"failureReason"`
	Message       string          `json:"message"`
	Source        string          `json:"source"`
	Operator      string          `json:"operator"`
	Steps         []FlowStepRunVO `json:"steps,omitempty"`
	// DefinitionSteps 执行时的流程定义步骤快照（仅详情接口填充），供执行视图画布绘制。
	DefinitionSteps []FlowStepVO `json:"definitionSteps,omitempty"`
	StartedAtMS     int64        `json:"startedAtMs"`
	FinishedAtMS    int64        `json:"finishedAtMs"`
	CreatedAt       string       `json:"createdAt"`
	UpdatedAt       string       `json:"updatedAt"`
}

// FlowEventVO 流程执行状态迁移事件。
type FlowEventVO struct {
	ID         string `json:"id"`
	RunID      string `json:"runId"`
	StepID     string `json:"stepId"`
	FromStatus string `json:"fromStatus"`
	ToStatus   string `json:"toStatus"`
	Message    string `json:"message"`
	CreatedAt  string `json:"createdAt"`
}

// FlowDefFromPO 把流程定义持久化模型转成响应对象。
func FlowDefFromPO(d *po.FlowDef) *FlowDefVO {
	steps, resources, policy := flowDefinitionParts(d.DefinitionJSON)
	vo := &FlowDefVO{
		ID:             d.ID,
		Name:           d.Name,
		Description:    d.Description,
		Status:         d.Status,
		Version:        d.Version,
		Steps:          steps,
		Resources:      resources,
		ResourcePolicy: policy,
		CreatedAt:      d.CreatedAt,
		UpdatedAt:      d.UpdatedAt,
	}
	return vo
}

// FlowStepsFromDefinition 解析流程定义 JSON 中的步骤列表（坏 JSON 返回空列表）。
func FlowStepsFromDefinition(raw string) []FlowStepVO {
	steps, _, _ := flowDefinitionParts(raw)
	return steps
}

// FlowDefSummaryFromPO 列表分页用的流程定义投影：步骤只保留 id/name/type，
// 不返回步骤 config（脚本 / 请求体 / goal 可能很大，列表页也不展示），
// 避免分页响应随步骤配置膨胀。
func FlowDefSummaryFromPO(d *po.FlowDef) *FlowDefVO {
	policy := "queue"
	var def struct {
		Steps []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"steps"`
		Resources      []string `json:"resources"`
		ResourcePolicy string   `json:"resourcePolicy"`
	}
	steps := make([]FlowStepVO, 0)
	if err := json.Unmarshal([]byte(d.DefinitionJSON), &def); err == nil {
		for _, s := range def.Steps {
			steps = append(steps, FlowStepVO{ID: s.ID, Name: s.Name, Type: s.Type})
		}
		if strings.TrimSpace(def.ResourcePolicy) != "" {
			policy = def.ResourcePolicy
		}
	}
	return &FlowDefVO{
		ID:             d.ID,
		Name:           d.Name,
		Description:    d.Description,
		Status:         d.Status,
		Version:        d.Version,
		Steps:          steps,
		Resources:      def.Resources,
		ResourcePolicy: policy,
		CreatedAt:      d.CreatedAt,
		UpdatedAt:      d.UpdatedAt,
	}
}

// flowDefinitionParts 解析流程定义 JSON 的步骤 / 资源 / 资源策略（坏 JSON
// 返回空步骤、默认 queue 策略）。
//
// 不调用 flowengine.ParseDefinition：vo 被 flowengine 依赖（ControlResultVO 等），
// 这里只做展示层的结构解码，字段与 flowengine.Definition 的 JSON 契约一致。
func flowDefinitionParts(raw string) ([]FlowStepVO, []string, string) {
	policy := "queue"
	var def struct {
		Steps          []FlowStepVO `json:"steps"`
		Resources      []string     `json:"resources"`
		ResourcePolicy string       `json:"resourcePolicy"`
	}
	if err := json.Unmarshal([]byte(raw), &def); err != nil {
		return []FlowStepVO{}, nil, policy
	}
	if def.Steps == nil {
		def.Steps = []FlowStepVO{}
	}
	if strings.TrimSpace(def.ResourcePolicy) != "" {
		policy = def.ResourcePolicy
	}
	return def.Steps, def.Resources, policy
}

// FlowRunFromPO 把流程执行记录持久化模型转成响应对象。
func FlowRunFromPO(r *po.FlowRun, steps []FlowStepRunVO) *FlowRunVO {
	return &FlowRunVO{
		ID:            r.ID,
		FlowID:        r.FlowID,
		FlowName:      r.FlowName,
		Status:        r.Status,
		CurrentStepID: r.CurrentStepID,
		ParamsJSON:    r.ParamsJSON,
		ContextJSON:   r.ContextJSON,
		FailureReason: r.FailureReason,
		Message:       r.Message,
		Source:        r.Source,
		Operator:      r.Operator,
		Steps:         steps,
		StartedAtMS:   r.StartedAtMS,
		FinishedAtMS:  r.FinishedAtMS,
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
	}
}

// FlowStepRunFromPO 步骤执行记录转换。
func FlowStepRunFromPO(s *po.FlowStepRun) FlowStepRunVO {
	vo := FlowStepRunVO{
		ID:           s.ID,
		StepID:       s.StepID,
		StepName:     s.StepName,
		StepType:     s.StepType,
		Status:       s.Status,
		Attempt:      s.Attempt,
		BranchID:     s.BranchID,
		OutputJSON:   s.OutputJSON,
		ExternalRef:  s.ExternalRef,
		Message:      s.Message,
		StartedAtMS:  s.StartedAtMS,
		FinishedAtMS: s.FinishedAtMS,
		CreatedAt:    s.CreatedAt,
		UpdatedAt:    s.UpdatedAt,
	}
	if s.ConfigJSON != "" {
		vo.Config = json.RawMessage(s.ConfigJSON)
	}
	return vo
}

// FlowEventFromPO 事件模型转换。
func FlowEventFromPO(e *po.FlowEvent) FlowEventVO {
	return FlowEventVO{
		ID:         e.ID,
		RunID:      e.RunID,
		StepID:     e.StepID,
		FromStatus: e.FromStatus,
		ToStatus:   e.ToStatus,
		Message:    e.Message,
		CreatedAt:  e.CreatedAt,
	}
}
