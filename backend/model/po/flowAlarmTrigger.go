// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package po

import (
	"gorm.io/gorm"

	"iot-gateway/utils"
)

// FlowAlarmTrigger 报警触发流程配置：报警事件产生时按过滤条件拉起指定流程。
//
// 过滤字段为空数组表示不限制；OnStatus 取 active（报警发生，默认）/ cleared
// （报警恢复）/ any（两者都触发）。ParamsJSON 是每次触发时合并进流程执行的
// 自定义参数；报警事件字段（alarmId / alarmType / targetId / targetName /
// targetType / level / content / status / firstOccurTime / lastOccurTime /
// clearTime / occurredAt）会一并写入流程参数。
type FlowAlarmTrigger struct {
	ID              string `gorm:"primaryKey;column:id" json:"id"`
	Name            string `gorm:"column:name;uniqueIndex;not null" json:"name"`
	Description     string `gorm:"column:description;not null;default:''" json:"description"`
	FlowID          string `gorm:"column:flow_id;not null;default:''" json:"flowId"`
	FlowName        string `gorm:"column:flow_name;not null;default:''" json:"flowName"`
	OnStatus        string `gorm:"column:on_status;not null;default:'active'" json:"onStatus"`
	AlarmTypesJSON  string `gorm:"column:alarm_types_json;not null;default:'[]'" json:"alarmTypesJson"`
	TargetTypesJSON string `gorm:"column:target_types_json;not null;default:'[]'" json:"targetTypesJson"`
	LevelsJSON      string `gorm:"column:levels_json;not null;default:'[]'" json:"levelsJson"`
	ParamsJSON      string `gorm:"column:params_json;not null;default:'{}'" json:"paramsJson"`
	Status          int    `gorm:"column:status;not null;default:1" json:"status"`
	LastFiredAtMS   int64  `gorm:"column:last_fired_at_ms;not null;default:0" json:"lastFiredAtMs"`
	LastRunID       string `gorm:"column:last_run_id;not null;default:''" json:"lastRunId"`
	LastError       string `gorm:"column:last_error;not null;default:''" json:"lastError"`
	CreatedAt       string `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt       string `gorm:"column:updated_at" json:"updatedAt"`
}

func (FlowAlarmTrigger) TableName() string { return "flow_alarm_trigger" }

func (r *FlowAlarmTrigger) BeforeCreate(_ *gorm.DB) error {
	if r.ID == "" {
		r.ID = utils.GenerateUUIDV7()
	}
	return nil
}
