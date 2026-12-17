// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package vo

import (
	"encoding/json"

	"iot-gateway/model/po"
)

// FlowAlarmTriggerVO 报警触发流程配置响应。
type FlowAlarmTriggerVO struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	FlowID        string   `json:"flowId"`
	FlowName      string   `json:"flowName"`
	OnStatus      string   `json:"onStatus"`
	AlarmTypes    []string `json:"alarmTypes"`
	TargetTypes   []string `json:"targetTypes"`
	Levels        []string `json:"levels"`
	ParamsJSON    string   `json:"paramsJson"`
	Status        int      `json:"status"`
	LastFiredAtMS int64    `json:"lastFiredAtMs"`
	LastRunID     string   `json:"lastRunId"`
	LastError     string   `json:"lastError"`
	CreatedAt     string   `json:"createdAt"`
	UpdatedAt     string   `json:"updatedAt"`
}

// FlowAlarmTriggerFromPO 报警触发配置持久化模型转换。
func FlowAlarmTriggerFromPO(r *po.FlowAlarmTrigger) *FlowAlarmTriggerVO {
	return &FlowAlarmTriggerVO{
		ID:            r.ID,
		Name:          r.Name,
		Description:   r.Description,
		FlowID:        r.FlowID,
		FlowName:      r.FlowName,
		OnStatus:      r.OnStatus,
		AlarmTypes:    decodeStringArray(r.AlarmTypesJSON),
		TargetTypes:   decodeStringArray(r.TargetTypesJSON),
		Levels:        decodeStringArray(r.LevelsJSON),
		ParamsJSON:    r.ParamsJSON,
		Status:        r.Status,
		LastFiredAtMS: r.LastFiredAtMS,
		LastRunID:     r.LastRunID,
		LastError:     r.LastError,
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
	}
}

func decodeStringArray(raw string) []string {
	out := []string{}
	if raw == "" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}
