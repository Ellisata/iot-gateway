// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package po

import (
	"gorm.io/gorm"

	"iot-gateway/utils"
)

// 触发规则的动作类型。
const (
	// TriggerActionPushChannel 读取动作点位并推送到推送通道（默认，原行为）。
	TriggerActionPushChannel = "push_channel"
	// TriggerActionFlow 执行一个流程定义（flow_id 指向 flow_def.id）。
	TriggerActionFlow = "flow"
)

// TriggerRule 事件触发规则。
//
// 条件与动作点位都以 JSON 列存储：
//   - ActionAddressIDs 是 string[]（动作点位 ID），动作点位必须属于 ActionDeviceID；
//   - ConditionsJSON 是 DNF 结构（组间 OR、组内 AND），见 triggerrule.Conditions。
//
// 动作类型 ActionType：
//   - push_channel（默认）：读取 ActionAddressIDs 并推送到 TargetChannelID；
//   - flow：执行 FlowID 指向的流程定义，动作设备/点位/通道字段为空。
//
// 名称与编码全局唯一（迁移里的唯一索引兜底），服务层先查再落库。
// 编码面向下游业务系统，创建后不可修改；名称仅用于展示。
type TriggerRule struct {
	ID          string `gorm:"primaryKey;column:id" json:"id"`
	Code        string `gorm:"column:code;not null;default:''" json:"code"`
	Name        string `gorm:"column:name;not null" json:"name"`
	Description string `gorm:"column:description;not null;default:''" json:"description"`
	Status      int    `gorm:"column:status;not null;default:1" json:"status"`

	// ActionType 动作类型：push_channel（默认）/ flow。
	ActionType string `gorm:"column:action_type;not null;default:'push_channel'" json:"actionType"`
	// FlowID 动作类型为 flow 时执行的流程定义 ID。
	FlowID string `gorm:"column:flow_id;not null;default:''" json:"flowId"`

	ActionDeviceID   string `gorm:"column:action_device_id;not null" json:"actionDeviceId"`
	ActionAddressIDs string `gorm:"column:action_address_ids;not null;default:'[]'" json:"actionAddressIds"`
	TargetChannelID  string `gorm:"column:target_channel_id;not null" json:"targetChannelId"`

	ConditionsJSON string `gorm:"column:conditions_json;not null;default:'{\"groups\":[]}'" json:"conditionsJson"`
	CooldownMs     int    `gorm:"column:cooldown_ms;not null;default:0" json:"cooldownMs"`
	TimeoutMs      int    `gorm:"column:timeout_ms;not null;default:5000" json:"timeoutMs"`

	CreatedAt string `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt string `gorm:"column:updated_at" json:"updatedAt"`
}

// TableName 表名
func (TriggerRule) TableName() string {
	return "trigger_rule"
}

// BeforeCreate 插入前生成 UUID v7。
func (r *TriggerRule) BeforeCreate(_ *gorm.DB) error {
	if r.ID == "" {
		r.ID = utils.GenerateUUIDV7()
	}
	return nil
}
