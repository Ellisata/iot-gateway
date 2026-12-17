// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"iot-gateway/appError"
	"iot-gateway/enums"
	"iot-gateway/flowengine"
	"iot-gateway/model/dto"
	"iot-gateway/model/po"
	"iot-gateway/model/vo"
	"iot-gateway/response"
)

// FlowEngine 流程调度引擎入口（生产实现为 *flowengine.Engine）。
type FlowEngine interface {
	Submit(ctx context.Context, run *po.FlowRun) error
	Cancel(ctx context.Context, runID, operator string) error
}

// FlowService 流程编排服务：流程定义 CRUD 与执行记录查询/取消。
type FlowService struct {
	db     *gorm.DB
	engine FlowEngine
}

// NewFlowService 创建流程编排服务。
func NewFlowService(db *gorm.DB, engine FlowEngine) *FlowService {
	return &FlowService{db: db, engine: engine}
}

const flowDefMaxNameRunes = 64

func flowError(e *enums.BusinessEnum, msg string) error {
	if msg == "" {
		msg = e.GetMessage()
	}
	return appError.NewAppErrorCtx(e.GetCode(), msg, e.GetMsgKey())
}

func normalizeFlowDefName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > flowDefMaxNameRunes {
		return "", flowError(enums.FlowInvalidEnum, "流程名称不能为空且最长 64 字符")
	}
	return name, nil
}

// escapeLikePattern 转义 LIKE 模式里的通配符（配合 ESCAPE '\'），
// 避免用户输入的 % / _ 被当作通配符（输入 % 会匹配全部记录）。
func escapeLikePattern(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func flowStepLabel(st *flowengine.StepDef) string {
	if st == nil {
		return ""
	}
	if strings.TrimSpace(st.Name) != "" {
		return st.Name
	}
	return st.ID
}

// flowSubFlowTargets 返回流程定义中 sub_flow / for_each 步骤引用的流程 ID。
func flowSubFlowTargets(def *flowengine.Definition) []string {
	var out []string
	for i := range def.Steps {
		st := &def.Steps[i]
		var next string
		switch st.Type {
		case flowengine.StepTypeSubFlow:
			var cfg flowengine.SubFlowConfig
			if json.Unmarshal(st.Config, &cfg) == nil {
				next = strings.TrimSpace(cfg.FlowID)
			}
		case flowengine.StepTypeForEach:
			var cfg flowengine.ForEachConfig
			if json.Unmarshal(st.Config, &cfg) == nil {
				next = strings.TrimSpace(cfg.FlowID)
			}
		}
		if next != "" {
			out = append(out, next)
		}
	}
	return out
}

// flowSubFlowReaches 判断在内存引用图里从流程 fromID 沿 sub_flow / for_each
// 引用能否到达 targetID，用于保存流程定义时拦截子流程循环调用。
func flowSubFlowReaches(graph map[string][]string, fromID, targetID string) bool {
	if fromID == targetID {
		return true
	}
	visited := make(map[string]struct{})
	queue := []string{fromID}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if _, ok := visited[id]; ok {
			continue
		}
		visited[id] = struct{}{}
		for _, next := range graph[id] {
			if next == targetID {
				return true
			}
			if _, ok := visited[next]; !ok {
				queue = append(queue, next)
			}
		}
	}
	return false
}

func setToSlice(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	return out
}

// loadFlowIDSet 批量查询某张表里存在的 ID 集合（引用完整性校验用）。
func loadFlowIDSet(db *gorm.DB, model any, ids map[string]struct{}) (map[string]struct{}, error) {
	out := make(map[string]struct{}, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []string
	if err := db.Model(model).Where("id IN ?", setToSlice(ids)).Pluck("id", &rows).Error; err != nil {
		return nil, err
	}
	for _, id := range rows {
		out[id] = struct{}{}
	}
	return out, nil
}

// validateFlowDefinition 解析并校验流程定义（结构与引用完整性），返回归一化 JSON。
func (s *FlowService) validateFlowDefinition(ctx context.Context, db *gorm.DB, raw json.RawMessage, currentFlowID string) (string, error) {
	def, err := flowengine.ParseDefinition(raw)
	if err != nil {
		return "", flowError(enums.FlowInvalidEnum, err.Error())
	}

	// 先收集各步骤引用的 ID，批量查询后再逐步骤校验，避免逐步骤/逐点位 N+1。
	q := db.WithContext(ctx)
	taskDefIDs := make(map[string]struct{})
	deviceIDs := make(map[string]struct{})
	addrIDs := make(map[string]struct{})
	webhookIDs := make(map[string]struct{})
	subFlowIDs := make(map[string]struct{})
	for i := range def.Steps {
		st := &def.Steps[i]
		switch st.Type {
		case flowengine.StepTypeRobotTask:
			var cfg flowengine.RobotTaskConfig
			if json.Unmarshal(st.Config, &cfg) == nil && cfg.TaskDefID != "" {
				taskDefIDs[cfg.TaskDefID] = struct{}{}
			}
		case flowengine.StepTypeWritePoint:
			var cfg flowengine.WritePointConfig
			if json.Unmarshal(st.Config, &cfg) == nil {
				if cfg.DeviceID != "" {
					deviceIDs[cfg.DeviceID] = struct{}{}
				}
				for _, it := range cfg.Items {
					if it.DeviceAddressID != "" {
						addrIDs[it.DeviceAddressID] = struct{}{}
					}
				}
			}
		case flowengine.StepTypeNotify:
			var cfg flowengine.NotifyConfig
			if json.Unmarshal(st.Config, &cfg) == nil && cfg.WebhookID != "" {
				webhookIDs[cfg.WebhookID] = struct{}{}
			}
		case flowengine.StepTypeActionGoal:
			var cfg flowengine.ActionGoalConfig
			if json.Unmarshal(st.Config, &cfg) == nil && cfg.DeviceID != "" {
				deviceIDs[cfg.DeviceID] = struct{}{}
			}
		case flowengine.StepTypeSubFlow:
			var cfg flowengine.SubFlowConfig
			if json.Unmarshal(st.Config, &cfg) == nil {
				if id := strings.TrimSpace(cfg.FlowID); id != "" {
					subFlowIDs[id] = struct{}{}
				}
			}
		case flowengine.StepTypeForEach:
			var cfg flowengine.ForEachConfig
			if json.Unmarshal(st.Config, &cfg) == nil {
				if id := strings.TrimSpace(cfg.FlowID); id != "" {
					subFlowIDs[id] = struct{}{}
				}
			}
		}
	}
	taskDefSet, err := loadFlowIDSet(q, &po.RobotTaskDef{}, taskDefIDs)
	if err != nil {
		return "", err
	}
	webhookSet, err := loadFlowIDSet(q, &po.AlarmWebhook{}, webhookIDs)
	if err != nil {
		return "", err
	}
	devices := make(map[string]po.Device, len(deviceIDs))
	if len(deviceIDs) > 0 {
		var rows []po.Device
		if err := q.Where("id IN ?", setToSlice(deviceIDs)).Find(&rows).Error; err != nil {
			return "", err
		}
		for _, dev := range rows {
			devices[dev.ID] = dev
		}
	}
	addrs, err := loadFlowAddressesByIDs(q, setToSlice(addrIDs))
	if err != nil {
		return "", err
	}
	flowByID := make(map[string]po.FlowDef)
	flowGraph := make(map[string][]string)
	if len(subFlowIDs) > 0 {
		var flowRows []po.FlowDef
		if err := q.Select("id", "name", "status", "definition_json").Find(&flowRows).Error; err != nil {
			return "", err
		}
		for i := range flowRows {
			row := &flowRows[i]
			flowByID[row.ID] = *row
			if parsed, err := flowengine.ParseDefinition([]byte(row.DefinitionJSON)); err == nil {
				flowGraph[row.ID] = flowSubFlowTargets(parsed)
			}
		}
	}

	for i := range def.Steps {
		st := &def.Steps[i]
		switch st.Type {
		case flowengine.StepTypeRobotTask:
			var cfg flowengine.RobotTaskConfig
			if err := json.Unmarshal(st.Config, &cfg); err != nil {
				return "", flowError(enums.FlowStepInvalidEnum, fmt.Sprintf("步骤「%s」的机器人任务配置不合法", flowStepLabel(st)))
			}
			if _, ok := taskDefSet[cfg.TaskDefID]; !ok {
				return "", flowError(enums.FlowStepInvalidEnum, fmt.Sprintf("步骤「%s」引用的机器人任务定义不存在", flowStepLabel(st)))
			}

		case flowengine.StepTypeWritePoint:
			var cfg flowengine.WritePointConfig
			if err := json.Unmarshal(st.Config, &cfg); err != nil {
				return "", flowError(enums.FlowStepInvalidEnum, fmt.Sprintf("步骤「%s」的点位下发配置不合法", flowStepLabel(st)))
			}
			dev, ok := devices[cfg.DeviceID]
			if !ok {
				return "", flowError(enums.FlowStepInvalidEnum, fmt.Sprintf("步骤「%s」引用的设备不存在", flowStepLabel(st)))
			}
			if dev.Status != 1 {
				return "", flowError(enums.FlowStepInvalidEnum, fmt.Sprintf("步骤「%s」引用的设备「%s」未启用", flowStepLabel(st), dev.Name))
			}
			for _, it := range cfg.Items {
				addr, ok := addrs[it.DeviceAddressID]
				if !ok {
					return "", flowError(enums.FlowStepInvalidEnum,
						fmt.Sprintf("步骤「%s」引用的点位 %s 不存在", flowStepLabel(st), it.DeviceAddressID))
				}
				if addr.DeviceID != dev.ID || addr.Status != 1 {
					return "", flowError(enums.FlowStepInvalidEnum,
						fmt.Sprintf("步骤「%s」的点位「%s」不属于设备或未启用", flowStepLabel(st), addr.Name))
				}
				if !strings.Contains(strings.ToUpper(addr.RwPermission), "W") {
					return "", flowError(enums.FlowStepInvalidEnum,
						fmt.Sprintf("步骤「%s」的点位「%s」没有写权限", flowStepLabel(st), addr.Name))
				}
			}

		case flowengine.StepTypeWaitPoint:
			var cfg flowengine.WaitPointConfig
			if err := json.Unmarshal(st.Config, &cfg); err != nil {
				return "", flowError(enums.FlowStepInvalidEnum, fmt.Sprintf("步骤「%s」的等待条件配置不合法", flowStepLabel(st)))
			}
			if err := validateFlowWaitConditions(ctx, db, flowStepLabel(st), cfg.Conditions); err != nil {
				return "", err
			}

		case flowengine.StepTypeScript:
			var cfg flowengine.ScriptConfig
			if err := json.Unmarshal(st.Config, &cfg); err != nil {
				return "", flowError(enums.FlowStepInvalidEnum, fmt.Sprintf("步骤「%s」的脚本配置不合法", flowStepLabel(st)))
			}
			if err := flowengine.ValidateScript(cfg.Script); err != nil {
				return "", flowError(enums.FlowStepInvalidEnum, fmt.Sprintf("步骤「%s」%s", flowStepLabel(st), err.Error()))
			}

		case flowengine.StepTypeSubFlow:
			var cfg flowengine.SubFlowConfig
			if err := json.Unmarshal(st.Config, &cfg); err != nil {
				return "", flowError(enums.FlowStepInvalidEnum, fmt.Sprintf("步骤「%s」的子流程配置不合法", flowStepLabel(st)))
			}
			targetID := strings.TrimSpace(cfg.FlowID)
			if targetID == currentFlowID && currentFlowID != "" {
				return "", flowError(enums.FlowStepInvalidEnum,
					fmt.Sprintf("步骤「%s」的子流程不能调用流程自身", flowStepLabel(st)))
			}
			target, ok := flowByID[targetID]
			if !ok {
				return "", flowError(enums.FlowStepInvalidEnum,
					fmt.Sprintf("步骤「%s」引用的子流程不存在", flowStepLabel(st)))
			}
			if target.Status != 1 {
				return "", flowError(enums.FlowStepInvalidEnum,
					fmt.Sprintf("步骤「%s」引用的子流程「%s」未启用", flowStepLabel(st), target.Name))
			}
			if currentFlowID != "" && flowSubFlowReaches(flowGraph, target.ID, currentFlowID) {
				return "", flowError(enums.FlowStepInvalidEnum,
					fmt.Sprintf("步骤「%s」引用的子流程形成循环调用", flowStepLabel(st)))
			}

		case flowengine.StepTypeNotify:
			var cfg flowengine.NotifyConfig
			if err := json.Unmarshal(st.Config, &cfg); err != nil {
				return "", flowError(enums.FlowStepInvalidEnum, fmt.Sprintf("步骤「%s」的通知配置不合法", flowStepLabel(st)))
			}
			if cfg.WebhookID != "" {
				if _, ok := webhookSet[cfg.WebhookID]; !ok {
					return "", flowError(enums.FlowStepInvalidEnum,
						fmt.Sprintf("步骤「%s」引用的报警 Webhook 不存在", flowStepLabel(st)))
				}
			}

		case flowengine.StepTypeHTTP:
			// 结构与 URL/模板语法已在 flowengine.ParseDefinition 中校验，无引用完整性要求。

		case flowengine.StepTypeForEach:
			var cfg flowengine.ForEachConfig
			if err := json.Unmarshal(st.Config, &cfg); err != nil {
				return "", flowError(enums.FlowStepInvalidEnum, fmt.Sprintf("步骤「%s」的 for_each 配置不合法", flowStepLabel(st)))
			}
			targetID := strings.TrimSpace(cfg.FlowID)
			if targetID == currentFlowID && currentFlowID != "" {
				return "", flowError(enums.FlowStepInvalidEnum,
					fmt.Sprintf("步骤「%s」的 for_each 不能调用流程自身", flowStepLabel(st)))
			}
			target, ok := flowByID[targetID]
			if !ok {
				return "", flowError(enums.FlowStepInvalidEnum,
					fmt.Sprintf("步骤「%s」引用的子流程不存在", flowStepLabel(st)))
			}
			if target.Status != 1 {
				return "", flowError(enums.FlowStepInvalidEnum,
					fmt.Sprintf("步骤「%s」引用的子流程「%s」未启用", flowStepLabel(st), target.Name))
			}
			if currentFlowID != "" && flowSubFlowReaches(flowGraph, target.ID, currentFlowID) {
				return "", flowError(enums.FlowStepInvalidEnum,
					fmt.Sprintf("步骤「%s」的 for_each 形成循环调用", flowStepLabel(st)))
			}

		case flowengine.StepTypeActionGoal:
			var cfg flowengine.ActionGoalConfig
			if err := json.Unmarshal(st.Config, &cfg); err != nil {
				return "", flowError(enums.FlowStepInvalidEnum, fmt.Sprintf("步骤「%s」的动作配置不合法", flowStepLabel(st)))
			}
			if err := validateActionName(cfg.ActionName); err != nil {
				return "", flowError(enums.FlowStepInvalidEnum, fmt.Sprintf("步骤「%s」%s", flowStepLabel(st), err.Error()))
			}
			dev, ok := devices[cfg.DeviceID]
			if !ok {
				return "", flowError(enums.FlowStepInvalidEnum, fmt.Sprintf("步骤「%s」引用的设备不存在", flowStepLabel(st)))
			}
			if dev.Status != 1 {
				return "", flowError(enums.FlowStepInvalidEnum,
					fmt.Sprintf("步骤「%s」引用的设备「%s」未启用", flowStepLabel(st), dev.Name))
			}
		}
	}
	b, err := json.Marshal(def)
	if err != nil {
		return "", flowError(enums.FlowInvalidEnum, "流程定义无法序列化")
	}
	return string(b), nil
}

// CreateDef 创建流程定义。名称全局唯一，版本从 1 开始。
func (s *FlowService) CreateDef(ctx context.Context, req *dto.FlowDefDTO) (*vo.FlowDefVO, error) {
	name, err := normalizeFlowDefName(req.Name)
	if err != nil {
		return nil, err
	}
	db := s.db.WithContext(ctx)
	var dup int64
	if err := db.Model(&po.FlowDef{}).Where("name = ?", name).Count(&dup).Error; err != nil {
		return nil, err
	}
	if dup > 0 {
		return nil, flowError(enums.FlowNameExistsEnum, "")
	}
	defJSON, err := s.validateFlowDefinition(ctx, db, req.Definition, "")
	if err != nil {
		return nil, err
	}
	status := 1
	if req.Status != nil {
		status = *req.Status
	}
	now := time.Now().Format(dbTimeLayout)
	row := &po.FlowDef{
		Name:           name,
		Description:    req.Description,
		Status:         status,
		DefinitionJSON: defJSON,
		Version:        1,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(row).Error; err != nil {
			// 并发创建同名流程时由唯一索引兜底，返回业务错误而非原始 SQLite 错误。
			if isUniqueErr(err) {
				return flowError(enums.FlowNameExistsEnum, "")
			}
			return err
		}
		// GORM 的 default:1 会把显式 0 当成"未设置"，停用创建时补一次状态。
		// 与创建放在同一事务里，避免第二步失败留下状态为 1 的残留行。
		if status == 0 {
			if err := tx.Model(&po.FlowDef{}).Where("id = ?", row.ID).Update("status", 0).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if status == 0 {
		row.Status = 0
	}
	return vo.FlowDefFromPO(row), nil
}

// UpdateDef 更新流程定义（整份覆盖；status 省略时保留原状态；version +1）。
func (s *FlowService) UpdateDef(ctx context.Context, req *dto.UpdateFlowDefDTO) (*vo.FlowDefVO, error) {
	db := s.db.WithContext(ctx)
	var existing po.FlowDef
	if err := db.Where("id = ?", req.ID).First(&existing).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, flowError(enums.FlowDefNotExistsEnum, "")
		}
		return nil, err
	}
	if req.Version != nil && *req.Version != existing.Version {
		return nil, flowError(enums.FlowVersionConflictEnum, "")
	}
	name, err := normalizeFlowDefName(req.Name)
	if err != nil {
		return nil, err
	}
	var dup int64
	if err := db.Model(&po.FlowDef{}).Where("name = ? AND id <> ?", name, req.ID).Count(&dup).Error; err != nil {
		return nil, err
	}
	if dup > 0 {
		return nil, flowError(enums.FlowNameExistsEnum, "")
	}
	defJSON, err := s.validateFlowDefinition(ctx, db, req.Definition, req.ID)
	if err != nil {
		return nil, err
	}
	status := existing.Status
	if req.Status != nil {
		status = *req.Status
	}
	now := time.Now().Format(dbTimeLayout)
	version := existing.Version + 1
	updates := map[string]any{
		"name":            name,
		"description":     req.Description,
		"status":          status,
		"definition_json": defJSON,
		"version":         version,
		"updated_at":      now,
	}
	res := db.Model(&po.FlowDef{}).
		Where("id = ? AND version = ?", req.ID, existing.Version).
		Updates(updates)
	if res.Error != nil {
		if isUniqueErr(res.Error) {
			return nil, flowError(enums.FlowNameExistsEnum, "")
		}
		return nil, res.Error
	}
	// 读取后到写入前被并发修改（version 已变）：不覆盖他人保存。
	if res.RowsAffected == 0 {
		return nil, flowError(enums.FlowVersionConflictEnum, "")
	}
	existing.Name = name
	existing.Description = req.Description
	existing.Status = status
	existing.DefinitionJSON = defJSON
	existing.Version = version
	existing.UpdatedAt = now
	return vo.FlowDefFromPO(&existing), nil
}

// DeleteDef 删除流程定义；被事件触发规则、定时调度或报警触发引用时拒绝删除，历史执行记录保留。
func (s *FlowService) DeleteDef(ctx context.Context, id string) error {
	db := s.db.WithContext(ctx)
	var existing po.FlowDef
	if err := db.Where("id = ?", id).First(&existing).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return flowError(enums.FlowDefNotExistsEnum, "")
		}
		return err
	}
	var refs int64
	if err := db.Model(&po.TriggerRule{}).
		Where("action_type = ? AND flow_id = ?", po.TriggerActionFlow, id).
		Count(&refs).Error; err != nil {
		return err
	}
	if refs > 0 {
		return flowError(enums.FlowInUseByTriggerRuleEnum, "")
	}
	var schedRefs int64
	if err := db.Model(&po.FlowSchedule{}).Where("flow_id = ?", id).Count(&schedRefs).Error; err != nil {
		return err
	}
	if schedRefs > 0 {
		return flowError(enums.FlowInUseByScheduleEnum, "")
	}
	var alarmRefs int64
	if err := db.Model(&po.FlowAlarmTrigger{}).Where("flow_id = ?", id).Count(&alarmRefs).Error; err != nil {
		return err
	}
	if alarmRefs > 0 {
		return flowError(enums.FlowInUseByAlarmTriggerEnum, "")
	}
	if err := ensureFlowNotReferencedBySubFlow(db, id); err != nil {
		return err
	}
	return db.Where("id = ?", id).Delete(&po.FlowDef{}).Error
}

// PageDef 流程定义分页。
func (s *FlowService) PageDef(ctx context.Context, req *dto.PageFlowDefDTO) (*response.PageVo[vo.FlowDefVO], error) {
	db := s.db.WithContext(ctx).Model(&po.FlowDef{})
	if name := strings.TrimSpace(req.Name); name != "" {
		db = db.Where("name LIKE ? ESCAPE '\\'", "%"+escapeLikePattern(name)+"%")
	}
	if req.Status != nil {
		db = db.Where("status = ?", *req.Status)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, err
	}
	var rows []po.FlowDef
	if err := db.Order("created_at DESC, id DESC").
		Offset((req.Page - 1) * req.Size).Limit(req.Size).Find(&rows).Error; err != nil {
		return nil, err
	}
	records := make([]vo.FlowDefVO, 0, len(rows))
	for i := range rows {
		records = append(records, *vo.FlowDefSummaryFromPO(&rows[i]))
	}
	return &response.PageVo[vo.FlowDefVO]{
		Page: req.Page, Size: req.Size, Total: total, Records: records,
	}, nil
}

// GetDef 流程定义详情（含 wait_point 条件点位元信息）。
func (s *FlowService) GetDef(ctx context.Context, id string) (*vo.FlowDefVO, error) {
	var row po.FlowDef
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, flowError(enums.FlowDefNotExistsEnum, "")
		}
		return nil, err
	}
	out := vo.FlowDefFromPO(&row)
	if err := s.enrichFlowConditionAddresses(ctx, s.db, out); err != nil {
		return nil, err
	}
	return out, nil
}

// ResourceOptions 汇总现有流程定义中声明过的互斥资源名（去重、排序），
// 供表单下拉补全，降低手输资源名拼错导致互斥失效的概率。
// 历史坏定义直接跳过，不影响选项列表。
func (s *FlowService) ResourceOptions(ctx context.Context) ([]string, error) {
	var rows []po.FlowDef
	if err := s.db.WithContext(ctx).Select("definition_json").Find(&rows).Error; err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for i := range rows {
		// 只解 resources 字段，不跑完整定义校验（坏 JSON 直接跳过）。
		var def struct {
			Resources []string `json:"resources"`
		}
		if err := json.Unmarshal([]byte(rows[i].DefinitionJSON), &def); err != nil {
			continue
		}
		for _, rawName := range def.Resources {
			name := strings.TrimSpace(rawName)
			if name == "" {
				continue
			}
			if _, ok := seen[name]; ok {
				continue
			}
			seen[name] = struct{}{}
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// Execute 按流程定义创建一次执行并交给调度引擎。返回时执行记录已持久化（PENDING）。
func (s *FlowService) Execute(ctx context.Context, req *dto.ExecuteFlowRunDTO, source, operator string) (*vo.FlowRunVO, error) {
	flowID := strings.TrimSpace(req.FlowID)
	var def po.FlowDef
	if err := s.db.WithContext(ctx).Where("id = ?", flowID).First(&def).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, flowError(enums.FlowDefNotExistsEnum, "")
		}
		return nil, err
	}
	if def.Status != 1 {
		return nil, flowError(enums.FlowDefDisabledEnum, "")
	}
	// 防御直接改库导致的坏定义：执行前再解析一次。
	if _, err := flowengine.ParseDefinition([]byte(def.DefinitionJSON)); err != nil {
		return nil, flowError(enums.FlowInvalidEnum, "流程定义无效: "+err.Error())
	}
	params := req.Params
	if params == nil {
		params = map[string]any{}
	}
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		return nil, flowError(enums.FlowInvalidEnum, "params 无法序列化")
	}
	now := time.Now().Format(dbTimeLayout)
	if source == "" {
		source = "api"
	}
	run := &po.FlowRun{
		FlowID:         def.ID,
		FlowName:       def.Name,
		DefinitionJSON: def.DefinitionJSON,
		ParamsJSON:     string(paramsJSON),
		Status:         po.FlowPending,
		ContextJSON:    "{}",
		Source:         source,
		Operator:       operator,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.engine.Submit(ctx, run); err != nil {
		return nil, err
	}
	return vo.FlowRunFromPO(run, nil), nil
}

// StartFlow 供事件触发规则调用：按流程 ID 创建一次执行，返回执行记录 ID。
func (s *FlowService) StartFlow(ctx context.Context, flowID string, params map[string]any,
	source, operator string) (string, error) {
	run, err := s.Execute(ctx, &dto.ExecuteFlowRunDTO{FlowID: flowID, Params: params}, source, operator)
	if err != nil {
		return "", err
	}
	return run.ID, nil
}

// PageRuns 流程执行记录分页。
func (s *FlowService) PageRuns(ctx context.Context, req *dto.PageFlowRunDTO) (*response.PageVo[vo.FlowRunVO], error) {
	db := s.db.WithContext(ctx).Model(&po.FlowRun{})
	if status := strings.ToUpper(strings.TrimSpace(req.Status)); status != "" {
		db = db.Where("status = ?", status)
	}
	if req.FlowID != "" {
		db = db.Where("flow_id = ?", req.FlowID)
	}
	if name := strings.TrimSpace(req.FlowName); name != "" {
		db = db.Where("flow_name LIKE ? ESCAPE '\\'", "%"+escapeLikePattern(name)+"%")
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, err
	}
	var rows []po.FlowRun
	if err := db.Order("created_at DESC, id DESC").
		Offset((req.Page - 1) * req.Size).Limit(req.Size).Find(&rows).Error; err != nil {
		return nil, err
	}
	records := make([]vo.FlowRunVO, 0, len(rows))
	for i := range rows {
		records = append(records, *vo.FlowRunFromPO(&rows[i], nil))
	}
	return &response.PageVo[vo.FlowRunVO]{
		Page: req.Page, Size: req.Size, Total: total, Records: records,
	}, nil
}

// GetRun 流程执行记录详情（含已执行的步骤记录）。
func (s *FlowService) GetRun(ctx context.Context, id string) (*vo.FlowRunVO, error) {
	var run po.FlowRun
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&run).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, flowError(enums.FlowRunNotExistsEnum, "")
		}
		return nil, err
	}
	var steps []po.FlowStepRun
	if err := s.db.WithContext(ctx).Where("run_id = ?", id).
		Order("created_at ASC, id ASC").Find(&steps).Error; err != nil {
		return nil, err
	}
	stepVOs := make([]vo.FlowStepRunVO, 0, len(steps))
	for i := range steps {
		stepVOs = append(stepVOs, vo.FlowStepRunFromPO(&steps[i]))
	}
	out := vo.FlowRunFromPO(&run, stepVOs)
	out.DefinitionSteps = vo.FlowStepsFromDefinition(run.DefinitionJSON)
	return out, nil
}

// Events 流程执行的状态迁移事件（按时间正序）。
func (s *FlowService) Events(ctx context.Context, runID string, limit int) ([]vo.FlowEventVO, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	var rows []po.FlowEvent
	if err := s.db.WithContext(ctx).Where("run_id = ?", runID).
		Order("created_at ASC, id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]vo.FlowEventVO, 0, len(rows))
	for i := range rows {
		out = append(out, vo.FlowEventFromPO(&rows[i]))
	}
	return out, nil
}

// Cancel 取消流程执行。
func (s *FlowService) Cancel(ctx context.Context, id, operator string) error {
	err := s.engine.Cancel(ctx, id, operator)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, flowengine.ErrRunNotActive):
		return flowError(enums.FlowRunNotActiveEnum, "")
	default:
		return flowError(enums.FlowInvalidEnum, "取消失败: "+err.Error())
	}
}
