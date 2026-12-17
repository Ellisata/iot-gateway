// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package dto

import "encoding/json"

// RobotTaskItemDTO 一条任务下发项。
type RobotTaskItemDTO struct {
	DeviceAddressID string `json:"deviceAddressId" binding:"required"`
	Value           string `json:"value"`
}

// RobotTaskDefDTO 任务定义的创建/更新字段。
//
// targetDeviceId 与 targetDeviceCode 二选一，两种执行模式二选一：
//
//   - 动作模式：actionName 非空。goal 是完整 goal 消息的 JSON 对象，留空时
//     使用驱动配置的目标模板。statusAddressId 与 items 均不需要。
//   - 点位模式：actionName 为空。statusAddressId 必须是目标设备上可读的状态
//     点位（ROS 2 行动作为 action:/名称#_state），items 至少一项。
type RobotTaskDefDTO struct {
	TaskName         string `json:"taskName" binding:"required,max=64"`
	TargetDeviceID   string `json:"targetDeviceId"`
	TargetDeviceCode string `json:"targetDeviceCode"`
	SourceDeviceID   string `json:"sourceDeviceId"`

	// ActionName 驱动配置的动作名（如 ROS 2 的 /pick_place）。非空即动作模式。
	ActionName string `json:"actionName"`
	// Goal goal 消息 JSON 对象；留空表示交给驱动用模板。
	Goal json.RawMessage `json:"goal"`

	StatusAddressID string `json:"statusAddressId"`
	CancelAddressID string `json:"cancelAddressId"`
	TimeoutMS       int    `json:"timeoutMs"`

	// Items 点位模式的下发项。动作模式下必须为空（两者不能混用）。
	Items []RobotTaskItemDTO `json:"items" binding:"max=50,dive"`
}

// UpdateRobotTaskDefDTO 更新任务定义（整对象覆盖）。
type UpdateRobotTaskDefDTO struct {
	ID string `json:"id" binding:"required"`
	RobotTaskDefDTO
}

// PageRobotTaskDefDTO 任务定义分页。
type PageRobotTaskDefDTO struct {
	Page           int    `form:"page" binding:"required,min=1"`
	Size           int    `form:"size" binding:"required,min=1,max=100"`
	TaskName       string `form:"taskName"`
	TargetDeviceID string `form:"targetDeviceId"`
}

// ExecuteRobotTaskRunDTO 执行任务。
//
// taskDefId 非空时按任务定义执行（其余字段忽略）；为空时使用内联字段创建
// 一次执行记录（不创建任务定义，taskName 必填但不要求唯一）。
type ExecuteRobotTaskRunDTO struct {
	TaskDefID string `json:"taskDefId"`
	// GoalOverride 按任务定义执行时覆盖定义里的 goal（流程模板参数场景使用）；
	// 为空表示沿用定义保存的 goal 或驱动目标模板。
	GoalOverride json.RawMessage `json:"goalOverride"`

	TaskName         string             `json:"taskName"`
	TargetDeviceID   string             `json:"targetDeviceId"`
	TargetDeviceCode string             `json:"targetDeviceCode"`
	SourceDeviceID   string             `json:"sourceDeviceId"`
	ActionName       string             `json:"actionName"`
	Goal             json.RawMessage    `json:"goal"`
	StatusAddressID  string             `json:"statusAddressId"`
	CancelAddressID  string             `json:"cancelAddressId"`
	TimeoutMS        int                `json:"timeoutMs"`
	Items            []RobotTaskItemDTO `json:"items" binding:"max=50,dive"`
}

// PageRobotTaskRunDTO 执行记录分页。
type PageRobotTaskRunDTO struct {
	Page             int    `form:"page" binding:"required,min=1"`
	Size             int    `form:"size" binding:"required,min=1,max=100"`
	Status           string `form:"status"`
	TaskName         string `form:"taskName"`
	TaskDefID        string `form:"taskDefId"`
	TargetDeviceID   string `form:"targetDeviceId"`
	TargetDeviceCode string `form:"targetDeviceCode"`
}

// GetRobotTaskDTO 查询任务定义 / 执行记录。
type GetRobotTaskDTO struct {
	ID string `form:"id" binding:"required"`
}

// DeleteRobotTaskDefDTO 删除任务定义。
type DeleteRobotTaskDefDTO struct {
	ID string `json:"id" binding:"required"`
}

// ReExecuteRobotTaskRunDTO 按执行记录快照重新执行。
type ReExecuteRobotTaskRunDTO struct {
	ID string `json:"id" binding:"required"`
}

// ListRobotTaskEventDTO 执行事件列表。
type ListRobotTaskEventDTO struct {
	RunID string `form:"runId" binding:"required"`
	Limit int    `form:"limit"`
}

// CancelRobotTaskDTO 取消执行。
type CancelRobotTaskDTO struct {
	ID string `json:"id" binding:"required"`
}
