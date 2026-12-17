// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"iot-gateway/enums"
	"iot-gateway/flowengine"
	"iot-gateway/model/dto"
	"iot-gateway/model/po"
	"iot-gateway/model/vo"
	"iot-gateway/response"
)

// FlowScheduleReloader 定时调度引擎热加载入口（生产实现为 *flowengine.Engine）。
type FlowScheduleReloader interface {
	RefreshSchedules()
}

// FlowScheduleService 流程定时调度服务：cron 调度的 CRUD。
//
// 调度引擎自己按节拍检查到点并调用 FlowService 拉起执行；服务层只负责校验/
// 落库，并在写操作后通知引擎立即重新加载调度表。
type FlowScheduleService struct {
	db       *gorm.DB
	reloader FlowScheduleReloader
}

// NewFlowScheduleService 创建定时调度服务。
func NewFlowScheduleService(db *gorm.DB, reloader FlowScheduleReloader) *FlowScheduleService {
	return &FlowScheduleService{db: db, reloader: reloader}
}

type normalizedFlowSchedule struct {
	name        string
	description string
	flowID      string
	flowName    string
	cronExpr    string
	paramsJSON  string
	status      int
}

func (s *FlowScheduleService) validate(ctx context.Context, db *gorm.DB,
	cfg *dto.FlowScheduleDTO, excludeID string, defaultStatus int) (*normalizedFlowSchedule, error) {
	name := strings.TrimSpace(cfg.Name)
	if !validateTriggerRuleName(name) {
		return nil, flowError(enums.FlowScheduleInvalidEnum, "调度名称不能为空且最长 64 字符")
	}
	var dup po.FlowSchedule
	q := db.WithContext(ctx).Where("name = ?", name)
	if excludeID != "" {
		q = q.Where("id <> ?", excludeID)
	}
	if err := q.Limit(1).Find(&dup).Error; err != nil {
		return nil, err
	}
	if dup.ID != "" {
		return nil, flowError(enums.FlowScheduleNameExistsEnum, "")
	}

	flowID := strings.TrimSpace(cfg.FlowID)
	if flowID == "" {
		return nil, flowError(enums.FlowScheduleInvalidEnum, "必须指定目标流程")
	}
	var def po.FlowDef
	if err := db.WithContext(ctx).Where("id = ?", flowID).First(&def).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, flowError(enums.FlowDefNotExistsEnum, "")
		}
		return nil, err
	}
	if def.Status != 1 {
		return nil, flowError(enums.FlowDefDisabledEnum, "")
	}

	cronExpr := strings.TrimSpace(cfg.CronExpr)
	if _, err := flowengine.ParseCron(cronExpr); err != nil {
		return nil, flowError(enums.FlowScheduleInvalidEnum, err.Error())
	}

	params := cfg.Params
	if params == nil {
		params = map[string]any{}
	}
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		return nil, flowError(enums.FlowScheduleInvalidEnum, "params 无法序列化")
	}

	status := defaultStatus
	if cfg.Status != nil {
		status = *cfg.Status
	}
	return &normalizedFlowSchedule{
		name:        name,
		description: cfg.Description,
		flowID:      def.ID,
		flowName:    def.Name,
		cronExpr:    cronExpr,
		paramsJSON:  string(paramsJSON),
		status:      status,
	}, nil
}

// Create 创建定时调度。名称全局唯一，状态缺省启用。
func (s *FlowScheduleService) Create(ctx context.Context, req *dto.FlowScheduleDTO) (*vo.FlowScheduleVO, error) {
	db := s.db.WithContext(ctx)
	n, err := s.validate(ctx, db, req, "", 1)
	if err != nil {
		return nil, err
	}
	now := time.Now().Format(dbTimeLayout)
	row := &po.FlowSchedule{
		Name:        n.name,
		Description: n.description,
		FlowID:      n.flowID,
		FlowName:    n.flowName,
		CronExpr:    n.cronExpr,
		ParamsJSON:  n.paramsJSON,
		Status:      n.status,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := db.Create(row).Error; err != nil {
		return nil, err
	}
	// GORM 的 default:1 会把显式 0 当成"未设置"，停用创建时补一次状态。
	if n.status == 0 {
		if err := db.Model(&po.FlowSchedule{}).Where("id = ?", row.ID).Update("status", 0).Error; err != nil {
			return nil, err
		}
		row.Status = 0
	}
	s.refresh()
	return s.toVO(row), nil
}

// Update 更新定时调度（整对象覆盖；status 省略保留原状态；最近触发记录保留）。
func (s *FlowScheduleService) Update(ctx context.Context, req *dto.UpdateFlowScheduleDTO) (*vo.FlowScheduleVO, error) {
	db := s.db.WithContext(ctx)
	var existing po.FlowSchedule
	if err := db.Where("id = ?", req.ID).First(&existing).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, flowError(enums.FlowScheduleNotExistsEnum, "")
		}
		return nil, err
	}
	n, err := s.validate(ctx, db, &req.FlowScheduleDTO, req.ID, existing.Status)
	if err != nil {
		return nil, err
	}
	now := time.Now().Format(dbTimeLayout)
	updates := map[string]any{
		"name":        n.name,
		"description": n.description,
		"flow_id":     n.flowID,
		"flow_name":   n.flowName,
		"cron_expr":   n.cronExpr,
		"params_json": n.paramsJSON,
		"status":      n.status,
		"updated_at":  now,
	}
	if err := db.Model(&po.FlowSchedule{}).Where("id = ?", req.ID).Updates(updates).Error; err != nil {
		return nil, err
	}
	existing.Name = n.name
	existing.Description = n.description
	existing.FlowID = n.flowID
	existing.FlowName = n.flowName
	existing.CronExpr = n.cronExpr
	existing.ParamsJSON = n.paramsJSON
	existing.Status = n.status
	existing.UpdatedAt = now
	s.refresh()
	return s.toVO(&existing), nil
}

// Delete 删除定时调度；历史流程执行记录保留。
func (s *FlowScheduleService) Delete(ctx context.Context, id string) error {
	db := s.db.WithContext(ctx)
	var existing po.FlowSchedule
	if err := db.Where("id = ?", id).First(&existing).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return flowError(enums.FlowScheduleNotExistsEnum, "")
		}
		return err
	}
	if err := db.Where("id = ?", id).Delete(&po.FlowSchedule{}).Error; err != nil {
		return err
	}
	s.refresh()
	return nil
}

// Get 定时调度详情。
func (s *FlowScheduleService) Get(ctx context.Context, id string) (*vo.FlowScheduleVO, error) {
	var row po.FlowSchedule
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, flowError(enums.FlowScheduleNotExistsEnum, "")
		}
		return nil, err
	}
	return s.toVO(&row), nil
}

// Page 定时调度分页。
func (s *FlowScheduleService) Page(ctx context.Context, req *dto.PageFlowScheduleDTO) (*response.PageVo[vo.FlowScheduleVO], error) {
	db := s.db.WithContext(ctx).Model(&po.FlowSchedule{})
	if name := strings.TrimSpace(req.Name); name != "" {
		db = db.Where("name LIKE ?", "%"+name+"%")
	}
	if req.FlowID != "" {
		db = db.Where("flow_id = ?", req.FlowID)
	}
	if req.Status != nil {
		db = db.Where("status = ?", *req.Status)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, err
	}
	var rows []po.FlowSchedule
	if err := db.Order("created_at DESC, id DESC").
		Offset((req.Page - 1) * req.Size).Limit(req.Size).Find(&rows).Error; err != nil {
		return nil, err
	}
	records := make([]vo.FlowScheduleVO, 0, len(rows))
	for i := range rows {
		records = append(records, *s.toVO(&rows[i]))
	}
	return &response.PageVo[vo.FlowScheduleVO]{
		Page: req.Page, Size: req.Size, Total: total, Records: records,
	}, nil
}

// toVO 转换并现算下一次触发时刻（仅展示）。
func (s *FlowScheduleService) toVO(row *po.FlowSchedule) *vo.FlowScheduleVO {
	out := vo.FlowScheduleFromPO(row)
	if row.Status == 1 {
		if spec, err := flowengine.ParseCron(row.CronExpr); err == nil {
			if next, ok := spec.Next(time.Now()); ok {
				out.NextFireAtMS = next.UnixMilli()
			}
		}
	}
	return out
}

func (s *FlowScheduleService) refresh() {
	if s.reloader == nil {
		return
	}
	s.reloader.RefreshSchedules()
}
