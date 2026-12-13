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
// 任务不包含机器人轨迹。两种执行模式共用同一状态机：
//   - 点位模式：保存"下发哪些点位 + 从哪个状态点判断完成"，执行状态由采集
//     引擎轮询状态点后经 RecordSink 回灌给 taskengine；
//   - 动作模式（ActionName 非空）：直接提交 driver.Actioner，taskengine 按
//     GoalID 轮询状态，不依赖命令点位与状态点采集。
type RobotTask struct {
	ID       string `gorm:"primaryKey;column:id" json:"id"`
	TaskType string `gorm:"column:task_type;not null" json:"taskType"`
	Status   string `gorm:"column:status;not null;default:PENDING" json:"status"`

	SourceDeviceID   string `gorm:"column:source_device_id;not null;default:''" json:"sourceDeviceId"`
	TargetDeviceID   string `gorm:"column:target_device_id;not null" json:"targetDeviceId"`
	TargetDeviceCode string `gorm:"column:target_device_code;not null;default:''" json:"targetDeviceCode"`
	TargetDeviceName string `gorm:"column:target_device_name;not null;default:''" json:"targetDeviceName"`

	// StatusAddressID 机器人上报执行状态的只读点位（ROS 2 Action 为
	// action:/名称#_state）。动作模式下可为空：状态由 goal_id 直接查询。
	StatusAddressID string `gorm:"column:status_address_id;not null" json:"statusAddressId"`
	// CommandItemsJSON 下发项 [{deviceAddressId,value}]。动作模式下为空数组。
	CommandItemsJSON string `gorm:"column:command_items_json;not null;default:'[]'" json:"commandItemsJson"`
	// CancelAddressID 可选的取消点位；为空时点位模式下执行中的任务不允许取消。
	// 动作模式不需要它：取消走 driver.Actioner.CancelAction。
	CancelAddressID string `gorm:"column:cancel_address_id;not null;default:''" json:"cancelAddressId"`

	// ActionName 驱动配置的动作名。非空即动作模式（driver.Actioner），
	// 此时不再下发 CommandItems，也不再依赖 StatusAddressID 的采集回灌。
	ActionName string `gorm:"column:action_name;not null;default:''" json:"actionName"`
	// GoalJSON 提交给驱动的 goal 消息 JSON。空串表示使用驱动的目标模板。
	GoalJSON string `gorm:"column:goal_json;not null;default:''" json:"goalJson"`
	// GoalID 驱动返回的 goal 句柄，RUNNING 后用于查询状态与取消。
	GoalID string `gorm:"column:goal_id;not null;default:''" json:"goalId"`
	// LastFeedbackJSON 最近一次动作反馈的 JSON 快照，供排障与前端展示。
	LastFeedbackJSON string `gorm:"column:last_feedback_json;not null;default:''" json:"lastFeedbackJson"`
	// ResultJSON 终态结果 JSON（驱动提供时写入）。
	ResultJSON string `gorm:"column:result_json;not null;default:''" json:"resultJson"`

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
