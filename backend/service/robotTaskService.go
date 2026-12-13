// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"iot-gateway/appError"
	"iot-gateway/enums"
	"iot-gateway/model/dto"
	"iot-gateway/model/po"
	"iot-gateway/model/vo"
	"iot-gateway/response"
	"iot-gateway/taskengine"
)

const (
	defaultRobotTaskTimeoutMS = 60000
	minRobotTaskTimeoutMS     = 1000
	maxRobotTaskTimeoutMS     = 86400000
)

// RobotTaskEngine 任务引擎对外能力。生产实现是 *taskengine.Engine。
type RobotTaskEngine interface {
	Submit(ctx context.Context, task *po.RobotTask) error
	Cancel(ctx context.Context, taskID, operator string) error
}

// RobotTaskService 机器人任务编排。
//
// 任务只负责"下发命令点 + 从状态点判定完成"，不计算轨迹，也不直接调用驱动：
// 下发经 taskengine → control 服务（复用设备锁/审计/限流），状态回灌由
// taskengine 作为采集记录 sink 完成。
type RobotTaskService struct {
	db     *gorm.DB
	engine RobotTaskEngine
}

func NewRobotTaskService(db *gorm.DB, engine RobotTaskEngine) *RobotTaskService {
	return &RobotTaskService{db: db, engine: engine}
}

func robotTaskError(e *enums.BusinessEnum, msg string) error {
	if msg == "" {
		msg = e.GetMessage()
	}
	return appError.NewAppErrorCtx(e.GetCode(), msg, e.GetMsgKey())
}

// Create 创建并排队下发一个任务。
func (s *RobotTaskService) Create(ctx context.Context, req *dto.CreateRobotTaskDTO, source, operator string) (*vo.RobotTaskVO, error) {
	taskType := strings.TrimSpace(req.TaskType)
	if taskType == "" || len(taskType) > 64 {
		return nil, robotTaskError(enums.RobotTaskInvalidEnum, "任务类型不能为空且最长 64 字符")
	}

	dev, err := s.resolveDevice(ctx, req.TargetDeviceID, req.TargetDeviceCode)
	if err != nil {
		return nil, err
	}

	if err := s.validatePoint(ctx, dev.ID, req.StatusAddressID, true); err != nil {
		return nil, err
	}
	if req.CancelAddressID != "" {
		if err := s.validatePoint(ctx, dev.ID, req.CancelAddressID, false); err != nil {
			return nil, err
		}
	}

	items := make([]po.RobotTaskItem, 0, len(req.Items))
	seen := make(map[string]bool, len(req.Items))
	for _, it := range req.Items {
		id := strings.TrimSpace(it.DeviceAddressID)
		if id == "" {
			return nil, robotTaskError(enums.RobotTaskInvalidEnum, "下发点位 ID 不能为空")
		}
		if seen[id] {
			return nil, robotTaskError(enums.RobotTaskInvalidEnum, fmt.Sprintf("下发点位 %s 重复", id))
		}
		if err := s.validatePoint(ctx, dev.ID, id, false); err != nil {
			return nil, err
		}
		seen[id] = true
		items = append(items, po.RobotTaskItem{DeviceAddressID: id, Value: it.Value})
	}

	if req.SourceDeviceID != "" {
		var n int64
		if err := s.db.WithContext(ctx).Model(&po.Device{}).Where("id = ?", req.SourceDeviceID).Count(&n).Error; err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, robotTaskError(enums.RobotTaskInvalidEnum, "来源设备不存在")
		}
	}

	timeout := req.TimeoutMS
	if timeout == 0 {
		timeout = defaultRobotTaskTimeoutMS
	}
	if timeout < minRobotTaskTimeoutMS || timeout > maxRobotTaskTimeoutMS {
		return nil, robotTaskError(enums.RobotTaskInvalidEnum, "超时时间必须在 1000-86400000 毫秒之间")
	}

	// 服务层先查，唯一索引兜底并发创建。
	var active int64
	if err := s.db.WithContext(ctx).Model(&po.RobotTask{}).
		Where("target_device_id = ? AND status IN ?", dev.ID,
			[]string{po.RobotTaskPending, po.RobotTaskRunning}).Count(&active).Error; err != nil {
		return nil, err
	}
	if active > 0 {
		return nil, robotTaskError(enums.RobotTaskDeviceBusyEnum, "")
	}

	itemsJSON, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}

	task := &po.RobotTask{
		TaskType:         taskType,
		Status:           po.RobotTaskPending,
		SourceDeviceID:   req.SourceDeviceID,
		TargetDeviceID:   dev.ID,
		TargetDeviceCode: dev.Code,
		TargetDeviceName: dev.Name,
		StatusAddressID:  req.StatusAddressID,
		CommandItemsJSON: string(itemsJSON),
		CancelAddressID:  req.CancelAddressID,
		TimeoutMS:        timeout,
		Source:           source,
		Operator:         operator,
	}
	if task.Source == "" {
		task.Source = "api"
	}
	if err := s.engine.Submit(ctx, task); err != nil {
		// 唯一索引兜底：并发创建时第二个会撞索引。
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, robotTaskError(enums.RobotTaskDeviceBusyEnum, "")
		}
		return nil, err
	}
	return vo.RobotTaskFromPO(task, items), nil
}

// Page 任务分页。
func (s *RobotTaskService) Page(ctx context.Context, req *dto.PageRobotTaskDTO) (*response.PageVo[vo.RobotTaskVO], error) {
	db := s.db.WithContext(ctx).Model(&po.RobotTask{})
	if req.Status != "" {
		db = db.Where("status = ?", strings.ToUpper(req.Status))
	}
	if req.TaskType != "" {
		db = db.Where("task_type = ?", req.TaskType)
	}
	if req.TargetDeviceID != "" {
		db = db.Where("target_device_id = ?", req.TargetDeviceID)
	}
	if req.TargetDeviceCode != "" {
		db = db.Where("target_device_code = ?", req.TargetDeviceCode)
	}

	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, err
	}
	var rows []po.RobotTask
	if err := db.Order("created_at DESC, id DESC").
		Offset((req.Page - 1) * req.Size).Limit(req.Size).Find(&rows).Error; err != nil {
		return nil, err
	}

	records := make([]vo.RobotTaskVO, 0, len(rows))
	for i := range rows {
		records = append(records, *vo.RobotTaskFromPO(&rows[i], decodeRobotTaskItems(rows[i].CommandItemsJSON)))
	}
	return &response.PageVo[vo.RobotTaskVO]{
		Page:    req.Page,
		Size:    req.Size,
		Total:   total,
		Records: records,
	}, nil
}

// Get 单个任务。
func (s *RobotTaskService) Get(ctx context.Context, id string) (*vo.RobotTaskVO, error) {
	var task po.RobotTask
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&task).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, robotTaskError(enums.RobotTaskNotExistsEnum, "")
		}
		return nil, err
	}
	return vo.RobotTaskFromPO(&task, decodeRobotTaskItems(task.CommandItemsJSON)), nil
}

// Events 任务的状态迁移事件（按时间正序）。
func (s *RobotTaskService) Events(ctx context.Context, taskID string, limit int) ([]vo.RobotTaskEventVO, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	var rows []po.RobotTaskEvent
	if err := s.db.WithContext(ctx).Where("task_id = ?", taskID).
		Order("created_at ASC, id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]vo.RobotTaskEventVO, 0, len(rows))
	for i := range rows {
		out = append(out, vo.RobotTaskEventFromPO(&rows[i]))
	}
	return out, nil
}

// Cancel 取消任务。
func (s *RobotTaskService) Cancel(ctx context.Context, id, operator string) error {
	err := s.engine.Cancel(ctx, id, operator)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, taskengine.ErrTaskNotActive):
		return robotTaskError(enums.RobotTaskNotActiveEnum, "")
	case errors.Is(err, taskengine.ErrCancelUnsupported):
		return robotTaskError(enums.RobotTaskCancelUnsupportedEnum, "")
	default:
		return robotTaskError(enums.RobotTaskInvalidEnum, "取消失败: "+err.Error())
	}
}

func (s *RobotTaskService) resolveDevice(ctx context.Context, id, code string) (*po.Device, error) {
	id = strings.TrimSpace(id)
	code = strings.TrimSpace(code)
	var dev po.Device
	q := s.db.WithContext(ctx)
	var err error
	switch {
	case id != "":
		err = q.Where("id = ?", id).First(&dev).Error
	case code != "":
		err = q.Where("code = ?", code).First(&dev).Error
	default:
		return nil, robotTaskError(enums.RobotTaskInvalidEnum, "targetDeviceId 与 targetDeviceCode 至少填一个")
	}
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, robotTaskError(enums.RobotTaskDeviceNotExistsEnum, "")
		}
		return nil, err
	}
	if dev.Status != 1 {
		return nil, robotTaskError(enums.RobotTaskDeviceNotExistsEnum, "目标设备已停用")
	}
	return &dev, nil
}

// validatePoint 校验点位属于目标设备、已启用，且具备所需读写权限。
func (s *RobotTaskService) validatePoint(ctx context.Context, deviceID, addressID string, needRead bool) error {
	var addr po.DeviceAddress
	if err := s.db.WithContext(ctx).Where("id = ?", addressID).First(&addr).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return robotTaskError(enums.RobotTaskAddressInvalidEnum, fmt.Sprintf("点位 %s 不存在", addressID))
		}
		return err
	}
	if addr.DeviceID != deviceID || addr.Status != 1 {
		return robotTaskError(enums.RobotTaskAddressInvalidEnum, fmt.Sprintf("点位 %s 不属于目标设备或未启用", addressID))
	}
	rw := strings.ToUpper(strings.TrimSpace(addr.RwPermission))
	if needRead && !strings.Contains(rw, "R") {
		return robotTaskError(enums.RobotTaskAddressInvalidEnum, fmt.Sprintf("状态点位 %s 没有读权限", addressID))
	}
	if !needRead && !strings.Contains(rw, "W") {
		return robotTaskError(enums.RobotTaskAddressInvalidEnum, fmt.Sprintf("下发点位 %s 没有写权限", addressID))
	}
	return nil
}

func decodeRobotTaskItems(raw string) []po.RobotTaskItem {
	var items []po.RobotTaskItem
	if raw == "" {
		return items
	}
	_ = json.Unmarshal([]byte(raw), &items)
	return items
}
