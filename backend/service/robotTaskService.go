// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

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

	// dbTimeLayout 与迁移里的 datetime('now','localtime') 输出一致。
	dbTimeLayout = "2006-01-02 15:04:05"
)

// RobotTaskEngine 任务引擎对外能力。生产实现是 *taskengine.Engine。
type RobotTaskEngine interface {
	Submit(ctx context.Context, task *po.RobotTaskRun) error
	Cancel(ctx context.Context, taskID, operator string) error
}

// ActionCapability 协议动作能力的来源（生产实现是 *pluginhost.Manager）。
//
// 只用于创建任务时尽早拒绝不支持的协议；真正的执行仍以采集引擎里的驱动
// 实例是否实现 driver.Actioner 为准。
type ActionCapability interface {
	ProtocolActions(protocol string) bool
}

// RobotTaskService 机器人任务编排。
//
// 职责分两层：
//   - 任务定义（robot_task_def）：可复用配置的 CRUD，名称全局唯一；
//   - 执行记录（robot_task_run）：按定义或内联参数生成一次执行，对参数做快照
//     并交给 taskengine 跟踪生命周期；定义后续编辑/删除不影响历史记录，
//     重新执行按快照重放。
//
// 两种执行模式共用一套状态机：
//   - 点位模式：下发命令点 + 从状态点判定完成，经 taskengine → control 服务
//     （复用设备锁/审计/限流），状态回灌由 taskengine 作为采集记录 sink 完成；
//   - 动作模式：actionName 非空，taskengine 直接经 control 服务提交
//     driver.Actioner，并按 goalId 轮询状态。
//
// 服务不计算轨迹，也不直接调用驱动。
type RobotTaskService struct {
	db      *gorm.DB
	engine  RobotTaskEngine
	actions ActionCapability
}

func NewRobotTaskService(db *gorm.DB, engine RobotTaskEngine, actions ActionCapability) *RobotTaskService {
	return &RobotTaskService{db: db, engine: engine, actions: actions}
}

func robotTaskError(e *enums.BusinessEnum, msg string) error {
	if msg == "" {
		msg = e.GetMessage()
	}
	return appError.NewAppErrorCtx(e.GetCode(), msg, e.GetMsgKey())
}

// taskSpecInput 构造一次执行快照所需的参数（来自定义、内联请求或历史快照）。
type taskSpecInput struct {
	TargetDeviceID   string
	TargetDeviceCode string
	SourceDeviceID   string
	ActionName       string
	Goal             json.RawMessage
	StatusAddressID  string
	CancelAddressID  string
	TimeoutMS        int
	Items            []po.RobotTaskItem
}

// runSnapshot 校验通过后的执行参数快照。
type runSnapshot struct {
	SourceDeviceID   string
	TargetDeviceID   string
	TargetDeviceCode string
	TargetDeviceName string
	StatusAddressID  string
	CommandItemsJSON string
	CancelAddressID  string
	ActionName       string
	GoalJSON         string
	TimeoutMS        int
	Items            []po.RobotTaskItem
}

func normalizeTaskName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || len(name) > 64 {
		return "", robotTaskError(enums.RobotTaskInvalidEnum, "任务名称不能为空且最长 64 字符")
	}
	return name, nil
}

// buildRunSnapshot 校验参数并用**当前**设备信息构造执行快照。
//
// 定义保存与执行时都会调用：执行时设备名称、点位权限、协议能力可能已经变化，
// 不能盲信定义里保存的旧值；重新执行也走这里，按历史快照重新校验当前配置。
func (s *RobotTaskService) buildRunSnapshot(ctx context.Context, in taskSpecInput) (*runSnapshot, error) {
	dev, err := s.resolveDevice(ctx, in.TargetDeviceID, in.TargetDeviceCode)
	if err != nil {
		return nil, err
	}

	actionName := strings.TrimSpace(in.ActionName)
	actionMode := actionName != ""
	goalJSON := ""
	items := make([]po.RobotTaskItem, 0, len(in.Items))
	statusAddressID := strings.TrimSpace(in.StatusAddressID)
	cancelAddressID := strings.TrimSpace(in.CancelAddressID)

	if actionMode {
		if err := validateActionName(actionName); err != nil {
			return nil, err
		}
		if len(in.Items) > 0 {
			return nil, robotTaskError(enums.RobotTaskInvalidEnum,
				"动作模式下不能再指定下发点位（items 必须为空）")
		}
		goal, err := normalizeGoalJSON(in.Goal)
		if err != nil {
			return nil, err
		}
		goalJSON = goal
		if err := s.ensureActionCapable(ctx, dev); err != nil {
			return nil, err
		}
		// 状态点与取消点在动作模式下都是可选的：有就校验，没有也不影响执行。
		if statusAddressID != "" {
			resolved, err := s.validatePoint(ctx, dev.ID, statusAddressID, true)
			if err != nil {
				return nil, err
			}
			statusAddressID = resolved
		}
		if cancelAddressID != "" {
			resolved, err := s.validatePoint(ctx, dev.ID, cancelAddressID, false)
			if err != nil {
				return nil, err
			}
			cancelAddressID = resolved
		}
	} else {
		if statusAddressID == "" {
			return nil, robotTaskError(enums.RobotTaskInvalidEnum,
				"点位模式必须指定 statusAddressId（动作模式请填写 actionName）")
		}
		if len(in.Items) == 0 {
			return nil, robotTaskError(enums.RobotTaskInvalidEnum, "点位模式至少需要一个下发点位")
		}
		resolved, err := s.validatePoint(ctx, dev.ID, statusAddressID, true)
		if err != nil {
			return nil, err
		}
		statusAddressID = resolved
		if cancelAddressID != "" {
			resolved, err := s.validatePoint(ctx, dev.ID, cancelAddressID, false)
			if err != nil {
				return nil, err
			}
			cancelAddressID = resolved
		}

		seen := make(map[string]bool, len(in.Items))
		for _, it := range in.Items {
			ref := strings.TrimSpace(it.DeviceAddressID)
			if ref == "" {
				return nil, robotTaskError(enums.RobotTaskInvalidEnum, "下发点位 ID 不能为空")
			}
			id, err := s.validatePoint(ctx, dev.ID, ref, false)
			if err != nil {
				return nil, err
			}
			if seen[id] {
				return nil, robotTaskError(enums.RobotTaskInvalidEnum, fmt.Sprintf("下发点位 %s 重复", ref))
			}
			seen[id] = true
			items = append(items, po.RobotTaskItem{DeviceAddressID: id, Value: it.Value})
		}
	}

	sourceDeviceID := strings.TrimSpace(in.SourceDeviceID)
	if sourceDeviceID != "" {
		var n int64
		if err := s.db.WithContext(ctx).Model(&po.Device{}).Where("id = ?", sourceDeviceID).Count(&n).Error; err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, robotTaskError(enums.RobotTaskInvalidEnum, "来源设备不存在")
		}
	}

	timeout := in.TimeoutMS
	if timeout == 0 {
		timeout = defaultRobotTaskTimeoutMS
	}
	if timeout < minRobotTaskTimeoutMS || timeout > maxRobotTaskTimeoutMS {
		return nil, robotTaskError(enums.RobotTaskInvalidEnum, "超时时间必须在 1000-86400000 毫秒之间")
	}

	itemsJSON, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}

	return &runSnapshot{
		SourceDeviceID:   sourceDeviceID,
		TargetDeviceID:   dev.ID,
		TargetDeviceCode: dev.Code,
		TargetDeviceName: dev.Name,
		StatusAddressID:  statusAddressID,
		CommandItemsJSON: string(itemsJSON),
		CancelAddressID:  cancelAddressID,
		ActionName:       actionName,
		GoalJSON:         goalJSON,
		TimeoutMS:        timeout,
		Items:            items,
	}, nil
}

// ---------- 任务定义 ----------

// CreateDef 创建任务定义。名称全局唯一。
func (s *RobotTaskService) CreateDef(ctx context.Context, req *dto.RobotTaskDefDTO) (*vo.RobotTaskDefVO, error) {
	name, err := normalizeTaskName(req.TaskName)
	if err != nil {
		return nil, err
	}
	var dup int64
	if err := s.db.WithContext(ctx).Model(&po.RobotTaskDef{}).
		Where("name = ?", name).Count(&dup).Error; err != nil {
		return nil, err
	}
	if dup > 0 {
		return nil, robotTaskError(enums.RobotTaskNameExistsEnum, "")
	}

	snap, err := s.buildRunSnapshot(ctx, specFromDTO(req))
	if err != nil {
		return nil, err
	}

	now := time.Now().Format(dbTimeLayout)
	def := &po.RobotTaskDef{
		TaskName:         name,
		SourceDeviceID:   snap.SourceDeviceID,
		TargetDeviceID:   snap.TargetDeviceID,
		TargetDeviceCode: snap.TargetDeviceCode,
		TargetDeviceName: snap.TargetDeviceName,
		StatusAddressID:  snap.StatusAddressID,
		CommandItemsJSON: snap.CommandItemsJSON,
		CancelAddressID:  snap.CancelAddressID,
		ActionName:       snap.ActionName,
		GoalJSON:         snap.GoalJSON,
		TimeoutMS:        snap.TimeoutMS,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := s.db.WithContext(ctx).Create(def).Error; err != nil {
		if isUniqueErr(err) {
			return nil, robotTaskError(enums.RobotTaskNameExistsEnum, "")
		}
		return nil, err
	}
	return vo.RobotTaskDefFromPO(def, snap.Items), nil
}

// UpdateDef 整对象更新任务定义。不影响任何已生成（或进行中）的执行记录。
func (s *RobotTaskService) UpdateDef(ctx context.Context, req *dto.UpdateRobotTaskDefDTO) (*vo.RobotTaskDefVO, error) {
	var existing po.RobotTaskDef
	if err := s.db.WithContext(ctx).Where("id = ?", req.ID).First(&existing).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, robotTaskError(enums.RobotTaskDefNotExistsEnum, "")
		}
		return nil, err
	}
	name, err := normalizeTaskName(req.TaskName)
	if err != nil {
		return nil, err
	}
	var dup int64
	if err := s.db.WithContext(ctx).Model(&po.RobotTaskDef{}).
		Where("name = ? AND id <> ?", name, req.ID).Count(&dup).Error; err != nil {
		return nil, err
	}
	if dup > 0 {
		return nil, robotTaskError(enums.RobotTaskNameExistsEnum, "")
	}

	snap, err := s.buildRunSnapshot(ctx, specFromDTO(&req.RobotTaskDefDTO))
	if err != nil {
		return nil, err
	}
	updatedAt := time.Now().Format(dbTimeLayout)
	res := s.db.WithContext(ctx).Model(&po.RobotTaskDef{}).
		Where("id = ?", req.ID).
		Updates(map[string]any{
			"name":               name,
			"source_device_id":   snap.SourceDeviceID,
			"target_device_id":   snap.TargetDeviceID,
			"target_device_code": snap.TargetDeviceCode,
			"target_device_name": snap.TargetDeviceName,
			"status_address_id":  snap.StatusAddressID,
			"command_items_json": snap.CommandItemsJSON,
			"cancel_address_id":  snap.CancelAddressID,
			"action_name":        snap.ActionName,
			"goal_json":          snap.GoalJSON,
			"timeout_ms":         snap.TimeoutMS,
			"updated_at":         updatedAt,
		})
	if res.Error != nil {
		if isUniqueErr(res.Error) {
			return nil, robotTaskError(enums.RobotTaskNameExistsEnum, "")
		}
		return nil, res.Error
	}
	existing.TaskName = name
	existing.SourceDeviceID = snap.SourceDeviceID
	existing.TargetDeviceID = snap.TargetDeviceID
	existing.TargetDeviceCode = snap.TargetDeviceCode
	existing.TargetDeviceName = snap.TargetDeviceName
	existing.StatusAddressID = snap.StatusAddressID
	existing.CommandItemsJSON = snap.CommandItemsJSON
	existing.CancelAddressID = snap.CancelAddressID
	existing.ActionName = snap.ActionName
	existing.GoalJSON = snap.GoalJSON
	existing.TimeoutMS = snap.TimeoutMS
	existing.UpdatedAt = updatedAt
	return vo.RobotTaskDefFromPO(&existing, snap.Items), nil
}

// DeleteDef 删除任务定义。历史执行记录保留且仍可查看/按快照重新执行；
// 被流程定义引用时拒绝删除。
func (s *RobotTaskService) DeleteDef(ctx context.Context, id string) error {
	db := s.db.WithContext(ctx)
	var existing po.RobotTaskDef
	if err := db.Select("id").Where("id = ?", id).First(&existing).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return robotTaskError(enums.RobotTaskDefNotExistsEnum, "")
		}
		return err
	}
	if err := ensureRobotTaskDefNotReferencedByFlow(db, id); err != nil {
		return err
	}
	res := db.Where("id = ?", id).Delete(&po.RobotTaskDef{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return robotTaskError(enums.RobotTaskDefNotExistsEnum, "")
	}
	return nil
}

// PageDef 任务定义分页。
func (s *RobotTaskService) PageDef(ctx context.Context, req *dto.PageRobotTaskDefDTO) (*response.PageVo[vo.RobotTaskDefVO], error) {
	db := s.db.WithContext(ctx).Model(&po.RobotTaskDef{})
	if req.TaskName != "" {
		db = db.Where("name LIKE ?", "%"+req.TaskName+"%")
	}
	if req.TargetDeviceID != "" {
		db = db.Where("target_device_id = ?", req.TargetDeviceID)
	}

	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, err
	}
	var rows []po.RobotTaskDef
	if err := db.Order("created_at DESC, id DESC").
		Offset((req.Page - 1) * req.Size).Limit(req.Size).Find(&rows).Error; err != nil {
		return nil, err
	}

	records := make([]vo.RobotTaskDefVO, 0, len(rows))
	for i := range rows {
		records = append(records, *vo.RobotTaskDefFromPO(&rows[i], decodeRobotTaskItems(rows[i].CommandItemsJSON)))
	}
	return &response.PageVo[vo.RobotTaskDefVO]{
		Page:    req.Page,
		Size:    req.Size,
		Total:   total,
		Records: records,
	}, nil
}

// GetDef 单个任务定义。
func (s *RobotTaskService) GetDef(ctx context.Context, id string) (*vo.RobotTaskDefVO, error) {
	var def po.RobotTaskDef
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&def).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, robotTaskError(enums.RobotTaskDefNotExistsEnum, "")
		}
		return nil, err
	}
	return vo.RobotTaskDefFromPO(&def, decodeRobotTaskItems(def.CommandItemsJSON)), nil
}

// ---------- 执行记录 ----------

// Execute 执行任务。
//
// taskDefId 非空时按定义参数执行并重新校验当前配置；为空时按内联参数创建一次
// 执行记录（不创建任务定义，taskName 必填但不要求唯一）。
func (s *RobotTaskService) Execute(ctx context.Context, req *dto.ExecuteRobotTaskRunDTO, source, operator string) (*vo.RobotTaskRunVO, error) {
	if taskDefID := strings.TrimSpace(req.TaskDefID); taskDefID != "" {
		var def po.RobotTaskDef
		if err := s.db.WithContext(ctx).Where("id = ?", taskDefID).First(&def).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, robotTaskError(enums.RobotTaskDefNotExistsEnum, "")
			}
			return nil, err
		}
		items := decodeRobotTaskItems(def.CommandItemsJSON)
		spec := specFromDef(&def, items)
		if len(req.GoalOverride) > 0 && strings.TrimSpace(string(req.GoalOverride)) != "" {
			spec.Goal = req.GoalOverride
		}
		snap, err := s.buildRunSnapshot(ctx, spec)
		if err != nil {
			return nil, err
		}
		return s.startRun(ctx, def.ID, def.TaskName, snap, source, operator)
	}

	name, err := normalizeTaskName(req.TaskName)
	if err != nil {
		return nil, err
	}
	snap, err := s.buildRunSnapshot(ctx, specFromExecuteDTO(req))
	if err != nil {
		return nil, err
	}
	return s.startRun(ctx, "", name, snap, source, operator)
}

// ReExecute 按执行记录里的参数快照重新执行一次。
//
// 定义后续被编辑或删除都不影响：快照就是当时的参数，同时按当前配置重新校验
// 设备/点位/协议能力。
func (s *RobotTaskService) ReExecute(ctx context.Context, runID, source, operator string) (*vo.RobotTaskRunVO, error) {
	var old po.RobotTaskRun
	if err := s.db.WithContext(ctx).Where("id = ?", runID).First(&old).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, robotTaskError(enums.RobotTaskNotExistsEnum, "")
		}
		return nil, err
	}
	items := decodeRobotTaskItems(old.CommandItemsJSON)
	snap, err := s.buildRunSnapshot(ctx, taskSpecInput{
		TargetDeviceID:   old.TargetDeviceID,
		TargetDeviceCode: old.TargetDeviceCode,
		SourceDeviceID:   old.SourceDeviceID,
		ActionName:       old.ActionName,
		Goal:             json.RawMessage(old.GoalJSON),
		StatusAddressID:  old.StatusAddressID,
		CancelAddressID:  old.CancelAddressID,
		TimeoutMS:        old.TimeoutMS,
		Items:            items,
	})
	if err != nil {
		return nil, err
	}
	return s.startRun(ctx, old.TaskDefID, old.TaskName, snap, source, operator)
}

// startRun 生成执行记录并交给任务引擎。同一目标设备同时只允许一条未结束执行。
func (s *RobotTaskService) startRun(ctx context.Context, taskDefID, taskName string, snap *runSnapshot, source, operator string) (*vo.RobotTaskRunVO, error) {
	var active int64
	if err := s.db.WithContext(ctx).Model(&po.RobotTaskRun{}).
		Where("target_device_id = ? AND status IN ?", snap.TargetDeviceID,
			[]string{po.RobotTaskPending, po.RobotTaskRunning}).Count(&active).Error; err != nil {
		return nil, err
	}
	if active > 0 {
		return nil, robotTaskError(enums.RobotTaskDeviceBusyEnum, "")
	}

	now := time.Now().Format(dbTimeLayout)
	run := &po.RobotTaskRun{
		TaskDefID:        taskDefID,
		TaskName:         taskName,
		Status:           po.RobotTaskPending,
		SourceDeviceID:   snap.SourceDeviceID,
		TargetDeviceID:   snap.TargetDeviceID,
		TargetDeviceCode: snap.TargetDeviceCode,
		TargetDeviceName: snap.TargetDeviceName,
		StatusAddressID:  snap.StatusAddressID,
		CommandItemsJSON: snap.CommandItemsJSON,
		CancelAddressID:  snap.CancelAddressID,
		ActionName:       snap.ActionName,
		GoalJSON:         snap.GoalJSON,
		TimeoutMS:        snap.TimeoutMS,
		Source:           source,
		Operator:         operator,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if run.Source == "" {
		run.Source = "api"
	}
	if err := s.engine.Submit(ctx, run); err != nil {
		// 唯一索引兜底：并发创建时第二个会撞未结束执行的唯一索引。
		if isUniqueErr(err) {
			return nil, robotTaskError(enums.RobotTaskDeviceBusyEnum, "")
		}
		return nil, err
	}
	return vo.RobotTaskRunFromPO(run, snap.Items), nil
}

// PageRuns 执行记录分页。
func (s *RobotTaskService) PageRuns(ctx context.Context, req *dto.PageRobotTaskRunDTO) (*response.PageVo[vo.RobotTaskRunVO], error) {
	db := s.db.WithContext(ctx).Model(&po.RobotTaskRun{})
	if req.Status != "" {
		db = db.Where("status = ?", strings.ToUpper(req.Status))
	}
	if req.TaskName != "" {
		db = db.Where("task_name LIKE ?", "%"+req.TaskName+"%")
	}
	if req.TaskDefID != "" {
		db = db.Where("task_def_id = ?", req.TaskDefID)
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
	var rows []po.RobotTaskRun
	if err := db.Order("created_at DESC, id DESC").
		Offset((req.Page - 1) * req.Size).Limit(req.Size).Find(&rows).Error; err != nil {
		return nil, err
	}

	records := make([]vo.RobotTaskRunVO, 0, len(rows))
	for i := range rows {
		records = append(records, *vo.RobotTaskRunFromPO(&rows[i], decodeRobotTaskItems(rows[i].CommandItemsJSON)))
	}
	return &response.PageVo[vo.RobotTaskRunVO]{
		Page:    req.Page,
		Size:    req.Size,
		Total:   total,
		Records: records,
	}, nil
}

// GetRun 单条执行记录。
func (s *RobotTaskService) GetRun(ctx context.Context, id string) (*vo.RobotTaskRunVO, error) {
	var run po.RobotTaskRun
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&run).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, robotTaskError(enums.RobotTaskNotExistsEnum, "")
		}
		return nil, err
	}
	return vo.RobotTaskRunFromPO(&run, decodeRobotTaskItems(run.CommandItemsJSON)), nil
}

// Events 执行记录的状态迁移事件（按时间正序）。
func (s *RobotTaskService) Events(ctx context.Context, runID string, limit int) ([]vo.RobotTaskEventVO, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	var rows []po.RobotTaskEvent
	if err := s.db.WithContext(ctx).Where("run_id = ?", runID).
		Order("created_at ASC, id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]vo.RobotTaskEventVO, 0, len(rows))
	for i := range rows {
		out = append(out, vo.RobotTaskEventFromPO(&rows[i]))
	}
	return out, nil
}

// Cancel 取消执行。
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

func specFromDTO(req *dto.RobotTaskDefDTO) taskSpecInput {
	items := make([]po.RobotTaskItem, 0, len(req.Items))
	for _, it := range req.Items {
		items = append(items, po.RobotTaskItem{DeviceAddressID: it.DeviceAddressID, Value: it.Value})
	}
	return taskSpecInput{
		TargetDeviceID:   req.TargetDeviceID,
		TargetDeviceCode: req.TargetDeviceCode,
		SourceDeviceID:   req.SourceDeviceID,
		ActionName:       req.ActionName,
		Goal:             req.Goal,
		StatusAddressID:  req.StatusAddressID,
		CancelAddressID:  req.CancelAddressID,
		TimeoutMS:        req.TimeoutMS,
		Items:            items,
	}
}

func specFromExecuteDTO(req *dto.ExecuteRobotTaskRunDTO) taskSpecInput {
	items := make([]po.RobotTaskItem, 0, len(req.Items))
	for _, it := range req.Items {
		items = append(items, po.RobotTaskItem{DeviceAddressID: it.DeviceAddressID, Value: it.Value})
	}
	return taskSpecInput{
		TargetDeviceID:   req.TargetDeviceID,
		TargetDeviceCode: req.TargetDeviceCode,
		SourceDeviceID:   req.SourceDeviceID,
		ActionName:       req.ActionName,
		Goal:             req.Goal,
		StatusAddressID:  req.StatusAddressID,
		CancelAddressID:  req.CancelAddressID,
		TimeoutMS:        req.TimeoutMS,
		Items:            items,
	}
}

func specFromDef(def *po.RobotTaskDef, items []po.RobotTaskItem) taskSpecInput {
	return taskSpecInput{
		TargetDeviceID:   def.TargetDeviceID,
		TargetDeviceCode: def.TargetDeviceCode,
		SourceDeviceID:   def.SourceDeviceID,
		ActionName:       def.ActionName,
		Goal:             json.RawMessage(def.GoalJSON),
		StatusAddressID:  def.StatusAddressID,
		CancelAddressID:  def.CancelAddressID,
		TimeoutMS:        def.TimeoutMS,
		Items:            items,
	}
}

func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unique")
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
//
// ref 可以是点位 ID，也可以是该设备上的点位名称（如 action:/名称#_state）。
// 界面下拉按名称展示，人工直接填写时通常写名称；校验通过返回归一化后的点位 ID，
// 调用方按 ID 保存快照，运行时采集记录与状态点才能对得上。
func (s *RobotTaskService) validatePoint(ctx context.Context, deviceID, ref string, needRead bool) (string, error) {
	var addr po.DeviceAddress
	q := s.db.WithContext(ctx)
	res := q.Where("id = ?", ref).Limit(1).Find(&addr)
	if res.Error != nil {
		return "", res.Error
	}
	if res.RowsAffected == 0 {
		res = q.Where("device_id = ? AND name = ?", deviceID, ref).Limit(1).Find(&addr)
		if res.Error != nil {
			return "", res.Error
		}
		if res.RowsAffected == 0 {
			return "", robotTaskError(enums.RobotTaskAddressInvalidEnum, fmt.Sprintf("点位 %s 不存在", ref))
		}
	}
	if addr.DeviceID != deviceID || addr.Status != 1 {
		return "", robotTaskError(enums.RobotTaskAddressInvalidEnum, fmt.Sprintf("点位 %s 不属于目标设备或未启用", ref))
	}
	rw := strings.ToUpper(strings.TrimSpace(addr.RwPermission))
	if needRead && !strings.Contains(rw, "R") {
		return "", robotTaskError(enums.RobotTaskAddressInvalidEnum, fmt.Sprintf("状态点位 %s 没有读权限", ref))
	}
	if !needRead && !strings.Contains(rw, "W") {
		return "", robotTaskError(enums.RobotTaskAddressInvalidEnum, fmt.Sprintf("下发点位 %s 没有写权限", ref))
	}
	return addr.ID, nil
}

// validateActionName 校验动作名的通用形态。
//
// 刻意**不**要求以 "/" 开头：动作名是驱动配置里的键，不同协议命名规则不同
// （ROS 2 是 /pick_place，厂商 SDK 可能是 START_JOB）。驱动不认识时会在下发
// 阶段明确拒绝，任务记 FAILED 与原因。
func validateActionName(name string) error {
	if name == "" {
		return robotTaskError(enums.RobotTaskInvalidEnum, "动作名不能为空")
	}
	if len(name) > 128 {
		return robotTaskError(enums.RobotTaskInvalidEnum, "动作名不能超过 128 个字符")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return robotTaskError(enums.RobotTaskInvalidEnum, "动作名不能包含控制字符")
		}
	}
	return nil
}

// normalizeGoalJSON 校验 goal 是 JSON 对象并归一化成紧凑字符串。
func normalizeGoalJSON(raw json.RawMessage) (string, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return "", nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(s), &obj); err != nil || obj == nil {
		return "", robotTaskError(enums.RobotTaskInvalidEnum, "goal 必须是 JSON 对象")
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return "", robotTaskError(enums.RobotTaskInvalidEnum, "goal 无法序列化")
	}
	return string(b), nil
}

// ensureActionCapable 在创建动作任务时确认设备协议声明了 Actions。
func (s *RobotTaskService) ensureActionCapable(ctx context.Context, dev *po.Device) error {
	var proto po.IotProtocol
	if err := s.db.WithContext(ctx).Select("name").Where("id = ?", dev.ProtocolID).First(&proto).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return robotTaskError(enums.RobotTaskActionUnsupportedEnum, "设备引用的协议不存在")
		}
		return err
	}
	if s.actions == nil || !s.actions.ProtocolActions(proto.Name) {
		return robotTaskError(enums.RobotTaskActionUnsupportedEnum, "")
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
