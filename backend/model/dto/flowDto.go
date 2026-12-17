// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package dto

import "encoding/json"

// FlowDefDTO 流程定义的创建/更新字段。
//
// definition 是流程定义 JSON（{"steps":[...]}），结构见 flowengine.Definition。
// status 1 启用 / 0 停用；创建缺省 1，更新时 nil = 保持原状态。
type FlowDefDTO struct {
	Name        string          `json:"name" binding:"required,max=64"`
	Description string          `json:"description" binding:"max=500"`
	Status      *int            `json:"status" binding:"omitempty,oneof=0 1"`
	Definition  json.RawMessage `json:"definition"`
}

// UpdateFlowDefDTO 更新流程定义（整对象覆盖）。
// Version 可选：携带时校验与库中版本一致，防止基于旧版本的保存静默覆盖他人修改。
type UpdateFlowDefDTO struct {
	ID      string `json:"id" binding:"required"`
	Version *int   `json:"version,omitempty"`
	FlowDefDTO
}

// DeleteFlowDefDTO 删除流程定义。
type DeleteFlowDefDTO struct {
	ID string `json:"id" binding:"required"`
}

// PageFlowDefDTO 流程定义分页查询。
type PageFlowDefDTO struct {
	Page   int    `form:"page" binding:"required,min=1"`
	Size   int    `form:"size" binding:"required,min=1,max=100"`
	Name   string `form:"name"`
	Status *int   `form:"status" binding:"omitempty,oneof=0 1"`
}

// ExecuteFlowRunDTO 执行流程。
type ExecuteFlowRunDTO struct {
	FlowID string         `json:"flowId" binding:"required"`
	Params map[string]any `json:"params"`
}

// PageFlowRunDTO 流程执行记录分页查询。
type PageFlowRunDTO struct {
	Page     int    `form:"page" binding:"required,min=1"`
	Size     int    `form:"size" binding:"required,min=1,max=100"`
	Status   string `form:"status"`
	FlowID   string `form:"flowId"`
	FlowName string `form:"flowName"`
}

// GetFlowRunDTO 查询流程执行记录。
type GetFlowRunDTO struct {
	ID string `form:"id" binding:"required"`
}

// CancelFlowRunDTO 取消流程执行。
type CancelFlowRunDTO struct {
	ID string `json:"id" binding:"required"`
}

// ListFlowEventDTO 流程执行事件列表。
type ListFlowEventDTO struct {
	RunID string `form:"runId" binding:"required"`
	Limit int    `form:"limit"`
}
