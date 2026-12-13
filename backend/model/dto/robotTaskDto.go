// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package dto

// RobotTaskItemDTO 一条任务下发项。
type RobotTaskItemDTO struct {
	DeviceAddressID string `json:"deviceAddressId" binding:"required"`
	Value           string `json:"value"`
}

// CreateRobotTaskDTO 创建机器人任务。
//
// targetDeviceId 与 targetDeviceCode 二选一；statusAddressId 必须是目标设备上
// 可读的状态点位（ROS 2 行动作为 action:/名称#_state）。
type CreateRobotTaskDTO struct {
	TaskType         string             `json:"taskType" binding:"required,max=64"`
	TargetDeviceID   string             `json:"targetDeviceId"`
	TargetDeviceCode string             `json:"targetDeviceCode"`
	SourceDeviceID   string             `json:"sourceDeviceId"`
	StatusAddressID  string             `json:"statusAddressId" binding:"required"`
	CancelAddressID  string             `json:"cancelAddressId"`
	TimeoutMS        int                `json:"timeoutMs"`
	Items            []RobotTaskItemDTO `json:"items" binding:"required,min=1,max=50,dive"`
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
