// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package dto

// FlowScheduleDTO 定时调度的创建/更新字段。
//
// flowId 指向启用的流程定义；cronExpr 是 5 段 cron（分 时 日 月 周，网关本地
// 时区）；params 是每次触发时合并进流程执行的参数；status 1 启用 / 0 停用，
// 创建缺省 1，更新时 nil = 保持原状态。
type FlowScheduleDTO struct {
	Name        string         `json:"name" binding:"required,max=64"`
	Description string         `json:"description" binding:"max=500"`
	FlowID      string         `json:"flowId" binding:"required"`
	CronExpr    string         `json:"cronExpr" binding:"required,max=100"`
	Params      map[string]any `json:"params"`
	Status      *int           `json:"status" binding:"omitempty,oneof=0 1"`
}

// UpdateFlowScheduleDTO 更新定时调度（整对象覆盖）。
type UpdateFlowScheduleDTO struct {
	ID string `json:"id" binding:"required"`
	FlowScheduleDTO
}

// DeleteFlowScheduleDTO 删除定时调度。
type DeleteFlowScheduleDTO struct {
	ID string `json:"id" binding:"required"`
}

// GetFlowScheduleDTO 查询定时调度详情。
type GetFlowScheduleDTO struct {
	ID string `form:"id" binding:"required"`
}

// PageFlowScheduleDTO 定时调度的分页查询。
type PageFlowScheduleDTO struct {
	Page   int    `form:"page" binding:"required,min=1"`
	Size   int    `form:"size" binding:"required,min=1,max=100"`
	Name   string `form:"name"`
	FlowID string `form:"flowId"`
	Status *int   `form:"status" binding:"omitempty,oneof=0 1"`
}
