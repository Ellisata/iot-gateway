// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package po

import (
	"gorm.io/gorm"

	"iot-gateway/utils"
)

// RobotTaskItem 一条任务下发项：点位 + 值。
//
// 值保持字符串形态，由驱动按点位内部类型编码 —— 与 ControlDTO 的契约一致。
type RobotTaskItem struct {
	DeviceAddressID string `json:"deviceAddressId"`
	Value           string `json:"value"`
}

// RobotTaskDef 可复用的机器人任务定义。
//
// 定义只保存"做什么"：目标设备、动作/goal 或命令点位、超时。它可编辑、
// 名称全局唯一；执行记录（RobotTaskRun）在触发时对这里的参数做快照，
// 因此后续编辑或删除定义不会改变历史记录。
type RobotTaskDef struct {
	ID               string `gorm:"primaryKey;column:id" json:"id"`
	TaskName         string `gorm:"column:name;not null" json:"taskName"`
	SourceDeviceID   string `gorm:"column:source_device_id;not null;default:''" json:"sourceDeviceId"`
	TargetDeviceID   string `gorm:"column:target_device_id;not null" json:"targetDeviceId"`
	TargetDeviceCode string `gorm:"column:target_device_code;not null;default:''" json:"targetDeviceCode"`
	TargetDeviceName string `gorm:"column:target_device_name;not null;default:''" json:"targetDeviceName"`

	// StatusAddressID 机器人上报执行状态的只读点位（ROS 2 Action 为
	// action:/名称#_state）。动作模式下可为空：状态由 goal_id 直接查询。
	StatusAddressID string `gorm:"column:status_address_id;not null;default:''" json:"statusAddressId"`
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

	TimeoutMS int    `gorm:"column:timeout_ms;not null;default:60000" json:"timeoutMs"`
	CreatedAt string `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt string `gorm:"column:updated_at" json:"updatedAt"`
}

func (RobotTaskDef) TableName() string { return "robot_task_def" }

func (d *RobotTaskDef) BeforeCreate(_ *gorm.DB) error {
	if d.ID == "" {
		d.ID = utils.GenerateUUIDV7()
	}
	return nil
}
