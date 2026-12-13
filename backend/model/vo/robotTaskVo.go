// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package vo

import "iot-gateway/model/po"

// RobotTaskItemVO 任务下发项。
type RobotTaskItemVO struct {
	DeviceAddressID string `json:"deviceAddressId"`
	Value           string `json:"value"`
}

// RobotTaskVO 任务详情。
type RobotTaskVO struct {
	ID               string            `json:"id"`
	TaskType         string            `json:"taskType"`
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

// RobotTaskEventVO 状态迁移事件。
type RobotTaskEventVO struct {
	ID         string `json:"id"`
	TaskID     string `json:"taskId"`
	FromStatus string `json:"fromStatus"`
	ToStatus   string `json:"toStatus"`
	StateValue string `json:"stateValue"`
	Message    string `json:"message"`
	CreatedAt  string `json:"createdAt"`
}

// RobotTaskFromPO 把持久化模型转成响应对象。
func RobotTaskFromPO(t *po.RobotTask, items []po.RobotTaskItem) *RobotTaskVO {
	vo := &RobotTaskVO{
		ID:               t.ID,
		TaskType:         t.TaskType,
		Status:           t.Status,
		SourceDeviceID:   t.SourceDeviceID,
		TargetDeviceID:   t.TargetDeviceID,
		TargetDeviceCode: t.TargetDeviceCode,
		TargetDeviceName: t.TargetDeviceName,
		ActionName:       t.ActionName,
		GoalJSON:         t.GoalJSON,
		GoalID:           t.GoalID,
		StatusAddressID:  t.StatusAddressID,
		CancelAddressID:  t.CancelAddressID,
		TimeoutMS:        t.TimeoutMS,
		DeadlineAtMS:     t.DeadlineAtMS,
		LastState:        t.LastState,
		LastFeedbackJSON: t.LastFeedbackJSON,
		ResultJSON:       t.ResultJSON,
		Message:          t.Message,
		Source:           t.Source,
		Operator:         t.Operator,
		StartedAtMS:      t.StartedAtMS,
		FinishedAtMS:     t.FinishedAtMS,
		CreatedAt:        t.CreatedAt,
		UpdatedAt:        t.UpdatedAt,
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
		TaskID:     e.TaskID,
		FromStatus: e.FromStatus,
		ToStatus:   e.ToStatus,
		StateValue: e.StateValue,
		Message:    e.Message,
		CreatedAt:  e.CreatedAt,
	}
}
