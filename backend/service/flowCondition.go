// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Ellisata/iot-gateway-sdk/driver"
	"gorm.io/gorm"

	"iot-gateway/enums"
	"iot-gateway/flowengine"
	"iot-gateway/model/po"
	"iot-gateway/model/vo"
	"iot-gateway/triggerrule"
)

// 流程 wait_point 步骤的条件点位校验与详情投影。
//
// 校验口径与事件触发规则的条件完全一致（可采集、可读、绑定属性可读、采集组
// 可用、类型可比较、算子/操作数合法），只是错误码归到流程域；复用同一套
// kindOfAddressType / validateAddressThreshold 真源，避免两处算子矩阵漂移。

func flowStepInvalidErr(stepLabel, msg string) error {
	return flowError(enums.FlowStepInvalidEnum, "步骤「"+stepLabel+"」"+msg)
}

func loadFlowAddressesByIDs(db *gorm.DB, ids []string) (map[string]po.DeviceAddress, error) {
	out := make(map[string]po.DeviceAddress, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []po.DeviceAddress
	if err := db.Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, a := range rows {
		out[a.ID] = a
	}
	return out, nil
}

func loadFlowDevicesByIDs(db *gorm.DB, addrs map[string]po.DeviceAddress) (map[string]po.Device, error) {
	ids := make([]string, 0)
	seen := make(map[string]struct{})
	for _, a := range addrs {
		if _, ok := seen[a.DeviceID]; ok {
			continue
		}
		seen[a.DeviceID] = struct{}{}
		ids = append(ids, a.DeviceID)
	}
	out := make(map[string]po.Device, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []po.Device
	if err := db.Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, d := range rows {
		out[d.ID] = d
	}
	return out, nil
}

func loadFlowProtocolNames(db *gorm.DB, devices map[string]po.Device) (map[string]string, error) {
	ids := make([]string, 0)
	seen := make(map[string]struct{})
	for _, d := range devices {
		if d.ProtocolID == "" {
			continue
		}
		if _, ok := seen[d.ProtocolID]; ok {
			continue
		}
		seen[d.ProtocolID] = struct{}{}
		ids = append(ids, d.ProtocolID)
	}
	out := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []po.IotProtocol
	if err := db.Select("id", "name").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, p := range rows {
		out[p.ID] = p.Name
	}
	return out, nil
}

func loadFlowPropertyAccessModes(db *gorm.DB, addrs map[string]po.DeviceAddress) (map[string]string, error) {
	ids := make([]string, 0)
	seen := make(map[string]struct{})
	for _, a := range addrs {
		if a.PropertyID == "" {
			continue
		}
		if _, ok := seen[a.PropertyID]; ok {
			continue
		}
		seen[a.PropertyID] = struct{}{}
		ids = append(ids, a.PropertyID)
	}
	out := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []po.ThingModelProperty
	if err := db.Select("id", "access_mode").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, p := range rows {
		out[p.ID] = p.AccessMode
	}
	return out, nil
}

func loadFlowGroupsByAddresses(db *gorm.DB, addrs map[string]po.DeviceAddress) (map[string]po.CollectorGroup, error) {
	ids := make([]string, 0)
	seen := make(map[string]struct{})
	for _, a := range addrs {
		if a.GroupID == "" {
			continue
		}
		if _, ok := seen[a.GroupID]; ok {
			continue
		}
		seen[a.GroupID] = struct{}{}
		ids = append(ids, a.GroupID)
	}
	out := make(map[string]po.CollectorGroup, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []po.CollectorGroup
	if err := db.Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, g := range rows {
		out[g.ID] = g
	}
	return out, nil
}

// validateFlowWaitConditions 校验 wait_point 步骤的条件点位与比较算子。
func validateFlowWaitConditions(ctx context.Context, db *gorm.DB, stepLabel string,
	conds triggerrule.Conditions) error {
	ids := make([]string, 0)
	seen := make(map[string]struct{})
	for _, g := range conds.Groups {
		for _, c := range g.Conditions {
			if _, ok := seen[c.AddressID]; ok {
				continue
			}
			seen[c.AddressID] = struct{}{}
			ids = append(ids, c.AddressID)
		}
	}
	q := db.WithContext(ctx)
	addrs, err := loadFlowAddressesByIDs(q, ids)
	if err != nil {
		return err
	}
	devices, err := loadFlowDevicesByIDs(q, addrs)
	if err != nil {
		return err
	}
	protocols, err := loadFlowProtocolNames(q, devices)
	if err != nil {
		return err
	}
	props, err := loadFlowPropertyAccessModes(q, addrs)
	if err != nil {
		return err
	}
	groups, err := loadFlowGroupsByAddresses(q, addrs)
	if err != nil {
		return err
	}
	for _, g := range conds.Groups {
		for _, c := range g.Conditions {
			a, ok := addrs[c.AddressID]
			if !ok || a.Status != 1 {
				return flowStepInvalidErr(stepLabel, "引用的条件点位 "+c.AddressID+" 不存在或未启用")
			}
			dev, ok := devices[a.DeviceID]
			if !ok || dev.Status != 1 {
				return flowStepInvalidErr(stepLabel, "的条件点位「"+a.Name+"」所属设备不存在或未启用")
			}
			if !strings.Contains(strings.ToUpper(a.RwPermission), "R") {
				return flowStepInvalidErr(stepLabel, "的条件点位「"+a.Name+"」没有读权限，不会被采集")
			}
			if a.PropertyID != "" {
				if mode, ok := props[a.PropertyID]; ok && !strings.Contains(strings.ToUpper(mode), "R") {
					return flowStepInvalidErr(stepLabel, "的条件点位「"+a.Name+"」绑定的物模型属性为只写，不会被采集")
				}
			}
			if a.GroupID != "" {
				grp, ok := groups[a.GroupID]
				if !ok || grp.Status != 1 || grp.DeviceID != a.DeviceID {
					return flowStepInvalidErr(stepLabel, "的条件点位「"+a.Name+"」绑定的采集组不可用，不会被采集")
				}
			}
			kind := kindOfAddressType(protocols[dev.ProtocolID], a.DataType)
			if kind == "" {
				return flowStepInvalidErr(stepLabel, "的条件点位「"+a.Name+"」的数据类型无法识别")
			}
			if kind == driver.KindTime {
				return flowStepInvalidErr(stepLabel, "的条件点位「"+a.Name+"」是时间类型，不支持等待条件")
			}
			if err := validateAddressThreshold(true, c.Op, c.Values, kind); err != nil {
				return flowStepInvalidErr(stepLabel, "的条件点位「"+a.Name+"」："+err.Error())
			}
		}
	}
	return nil
}

// enrichFlowConditionAddresses 为流程定义详情填充 wait_point 条件点位的元信息，
// 前端据此把 addressId 还原成设备 + 点位并选择可用算子。
func (s *FlowService) enrichFlowConditionAddresses(ctx context.Context, db *gorm.DB, out *vo.FlowDefVO) error {
	ids := make([]string, 0)
	seen := make(map[string]struct{})
	for _, st := range out.Steps {
		if st.Type != flowengine.StepTypeWaitPoint || len(st.Config) == 0 {
			continue
		}
		var cfg flowengine.WaitPointConfig
		if err := json.Unmarshal(st.Config, &cfg); err != nil {
			continue
		}
		for _, g := range cfg.Conditions.Groups {
			for _, c := range g.Conditions {
				if _, ok := seen[c.AddressID]; ok {
					continue
				}
				seen[c.AddressID] = struct{}{}
				ids = append(ids, c.AddressID)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	q := db.WithContext(ctx)
	addrs, err := loadFlowAddressesByIDs(q, ids)
	if err != nil {
		return err
	}
	devices, err := loadFlowDevicesByIDs(q, addrs)
	if err != nil {
		return err
	}
	protocols, err := loadFlowProtocolNames(q, devices)
	if err != nil {
		return err
	}
	list := make([]vo.TriggerRuleAddressVO, 0, len(ids))
	for _, id := range ids {
		a, ok := addrs[id]
		if !ok {
			list = append(list, vo.TriggerRuleAddressVO{ID: id})
			continue
		}
		dev := devices[a.DeviceID]
		list = append(list, vo.TriggerRuleAddressVO{
			ID:           a.ID,
			DeviceID:     a.DeviceID,
			DeviceName:   dev.Name,
			ProtocolName: protocols[dev.ProtocolID],
			Name:         a.Name,
			Label:        a.Label,
			DataType:     a.DataType,
			Kind:         kindOfAddressType(protocols[dev.ProtocolID], a.DataType),
			RwPermission: a.RwPermission,
		})
	}
	out.ConditionAddresses = list
	return nil
}
