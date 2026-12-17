// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package dto

// FlowAlarmTriggerDTO 报警触发流程配置的创建/更新字段。
//
// onStatus：active（报警发生，默认）/ cleared（报警恢复）/ any；
// alarmTypes / targetTypes / levels 空数组表示不限制对应维度；
// params 是每次触发时合并进流程执行的自定义参数。
type FlowAlarmTriggerDTO struct {
	Name        string         `json:"name" binding:"required,max=64"`
	Description string         `json:"description" binding:"max=500"`
	FlowID      string         `json:"flowId" binding:"required"`
	OnStatus    string         `json:"onStatus" binding:"omitempty,oneof=active cleared any"`
	AlarmTypes  []string       `json:"alarmTypes"`
	TargetTypes []string       `json:"targetTypes"`
	Levels      []string       `json:"levels"`
	Params      map[string]any `json:"params"`
	Status      *int           `json:"status" binding:"omitempty,oneof=0 1"`
}

// UpdateFlowAlarmTriggerDTO 更新报警触发流程配置（整对象覆盖）。
type UpdateFlowAlarmTriggerDTO struct {
	ID string `json:"id" binding:"required"`
	FlowAlarmTriggerDTO
}

// DeleteFlowAlarmTriggerDTO 删除报警触发流程配置。
type DeleteFlowAlarmTriggerDTO struct {
	ID string `json:"id" binding:"required"`
}

// GetFlowAlarmTriggerDTO 查询报警触发流程配置详情。
type GetFlowAlarmTriggerDTO struct {
	ID string `form:"id" binding:"required"`
}

// PageFlowAlarmTriggerDTO 报警触发流程配置分页查询。
type PageFlowAlarmTriggerDTO struct {
	Page   int    `form:"page" binding:"required,min=1"`
	Size   int    `form:"size" binding:"required,min=1,max=100"`
	Name   string `form:"name"`
	FlowID string `form:"flowId"`
	Status *int   `form:"status" binding:"omitempty,oneof=0 1"`
}
