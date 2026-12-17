// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package po

import (
	"gorm.io/gorm"

	"iot-gateway/utils"
)

// FlowDef 可复用的流程定义（任务调度引擎）。
//
// 定义只保存"做什么"：步骤编排 JSON（flowengine.Definition），可编辑、
// 名称全局唯一；execution（FlowRun）在触发时对定义参数做快照，因此后续
// 编辑或删除定义不会改变历史执行。
type FlowDef struct {
	ID             string `gorm:"primaryKey;column:id" json:"id"`
	Name           string `gorm:"column:name;not null" json:"name"`
	Description    string `gorm:"column:description;not null;default:''" json:"description"`
	Status         int    `gorm:"column:status;not null;default:1" json:"status"`
	DefinitionJSON string `gorm:"column:definition_json;not null;default:'{\"steps\":[]}'" json:"definitionJson"`
	Version        int    `gorm:"column:version;not null;default:1" json:"version"`
	CreatedAt      string `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt      string `gorm:"column:updated_at" json:"updatedAt"`
}

func (FlowDef) TableName() string { return "flow_def" }

func (d *FlowDef) BeforeCreate(_ *gorm.DB) error {
	if d.ID == "" {
		d.ID = utils.GenerateUUIDV7()
	}
	return nil
}

// FlowRunStatus 流程执行状态。
const (
	FlowPending   = "PENDING"
	FlowRunning   = "RUNNING"
	FlowSucceeded = "SUCCEEDED"
	FlowFailed    = "FAILED"
	FlowCancelled = "CANCELLED"
)

// FlowStepStatus 流程步骤执行状态。
const (
	FlowStepRunning   = "RUNNING"
	FlowStepSucceeded = "SUCCEEDED"
	FlowStepFailed    = "FAILED"
	FlowStepCancelled = "CANCELLED"
)

// FlowRun 一次流程执行记录。
//
// 触发时对流程定义做快照（definition_json）并跟踪生命周期；步骤级执行记录
// 在 flow_step_run，状态迁移事件在 flow_event。
type FlowRun struct {
	ID             string `gorm:"primaryKey;column:id" json:"id"`
	FlowID         string `gorm:"column:flow_id;not null;default:''" json:"flowId"`
	FlowName       string `gorm:"column:flow_name;not null;default:''" json:"flowName"`
	DefinitionJSON string `gorm:"column:definition_json;not null;default:''" json:"definitionJson"`
	ParamsJSON     string `gorm:"column:params_json;not null;default:'{}'" json:"paramsJson"`
	Status         string `gorm:"column:status;not null;default:PENDING" json:"status"`
	CurrentStepID  string `gorm:"column:current_step_id;not null;default:''" json:"currentStepId"`
	ContextJSON    string `gorm:"column:context_json;not null;default:'{}'" json:"contextJson"`
	FailureReason  string `gorm:"column:failure_reason;not null;default:''" json:"failureReason"`
	Message        string `gorm:"column:message;not null;default:''" json:"message"`
	Source         string `gorm:"column:source;not null;default:api" json:"source"`
	Operator       string `gorm:"column:operator;not null;default:''" json:"operator"`
	StartedAtMS    int64  `gorm:"column:started_at_ms;not null;default:0" json:"startedAtMs"`
	FinishedAtMS   int64  `gorm:"column:finished_at_ms;not null;default:0" json:"finishedAtMs"`
	CreatedAt      string `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt      string `gorm:"column:updated_at" json:"updatedAt"`
}

func (FlowRun) TableName() string { return "flow_run" }

func (r *FlowRun) BeforeCreate(_ *gorm.DB) error {
	if r.ID == "" {
		r.ID = utils.GenerateUUIDV7()
	}
	return nil
}

// FlowStepRun 流程中一个步骤的执行记录。
//
// 同一流程执行内每个步骤最多执行一次（P1 无循环），external_ref 保存异步
// 步骤的外部句柄（robot_task 步骤为 robot_task_run.id），供重启后恢复跟踪。
type FlowStepRun struct {
	ID         string `gorm:"primaryKey;column:id" json:"id"`
	RunID      string `gorm:"column:run_id;not null" json:"runId"`
	StepID     string `gorm:"column:step_id;not null" json:"stepId"`
	StepName   string `gorm:"column:step_name;not null;default:''" json:"stepName"`
	StepType   string `gorm:"column:step_type;not null" json:"stepType"`
	Status     string `gorm:"column:status;not null;default:RUNNING" json:"status"`
	Attempt    int    `gorm:"column:attempt;not null;default:1" json:"attempt"`
	ConfigJSON string `gorm:"column:config_json;not null;default:''" json:"configJson"`
	OutputJSON string `gorm:"column:output_json;not null;default:''" json:"outputJson"`
	// BranchID 所属并行分支标识（fork 分支内步骤为 "<forkId>#<分支序号>"，主路径为空）。
	BranchID     string `gorm:"column:branch_id;not null;default:''" json:"branchId"`
	ExternalRef  string `gorm:"column:external_ref;not null;default:''" json:"externalRef"`
	Message      string `gorm:"column:message;not null;default:''" json:"message"`
	StartedAtMS  int64  `gorm:"column:started_at_ms;not null;default:0" json:"startedAtMs"`
	FinishedAtMS int64  `gorm:"column:finished_at_ms;not null;default:0" json:"finishedAtMs"`
	CreatedAt    string `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt    string `gorm:"column:updated_at" json:"updatedAt"`
}

func (FlowStepRun) TableName() string { return "flow_step_run" }

func (s *FlowStepRun) BeforeCreate(_ *gorm.DB) error {
	if s.ID == "" {
		s.ID = utils.GenerateUUIDV7()
	}
	return nil
}

// FlowEvent 流程执行状态迁移事件（步骤级与流程级），供排障与审计。
type FlowEvent struct {
	ID         string `gorm:"primaryKey;column:id" json:"id"`
	RunID      string `gorm:"column:run_id;not null" json:"runId"`
	StepID     string `gorm:"column:step_id;not null;default:''" json:"stepId"`
	FromStatus string `gorm:"column:from_status;not null;default:''" json:"fromStatus"`
	ToStatus   string `gorm:"column:to_status;not null" json:"toStatus"`
	Message    string `gorm:"column:message;not null;default:''" json:"message"`
	CreatedAt  string `gorm:"column:created_at" json:"createdAt"`
}

func (FlowEvent) TableName() string { return "flow_event" }

func (e *FlowEvent) BeforeCreate(_ *gorm.DB) error {
	if e.ID == "" {
		e.ID = utils.GenerateUUIDV7()
	}
	return nil
}

// FlowRunResource 流程级互斥资源租约：一行表示某条 RUNNING 执行正在持有某个资源。
//
// 表只保存活跃租约（释放即删除）：resource 上的唯一索引保证同一资源同时只有
// 一个持有者，也兜底并发争抢；(run_id, resource) 主键防止同一执行重复占用。
type FlowRunResource struct {
	RunID      string `gorm:"primaryKey;column:run_id" json:"runId"`
	Resource   string `gorm:"primaryKey;column:resource;uniqueIndex:idx_flow_run_resource_active" json:"resource"`
	AcquiredAt string `gorm:"column:acquired_at;not null;default:''" json:"acquiredAt"`
}

func (FlowRunResource) TableName() string { return "flow_run_resource" }
