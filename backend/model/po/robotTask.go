// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package po

import (
	"gorm.io/gorm"

	"iot-gateway/utils"
)

// 机器人任务状态。
//
// PENDING 等待下发；RUNNING 已下发、等待机器人状态点给出终态；
// SUCCEEDED / FAILED / TIMEOUT / CANCELLED 为终态。
const (
	RobotTaskPending   = "PENDING"
	RobotTaskRunning   = "RUNNING"
	RobotTaskSucceeded = "SUCCEEDED"
	RobotTaskFailed    = "FAILED"
	RobotTaskTimeout   = "TIMEOUT"
	RobotTaskCancelled = "CANCELLED"
)

// RobotTaskItem 一条任务下发项：点位 + 值。
//
// 值保持字符串形态，由驱动按点位内部类型编码 —— 与 ControlDTO 的契约一致。
type RobotTaskItem struct {
	DeviceAddressID string `json:"deviceAddressId"`
	Value           string `json:"value"`
}

// RobotTask 机器人任务的状态机记录。
//
// 任务不包含机器人轨迹：它只保存"下发哪些点位"和"从哪个状态点判断完成"。
// 执行状态由采集引擎轮询状态点后经 RecordSink 回灌给 taskengine。
type RobotTask struct {
	ID       string `gorm:"primaryKey;column:id" json:"id"`
	TaskType string `gorm:"column:task_type;not null" json:"taskType"`
	Status   string `gorm:"column:status;not null;default:PENDING" json:"status"`

	SourceDeviceID   string `gorm:"column:source_device_id;not null;default:''" json:"sourceDeviceId"`
	TargetDeviceID   string `gorm:"column:target_device_id;not null" json:"targetDeviceId"`
	TargetDeviceCode string `gorm:"column:target_device_code;not null;default:''" json:"targetDeviceCode"`
	TargetDeviceName string `gorm:"column:target_device_name;not null;default:''" json:"targetDeviceName"`

	// StatusAddressID 机器人上报执行状态的只读点位（ROS 2 Action 为
	// action:/名称#_state）。
	StatusAddressID string `gorm:"column:status_address_id;not null" json:"statusAddressId"`
	// CommandItemsJSON 下发项 [{deviceAddressId,value}]。
	CommandItemsJSON string `gorm:"column:command_items_json;not null;default:'[]'" json:"commandItemsJson"`
	// CancelAddressID 可选的取消点位；为空时执行中的任务不允许取消。
	CancelAddressID string `gorm:"column:cancel_address_id;not null;default:''" json:"cancelAddressId"`

	TimeoutMS    int   `gorm:"column:timeout_ms;not null;default:60000" json:"timeoutMs"`
	DeadlineAtMS int64 `gorm:"column:deadline_at_ms;not null;default:0" json:"deadlineAtMs"`
	// LastState 最近一次从状态点读到的原始值（如 EXECUTING），供排障。
	LastState string `gorm:"column:last_state;not null;default:''" json:"lastState"`
	Message   string `gorm:"column:message;not null;default:''" json:"message"`

	Source   string `gorm:"column:source;not null;default:api" json:"source"`
	Operator string `gorm:"column:operator;not null;default:''" json:"operator"`

	StartedAtMS  int64  `gorm:"column:started_at_ms;not null;default:0" json:"startedAtMs"`
	FinishedAtMS int64  `gorm:"column:finished_at_ms;not null;default:0" json:"finishedAtMs"`
	CreatedAt    string `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt    string `gorm:"column:updated_at" json:"updatedAt"`
}

func (RobotTask) TableName() string { return "robot_task" }

func (t *RobotTask) BeforeCreate(_ *gorm.DB) error {
	if t.ID == "" {
		t.ID = utils.GenerateUUIDV7()
	}
	return nil
}

// RobotTaskEvent 任务状态迁移事件，供排障与审计。
type RobotTaskEvent struct {
	ID         string `gorm:"primaryKey;column:id" json:"id"`
	TaskID     string `gorm:"column:task_id;not null" json:"taskId"`
	FromStatus string `gorm:"column:from_status;not null;default:''" json:"fromStatus"`
	ToStatus   string `gorm:"column:to_status;not null" json:"toStatus"`
	StateValue string `gorm:"column:state_value;not null;default:''" json:"stateValue"`
	Message    string `gorm:"column:message;not null;default:''" json:"message"`
	CreatedAt  string `gorm:"column:created_at" json:"createdAt"`
}

func (RobotTaskEvent) TableName() string { return "robot_task_event" }

func (e *RobotTaskEvent) BeforeCreate(_ *gorm.DB) error {
	if e.ID == "" {
		e.ID = utils.GenerateUUIDV7()
	}
	return nil
}
