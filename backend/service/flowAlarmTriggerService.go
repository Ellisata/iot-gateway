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

	"iot-gateway/alarm"
	"iot-gateway/enums"
	"iot-gateway/flowengine"
	"iot-gateway/model/dto"
	"iot-gateway/model/po"
	"iot-gateway/model/vo"
	"iot-gateway/response"
)

// FlowAlarmTriggerReloader 报警触发配置热加载入口（生产实现为 *flowengine.Engine）。
type FlowAlarmTriggerReloader interface {
	RefreshAlarmTriggers()
}

// FlowAlarmTriggerService 报警触发流程配置服务：CRUD 与校验。
//
// 引擎自己消费报警事件并拉起流程；服务层只负责校验/落库，并在写操作后
// 通知引擎立即重新加载触发配置表。
type FlowAlarmTriggerService struct {
	db       *gorm.DB
	reloader FlowAlarmTriggerReloader
}

// NewFlowAlarmTriggerService 创建报警触发流程配置服务。
func NewFlowAlarmTriggerService(db *gorm.DB, reloader FlowAlarmTriggerReloader) *FlowAlarmTriggerService {
	return &FlowAlarmTriggerService{db: db, reloader: reloader}
}

var (
	allowedAlarmTriggerAlarmTypes = map[string]struct{}{
		alarm.TypeOffline:   {},
		alarm.TypeQuality:   {},
		alarm.TypeThreshold: {},
		alarm.TypeRecover:   {},
	}
	allowedAlarmTriggerTargetTypes = map[string]struct{}{
		alarm.TypeDevice:         {},
		alarm.TypeChannel:        {},
		alarm.TypePoint:          {},
		alarm.TypePointThreshold: {},
	}
)

type normalizedFlowAlarmTrigger struct {
	name        string
	description string
	flowID      string
	flowName    string
	onStatus    string
	alarmTypes  string
	targetTypes string
	levels      string
	paramsJSON  string
	status      int
}

// normalizeAlarmTriggerList 去重、去空并校验过滤列表。allowed 为 nil 表示只做长度校验。
func normalizeAlarmTriggerList(values []string, allowed map[string]struct{}, field string) (string, error) {
	if len(values) > 20 {
		return "", flowError(enums.FlowAlarmTriggerInvalidEnum, field+" 不能超过 20 项")
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, raw := range values {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if len(v) > 32 {
			return "", flowError(enums.FlowAlarmTriggerInvalidEnum, field+" 取值过长")
		}
		if allowed != nil {
			if _, ok := allowed[v]; !ok {
				return "", flowError(enums.FlowAlarmTriggerInvalidEnum, field+" 取值「"+v+"」不支持")
			}
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	b, err := json.Marshal(out)
	if err != nil {
		return "", flowError(enums.FlowAlarmTriggerInvalidEnum, field+" 无法序列化")
	}
	return string(b), nil
}

func (s *FlowAlarmTriggerService) validate(ctx context.Context, db *gorm.DB,
	cfg *dto.FlowAlarmTriggerDTO, excludeID string, defaultStatus int) (*normalizedFlowAlarmTrigger, error) {
	name := strings.TrimSpace(cfg.Name)
	if !validateTriggerRuleName(name) {
		return nil, flowError(enums.FlowAlarmTriggerInvalidEnum, "触发名称不能为空且最长 64 字符")
	}
	var dup po.FlowAlarmTrigger
	q := db.WithContext(ctx).Where("name = ?", name)
	if excludeID != "" {
		q = q.Where("id <> ?", excludeID)
	}
	if err := q.Limit(1).Find(&dup).Error; err != nil {
		return nil, err
	}
	if dup.ID != "" {
		return nil, flowError(enums.FlowAlarmTriggerNameExistsEnum, "")
	}

	flowID := strings.TrimSpace(cfg.FlowID)
	if flowID == "" {
		return nil, flowError(enums.FlowAlarmTriggerInvalidEnum, "必须指定目标流程")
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

	onStatus := strings.ToLower(strings.TrimSpace(cfg.OnStatus))
	if onStatus == "" {
		onStatus = flowengine.AlarmOnActive
	}
	switch onStatus {
	case flowengine.AlarmOnActive, flowengine.AlarmOnCleared, flowengine.AlarmOnAny:
	default:
		return nil, flowError(enums.FlowAlarmTriggerInvalidEnum, "触发时机不合法（支持 active / cleared / any）")
	}

	alarmRaw, err := normalizeAlarmTriggerList(cfg.AlarmTypes, allowedAlarmTriggerAlarmTypes, "alarmTypes")
	if err != nil {
		return nil, err
	}
	targetRaw, err := normalizeAlarmTriggerList(cfg.TargetTypes, allowedAlarmTriggerTargetTypes, "targetTypes")
	if err != nil {
		return nil, err
	}
	levelRaw, err := normalizeAlarmTriggerList(cfg.Levels, nil, "levels")
	if err != nil {
		return nil, err
	}

	params := cfg.Params
	if params == nil {
		params = map[string]any{}
	}
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		return nil, flowError(enums.FlowAlarmTriggerInvalidEnum, "params 无法序列化")
	}

	status := defaultStatus
	if cfg.Status != nil {
		status = *cfg.Status
	}
	return &normalizedFlowAlarmTrigger{
		name:        name,
		description: cfg.Description,
		flowID:      def.ID,
		flowName:    def.Name,
		onStatus:    onStatus,
		alarmTypes:  alarmRaw,
		targetTypes: targetRaw,
		levels:      levelRaw,
		paramsJSON:  string(paramsJSON),
		status:      status,
	}, nil
}

// Create 创建报警触发配置。名称全局唯一，状态缺省启用。
func (s *FlowAlarmTriggerService) Create(ctx context.Context, req *dto.FlowAlarmTriggerDTO) (*vo.FlowAlarmTriggerVO, error) {
	db := s.db.WithContext(ctx)
	n, err := s.validate(ctx, db, req, "", 1)
	if err != nil {
		return nil, err
	}
	now := time.Now().Format(dbTimeLayout)
	row := &po.FlowAlarmTrigger{
		Name:            n.name,
		Description:     n.description,
		FlowID:          n.flowID,
		FlowName:        n.flowName,
		OnStatus:        n.onStatus,
		AlarmTypesJSON:  n.alarmTypes,
		TargetTypesJSON: n.targetTypes,
		LevelsJSON:      n.levels,
		ParamsJSON:      n.paramsJSON,
		Status:          n.status,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.Create(row).Error; err != nil {
		return nil, err
	}
	if n.status == 0 {
		if err := db.Model(&po.FlowAlarmTrigger{}).Where("id = ?", row.ID).Update("status", 0).Error; err != nil {
			return nil, err
		}
		row.Status = 0
	}
	s.refresh()
	return vo.FlowAlarmTriggerFromPO(row), nil
}

// Update 更新报警触发配置（整对象覆盖；status 省略保留原状态；最近触发记录保留）。
func (s *FlowAlarmTriggerService) Update(ctx context.Context, req *dto.UpdateFlowAlarmTriggerDTO) (*vo.FlowAlarmTriggerVO, error) {
	db := s.db.WithContext(ctx)
	var existing po.FlowAlarmTrigger
	if err := db.Where("id = ?", req.ID).First(&existing).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, flowError(enums.FlowAlarmTriggerNotExistsEnum, "")
		}
		return nil, err
	}
	n, err := s.validate(ctx, db, &req.FlowAlarmTriggerDTO, req.ID, existing.Status)
	if err != nil {
		return nil, err
	}
	now := time.Now().Format(dbTimeLayout)
	updates := map[string]any{
		"name":              n.name,
		"description":       n.description,
		"flow_id":           n.flowID,
		"flow_name":         n.flowName,
		"on_status":         n.onStatus,
		"alarm_types_json":  n.alarmTypes,
		"target_types_json": n.targetTypes,
		"levels_json":       n.levels,
		"params_json":       n.paramsJSON,
		"status":            n.status,
		"updated_at":        now,
	}
	if err := db.Model(&po.FlowAlarmTrigger{}).Where("id = ?", req.ID).Updates(updates).Error; err != nil {
		return nil, err
	}
	existing.Name = n.name
	existing.Description = n.description
	existing.FlowID = n.flowID
	existing.FlowName = n.flowName
	existing.OnStatus = n.onStatus
	existing.AlarmTypesJSON = n.alarmTypes
	existing.TargetTypesJSON = n.targetTypes
	existing.LevelsJSON = n.levels
	existing.ParamsJSON = n.paramsJSON
	existing.Status = n.status
	existing.UpdatedAt = now
	s.refresh()
	return vo.FlowAlarmTriggerFromPO(&existing), nil
}

// Delete 删除报警触发配置；历史流程执行记录保留。
func (s *FlowAlarmTriggerService) Delete(ctx context.Context, id string) error {
	db := s.db.WithContext(ctx)
	var existing po.FlowAlarmTrigger
	if err := db.Where("id = ?", id).First(&existing).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return flowError(enums.FlowAlarmTriggerNotExistsEnum, "")
		}
		return err
	}
	if err := db.Where("id = ?", id).Delete(&po.FlowAlarmTrigger{}).Error; err != nil {
		return err
	}
	s.refresh()
	return nil
}

// Get 报警触发配置详情。
func (s *FlowAlarmTriggerService) Get(ctx context.Context, id string) (*vo.FlowAlarmTriggerVO, error) {
	var row po.FlowAlarmTrigger
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, flowError(enums.FlowAlarmTriggerNotExistsEnum, "")
		}
		return nil, err
	}
	return vo.FlowAlarmTriggerFromPO(&row), nil
}

// Page 报警触发配置分页。
func (s *FlowAlarmTriggerService) Page(ctx context.Context, req *dto.PageFlowAlarmTriggerDTO) (*response.PageVo[vo.FlowAlarmTriggerVO], error) {
	db := s.db.WithContext(ctx).Model(&po.FlowAlarmTrigger{})
	if name := strings.TrimSpace(req.Name); name != "" {
		db = db.Where("name LIKE ?", "%"+name+"%")
	}
	if flowID := strings.TrimSpace(req.FlowID); flowID != "" {
		db = db.Where("flow_id = ?", flowID)
	}
	if req.Status != nil {
		db = db.Where("status = ?", *req.Status)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, err
	}
	var rows []po.FlowAlarmTrigger
	if err := db.Order("created_at DESC, id DESC").
		Offset((req.Page - 1) * req.Size).Limit(req.Size).Find(&rows).Error; err != nil {
		return nil, err
	}
	records := make([]vo.FlowAlarmTriggerVO, 0, len(rows))
	for i := range rows {
		records = append(records, *vo.FlowAlarmTriggerFromPO(&rows[i]))
	}
	return &response.PageVo[vo.FlowAlarmTriggerVO]{
		Page: req.Page, Size: req.Size, Total: total, Records: records,
	}, nil
}

func (s *FlowAlarmTriggerService) refresh() {
	if s.reloader != nil {
		s.reloader.RefreshAlarmTriggers()
	}
}
