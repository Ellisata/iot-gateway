// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"encoding/json"
	"strings"

	"gorm.io/gorm"

	"iot-gateway/appError"
	"iot-gateway/enums"
	"iot-gateway/flowengine"
	"iot-gateway/model/po"
)

// flowRefs 流程定义里引用的设备、点位与机器人任务定义（用于删除保护）。
//
// 流程定义以 JSON 保存步骤配置，表间没有外键：被引用的设备/点位/任务定义
// 被删掉后流程仍在库里，执行到该步骤时才报 "不存在"。因此与事件触发规则
// 同一口径，在删除动作发生前拦截。
type flowRefs struct {
	deviceIDs  map[string]struct{}
	addrIDs    map[string]struct{}
	taskDefIDs map[string]struct{}
}

func loadFlowRefs(tx *gorm.DB) (*flowRefs, error) {
	refs := &flowRefs{
		deviceIDs:  make(map[string]struct{}),
		addrIDs:    make(map[string]struct{}),
		taskDefIDs: make(map[string]struct{}),
	}
	var defs []po.FlowDef
	if err := tx.Select("id", "definition_json").Find(&defs).Error; err != nil {
		return nil, err
	}
	for i := range defs {
		// JSON 坏掉的流程定义引擎执行时本来就会判失败，不让它挡住删除。
		def, err := flowengine.ParseDefinition([]byte(defs[i].DefinitionJSON))
		if err != nil {
			continue
		}
		for _, st := range def.Steps {
			switch st.Type {
			case flowengine.StepTypeWritePoint:
				var cfg flowengine.WritePointConfig
				if json.Unmarshal(st.Config, &cfg) != nil {
					continue
				}
				if cfg.DeviceID != "" {
					refs.deviceIDs[cfg.DeviceID] = struct{}{}
				}
				for _, it := range cfg.Items {
					refs.addrIDs[it.DeviceAddressID] = struct{}{}
				}
			case flowengine.StepTypeRobotTask:
				var cfg flowengine.RobotTaskConfig
				if json.Unmarshal(st.Config, &cfg) == nil && cfg.TaskDefID != "" {
					refs.taskDefIDs[cfg.TaskDefID] = struct{}{}
				}
			case flowengine.StepTypeActionGoal:
				var cfg flowengine.ActionGoalConfig
				if json.Unmarshal(st.Config, &cfg) == nil && cfg.DeviceID != "" {
					refs.deviceIDs[cfg.DeviceID] = struct{}{}
				}
			}
		}
	}
	return refs, nil
}

func ensureDevicesNotReferencedByFlows(tx *gorm.DB, deviceIDs []string) error {
	if len(deviceIDs) == 0 {
		return nil
	}
	refs, err := loadFlowRefs(tx)
	if err != nil {
		return err
	}
	for _, id := range deviceIDs {
		if _, ok := refs.deviceIDs[id]; ok {
			return appError.NewAppErrorCtx(
				enums.DeviceReferencedByFlowEnum.GetCode(),
				enums.DeviceReferencedByFlowEnum.GetMessage(),
				enums.DeviceReferencedByFlowEnum.GetMsgKey())
		}
	}
	// write_point 点位引用的地址都属于某个设备：删除设备也会连带删掉这些点位。
	if len(refs.addrIDs) == 0 {
		return nil
	}
	var addrs []po.DeviceAddress
	if err := tx.Select("id", "device_id").Where("device_id IN ?", deviceIDs).Find(&addrs).Error; err != nil {
		return err
	}
	for _, a := range addrs {
		if _, ok := refs.addrIDs[a.ID]; ok {
			return appError.NewAppErrorCtx(
				enums.DeviceReferencedByFlowEnum.GetCode(),
				enums.DeviceReferencedByFlowEnum.GetMessage(),
				enums.DeviceReferencedByFlowEnum.GetMsgKey())
		}
	}
	return nil
}

func ensureAddressesNotReferencedByFlows(tx *gorm.DB, addressIDs []string) error {
	if len(addressIDs) == 0 {
		return nil
	}
	refs, err := loadFlowRefs(tx)
	if err != nil {
		return err
	}
	for _, id := range addressIDs {
		if _, ok := refs.addrIDs[id]; ok {
			return appError.NewAppErrorCtx(
				enums.DeviceAddressReferencedByFlowEnum.GetCode(),
				enums.DeviceAddressReferencedByFlowEnum.GetMessage(),
				enums.DeviceAddressReferencedByFlowEnum.GetMsgKey())
		}
	}
	return nil
}

func ensureRobotTaskDefNotReferencedByFlow(tx *gorm.DB, taskDefID string) error {
	if taskDefID == "" {
		return nil
	}
	refs, err := loadFlowRefs(tx)
	if err != nil {
		return err
	}
	if _, ok := refs.taskDefIDs[taskDefID]; ok {
		return appError.NewAppErrorCtx(
			enums.RobotTaskInUseByFlowEnum.GetCode(),
			enums.RobotTaskInUseByFlowEnum.GetMessage(),
			enums.RobotTaskInUseByFlowEnum.GetMsgKey())
	}
	return nil
}

// ensureFlowNotReferencedBySubFlow 拦截删除被其他流程定义通过 sub_flow / for_each
// 步骤引用的流程。流程 JSON 里的引用没有外键，删除前扫描其余定义；坏定义跳过。
func ensureFlowNotReferencedBySubFlow(tx *gorm.DB, flowID string) error {
	if flowID == "" {
		return nil
	}
	var defs []po.FlowDef
	if err := tx.Select("id", "definition_json").Where("id <> ?", flowID).Find(&defs).Error; err != nil {
		return err
	}
	for i := range defs {
		def, err := flowengine.ParseDefinition([]byte(defs[i].DefinitionJSON))
		if err != nil {
			continue
		}
		for _, st := range def.Steps {
			var refID string
			switch st.Type {
			case flowengine.StepTypeSubFlow:
				var cfg flowengine.SubFlowConfig
				if json.Unmarshal(st.Config, &cfg) == nil {
					refID = strings.TrimSpace(cfg.FlowID)
				}
			case flowengine.StepTypeForEach:
				var cfg flowengine.ForEachConfig
				if json.Unmarshal(st.Config, &cfg) == nil {
					refID = strings.TrimSpace(cfg.FlowID)
				}
			}
			if refID != "" && refID == flowID {
				return flowError(enums.FlowInUseBySubFlowEnum, "")
			}
		}
	}
	return nil
}
