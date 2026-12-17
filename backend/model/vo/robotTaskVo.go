// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package vo

import "iot-gateway/model/po"

// RobotTaskItemVO 任务下发项。
type RobotTaskItemVO struct {
	DeviceAddressID string `json:"deviceAddressId"`
	Value           string `json:"value"`
}

// RobotTaskDefVO 任务定义。
type RobotTaskDefVO struct {
	ID               string            `json:"id"`
	TaskName         string            `json:"taskName"`
	SourceDeviceID   string            `json:"sourceDeviceId"`
	TargetDeviceID   string            `json:"targetDeviceId"`
	TargetDeviceCode string            `json:"targetDeviceCode"`
	TargetDeviceName string            `json:"targetDeviceName"`
	ActionName       string            `json:"actionName"`
	GoalJSON         string            `json:"goalJson"`
	StatusAddressID  string            `json:"statusAddressId"`
	CancelAddressID  string            `json:"cancelAddressId"`
	Items            []RobotTaskItemVO `json:"items"`
	TimeoutMS        int               `json:"timeoutMs"`
	CreatedAt        string            `json:"createdAt"`
	UpdatedAt        string            `json:"updatedAt"`
}

// RobotTaskRunVO 执行记录详情。
type RobotTaskRunVO struct {
	ID               string            `json:"id"`
	TaskDefID        string            `json:"taskDefId"`
	TaskName         string            `json:"taskName"`
	Status           string            `json:"status"`
	SourceDeviceID   string            `json:"sourceDeviceId"`
	TargetDeviceID   string            `json:"targetDeviceId"`
	TargetDeviceCode string            `json:"targetDeviceCode"`
	TargetDeviceName string            `json:"targetDeviceName"`
	ActionName       string            `json:"actionName"`
	GoalJSON         string            `json:"goalJson"`
	GoalID           string            `json:"goalId"`
	StatusAddressID  string            `json:"statusAddressId"`
	CancelAddressID  string            `json:"cancelAddressId"`
	Items            []RobotTaskItemVO `json:"items"`
	TimeoutMS        int               `json:"timeoutMs"`
	DeadlineAtMS     int64             `json:"deadlineAtMs"`
	LastState        string            `json:"lastState"`
	LastFeedbackJSON string            `json:"lastFeedbackJson"`
	ResultJSON       string            `json:"resultJson"`
	Message          string            `json:"message"`
	Source           string            `json:"source"`
	Operator         string            `json:"operator"`
	StartedAtMS      int64             `json:"startedAtMs"`
	FinishedAtMS     int64             `json:"finishedAtMs"`
	CreatedAt        string            `json:"createdAt"`
	UpdatedAt        string            `json:"updatedAt"`
}

// RobotTaskEventVO 执行状态迁移事件。
type RobotTaskEventVO struct {
	ID         string `json:"id"`
	RunID      string `json:"runId"`
	FromStatus string `json:"fromStatus"`
	ToStatus   string `json:"toStatus"`
	StateValue string `json:"stateValue"`
	Message    string `json:"message"`
	CreatedAt  string `json:"createdAt"`
}

// RobotTaskDefFromPO 把任务定义持久化模型转成响应对象。
func RobotTaskDefFromPO(d *po.RobotTaskDef, items []po.RobotTaskItem) *RobotTaskDefVO {
	vo := &RobotTaskDefVO{
		ID:               d.ID,
		TaskName:         d.TaskName,
		SourceDeviceID:   d.SourceDeviceID,
		TargetDeviceID:   d.TargetDeviceID,
		TargetDeviceCode: d.TargetDeviceCode,
		TargetDeviceName: d.TargetDeviceName,
		ActionName:       d.ActionName,
		GoalJSON:         d.GoalJSON,
		StatusAddressID:  d.StatusAddressID,
		CancelAddressID:  d.CancelAddressID,
		TimeoutMS:        d.TimeoutMS,
		CreatedAt:        d.CreatedAt,
		UpdatedAt:        d.UpdatedAt,
	}
	for _, it := range items {
		vo.Items = append(vo.Items, RobotTaskItemVO{DeviceAddressID: it.DeviceAddressID, Value: it.Value})
	}
	return vo
}

// RobotTaskRunFromPO 把执行记录持久化模型转成响应对象。
func RobotTaskRunFromPO(r *po.RobotTaskRun, items []po.RobotTaskItem) *RobotTaskRunVO {
	vo := &RobotTaskRunVO{
		ID:               r.ID,
		TaskDefID:        r.TaskDefID,
		TaskName:         r.TaskName,
		Status:           r.Status,
		SourceDeviceID:   r.SourceDeviceID,
		TargetDeviceID:   r.TargetDeviceID,
		TargetDeviceCode: r.TargetDeviceCode,
		TargetDeviceName: r.TargetDeviceName,
		ActionName:       r.ActionName,
		GoalJSON:         r.GoalJSON,
		GoalID:           r.GoalID,
		StatusAddressID:  r.StatusAddressID,
		CancelAddressID:  r.CancelAddressID,
		TimeoutMS:        r.TimeoutMS,
		DeadlineAtMS:     r.DeadlineAtMS,
		LastState:        r.LastState,
		LastFeedbackJSON: r.LastFeedbackJSON,
		ResultJSON:       r.ResultJSON,
		Message:          r.Message,
		Source:           r.Source,
		Operator:         r.Operator,
		StartedAtMS:      r.StartedAtMS,
		FinishedAtMS:     r.FinishedAtMS,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
	for _, it := range items {
		vo.Items = append(vo.Items, RobotTaskItemVO{DeviceAddressID: it.DeviceAddressID, Value: it.Value})
	}
	return vo
}

// RobotTaskEventFromPO 事件模型转换。
func RobotTaskEventFromPO(e *po.RobotTaskEvent) RobotTaskEventVO {
	return RobotTaskEventVO{
		ID:         e.ID,
		RunID:      e.RunID,
		FromStatus: e.FromStatus,
		ToStatus:   e.ToStatus,
		StateValue: e.StateValue,
		Message:    e.Message,
		CreatedAt:  e.CreatedAt,
	}
}
