// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package dto

import "encoding/json"

// RobotTaskItemDTO 一条任务下发项。
type RobotTaskItemDTO struct {
	DeviceAddressID string `json:"deviceAddressId" binding:"required"`
	Value           string `json:"value"`
}

// CreateRobotTaskDTO 创建机器人任务。
//
// targetDeviceId 与 targetDeviceCode 二选一，两种执行模式二选一：
//
//   - 动作模式：actionName 非空。goal 是完整 goal 消息的 JSON 对象，留空时
//     使用驱动配置的目标模板。statusAddressId 与 items 均不需要。
//   - 点位模式：actionName 为空。statusAddressId 必须是目标设备上可读的状态
//     点位（ROS 2 行动作为 action:/名称#_state），items 至少一项。
type CreateRobotTaskDTO struct {
	TaskType         string `json:"taskType" binding:"required,max=64"`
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

// PageRobotTaskDTO 任务分页。
type PageRobotTaskDTO struct {
	Page             int    `form:"page" binding:"required,min=1"`
	Size             int    `form:"size" binding:"required,min=1,max=100"`
	Status           string `form:"status"`
	TaskType         string `form:"taskType"`
	TargetDeviceID   string `form:"targetDeviceId"`
	TargetDeviceCode string `form:"targetDeviceCode"`
}

// GetRobotTaskDTO 查询单个任务 / 事件列表。
type GetRobotTaskDTO struct {
	ID string `form:"id" binding:"required"`
}

// ListRobotTaskEventDTO 事件列表。
type ListRobotTaskEventDTO struct {
	TaskID string `form:"taskId" binding:"required"`
	Limit  int    `form:"limit"`
}

// CancelRobotTaskDTO 取消任务。
type CancelRobotTaskDTO struct {
	ID string `json:"id" binding:"required"`
}
