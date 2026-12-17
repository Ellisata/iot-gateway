// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"context"
	"errors"
	"strings"

	"github.com/Ellisata/iot-gateway-sdk/driver"
	"iot-gateway/appError"
	"iot-gateway/enums"
	"iot-gateway/model/dto"
	"iot-gateway/model/vo"
	"iot-gateway/pluginhost"
)

// ==================== 表单条目列表查询（从设备读取 topic 列表） ====================
//
// 与点位扫描同属 DeviceScanService、共用 deviceScan.enabled 总开关：
// 两者都是设备表单/页面上的同步查询入口，失败模式与用户处置一致（同一套错误码，
// 只新增"该协议不支持读取 topic 列表"）。
//
// 与点扫的三处差异：
//   - 目标是**尚未保存**的表单配置（客户端提供 protocolJson），不是已存在的设备行；
//   - **无会话**：不碰采集连接，也不涉及串口占用提示（busyHintFor 不加）；
//   - 结果要么完整拿到要么失败，没有部分结果/截断/未扫完标志。

// TopicListSource 条目列表查询的能力来源（TopicListSpecs）与调用出口（ListTopics）。
// 生产实现是 *pluginhost.Manager；单独拆出来是为了服务层能用替身测试。
type TopicListSource interface {
	// TopicListSpecs 当前已加载插件声明的全部条目列表能力（每次现算）。
	TopicListSpecs() []driver.ProtocolTopicList
	// ListTopics 按表单当前的 protocolJSON 读取设备上的条目列表。
	ListTopics(ctx context.Context, protocol, protocolJSON string) (*driver.TopicListResult, error)
}

// TopicCapability 返回某个协议是否支持「从设备读取 topic 列表」。
//
// 与 PointCapability 同一条取舍：不支持时返回 200 + supported=false，而不是报错。
func (s *DeviceScanService) TopicCapability(ctx context.Context, protocolName string) (*vo.TopicCapabilityVO, error) {
	out := &vo.TopicCapabilityVO{
		Enabled:   s.engine.Enabled(),
		Protocol:  protocolName,
		Supported: false,
	}
	if s.manager == nil || protocolName == "" {
		return out, nil
	}
	for _, tl := range s.manager.TopicListSpecs() {
		if tl.Protocol != protocolName {
			continue
		}
		out.Supported = true
		out.Spec = topicSpecVO(tl.Spec)
		break
	}
	return out, nil
}

// ListTopics 按表单当前配置读取设备上已有的条目列表。
//
// 复用 deviceScan.enabled 总开关（不开新的）；同步调用，网关侧插件预算被钳在
// 9s 以内（与点扫同一组常量，见 pluginhost.ListTopics）。
func (s *DeviceScanService) ListTopics(ctx context.Context, req *dto.ListTopicsDTO) (*vo.TopicListVO, error) {
	if !s.engine.Enabled() {
		return nil, appError.NewAppErrorCtx(
			enums.DeviceScanDisabledEnum.GetCode(),
			enums.DeviceScanDisabledEnum.GetMessage(),
			enums.DeviceScanDisabledEnum.GetMsgKey())
	}

	protocolName := strings.TrimSpace(req.ProtocolName)
	if protocolName == "" {
		return nil, appError.NewAppErrorCtx(
			enums.DeviceScanParamInvalidEnum.GetCode(),
			"protocolName 不能为空",
			enums.DeviceScanParamInvalidEnum.GetMsgKey())
	}
	// 只校验是合法 JSON 对象；**不解析/不校验 topics 字段** —— 表单里该字段恰恰
	// 可能还空着或写坏，插件只读取连接相关字段。
	protocolJSON, err := normalizeScanProtocolJSON(req.ProtocolJSON)
	if err != nil {
		return nil, appError.NewAppErrorCtx(
			enums.DeviceScanParamInvalidEnum.GetCode(),
			err.Error(),
			enums.DeviceScanParamInvalidEnum.GetMsgKey())
	}

	// 能力现算，不建缓存表（理由同 protocolSupportsPointScan）。
	if !s.protocolSupportsTopicList(protocolName) {
		return nil, appError.NewAppError(enums.DeviceTopicListUnsupportedEnum.GetCode(),
			enums.DeviceTopicListUnsupportedEnum.GetMessage())
	}

	result, err := s.manager.ListTopics(ctx, protocolName, protocolJSON)
	if err != nil {
		return nil, topicListError(err)
	}
	return topicListVO(protocolName, result), nil
}

// protocolSupportsTopicList 该协议是否声明了条目列表能力（每次现算）。
func (s *DeviceScanService) protocolSupportsTopicList(protocolName string) bool {
	if s.manager == nil || protocolName == "" {
		return false
	}
	for _, tl := range s.manager.TopicListSpecs() {
		if tl.Protocol == protocolName {
			return true
		}
	}
	return false
}

// topicListError 把条目列表查询的失败映射成业务错误码。
//
// 能归到"不支持该协议"的就归到 40028；其余一律 40026 并带出插件原文 ——
// 失败原因几乎都是动态的（url 缺失/非法、连不上 rosbridge、rosapi 缺失、
// 超时），回一句固定译文等于把最有用的信息丢掉。不复用 busyHintFor：
// 本能力无会话，串口占用提示在这里是无意义噪声。
func topicListError(listErr error) error {
	if errors.Is(listErr, pluginhost.ErrTopicListUnsupported) {
		return appError.NewAppError(enums.DeviceTopicListUnsupportedEnum.GetCode(),
			enums.DeviceTopicListUnsupportedEnum.GetMessage())
	}
	if errors.Is(listErr, context.DeadlineExceeded) {
		return appError.NewAppError(enums.DeviceScanParamInvalidEnum.GetCode(),
			"读取 topic 列表超时（rosbridge 未在预算内响应）："+listErr.Error())
	}
	return appError.NewAppError(enums.DeviceScanParamInvalidEnum.GetCode(),
		"读取 topic 列表失败："+listErr.Error())
}

// topicSpecVO 把插件契约的条目列表规格投影成响应 VO。
func topicSpecVO(spec driver.TopicListSpec) *vo.TopicSpecVO {
	return &vo.TopicSpecVO{
		Title:           spec.Title,
		Description:     spec.Description,
		TitleI18n:       spec.TitleI18n,
		DescriptionI18n: spec.DescriptionI18n,
	}
}

// topicListVO 把插件契约的条目列表结果投影成响应 VO。
//
// 逐字段搬运且保证 Topics 非 nil：空结果序列化为 [] 而不是 null。
func topicListVO(protocolName string, r *driver.TopicListResult) *vo.TopicListVO {
	out := &vo.TopicListVO{
		Protocol: protocolName,
		Topics:   []vo.TopicVO{},
	}
	if r == nil {
		return out
	}
	out.ElapsedMs = r.ElapsedMs
	for i := range r.Topics {
		t := &r.Topics[i]
		out.Topics = append(out.Topics, vo.TopicVO{Name: t.Name, Type: t.Type})
	}
	return out
}
