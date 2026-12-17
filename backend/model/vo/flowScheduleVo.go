// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package vo

import "iot-gateway/model/po"

// FlowScheduleVO 定时调度响应。
//
// NextFireAtMS 由服务层按当前时间与 cron 表达式现算（仅展示，不被引擎使用）；
// 0 表示停用或表达式无效。LastFiredAtMS 是最近一次触发的计划时刻。
type FlowScheduleVO struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	FlowID        string `json:"flowId"`
	FlowName      string `json:"flowName"`
	CronExpr      string `json:"cronExpr"`
	ParamsJSON    string `json:"paramsJson"`
	Status        int    `json:"status"`
	LastFiredAtMS int64  `json:"lastFiredAtMs"`
	LastRunID     string `json:"lastRunId"`
	LastError     string `json:"lastError"`
	NextFireAtMS  int64  `json:"nextFireAtMs"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

// FlowScheduleFromPO 定时调度持久化模型转换。
func FlowScheduleFromPO(s *po.FlowSchedule) *FlowScheduleVO {
	return &FlowScheduleVO{
		ID:            s.ID,
		Name:          s.Name,
		Description:   s.Description,
		FlowID:        s.FlowID,
		FlowName:      s.FlowName,
		CronExpr:      s.CronExpr,
		ParamsJSON:    s.ParamsJSON,
		Status:        s.Status,
		LastFiredAtMS: s.LastFiredAtMS,
		LastRunID:     s.LastRunID,
		LastError:     s.LastError,
		CreatedAt:     s.CreatedAt,
		UpdatedAt:     s.UpdatedAt,
	}
}
