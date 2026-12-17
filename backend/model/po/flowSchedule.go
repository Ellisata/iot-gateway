// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package po

import (
	"gorm.io/gorm"

	"iot-gateway/utils"
)

// FlowSchedule 流程定时调度：按 5 段 cron 表达式周期性拉起一个流程定义。
//
// 名称全局唯一；CronExpr 按网关本地时区计算。每次触发以 source=cron、
// operator=调度名称创建一次流程执行，并把 scheduleId/scheduleName/firedAt
// 合并进流程参数。运行期只保存最近一次触发结果（last_*）供观测，历史执行
// 在 flow_run 里查。
type FlowSchedule struct {
	ID            string `gorm:"primaryKey;column:id" json:"id"`
	Name          string `gorm:"column:name;not null" json:"name"`
	Description   string `gorm:"column:description;not null;default:''" json:"description"`
	FlowID        string `gorm:"column:flow_id;not null;default:''" json:"flowId"`
	FlowName      string `gorm:"column:flow_name;not null;default:''" json:"flowName"`
	CronExpr      string `gorm:"column:cron_expr;not null" json:"cronExpr"`
	ParamsJSON    string `gorm:"column:params_json;not null;default:'{}'" json:"paramsJson"`
	Status        int    `gorm:"column:status;not null;default:1" json:"status"`
	LastFiredAtMS int64  `gorm:"column:last_fired_at_ms;not null;default:0" json:"lastFiredAtMs"`
	LastRunID     string `gorm:"column:last_run_id;not null;default:''" json:"lastRunId"`
	LastError     string `gorm:"column:last_error;not null;default:''" json:"lastError"`
	CreatedAt     string `gorm:"column:created_at" json:"createdAt"`
	UpdatedAt     string `gorm:"column:updated_at" json:"updatedAt"`
}

func (FlowSchedule) TableName() string { return "flow_schedule" }

func (s *FlowSchedule) BeforeCreate(_ *gorm.DB) error {
	if s.ID == "" {
		s.ID = utils.GenerateUUIDV7()
	}
	return nil
}
