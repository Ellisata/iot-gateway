// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Ellisata/iot-gateway-sdk/driver"
	"iot-gateway/enums"
	"iot-gateway/model/dto"
	"iot-gateway/pluginhost"
	"iot-gateway/testutil/drivertest"
)

// ==================== 表单条目列表查询（服务层） ====================

func topicListSpecs(protocol string) []driver.ProtocolTopicList {
	return []driver.ProtocolTopicList{{
		Protocol: protocol,
		Spec: driver.TopicListSpec{
			Title:           "从设备读取 topic 列表",
			Description:     "列出设备上全部 topic",
			TitleI18n:       map[string]string{"en": "Read topic list from device"},
			DescriptionI18n: map[string]string{"en": "List all topics"},
			MaxBudgetMs:     8000,
		},
	}}
}

// TestTopicCapabilityReportsSupported 支持的协议返回规格，不支持返回 200 + false。
func TestTopicCapabilityReportsSupported(t *testing.T) {
	src := &fakePointSource{topicSpecs: topicListSpecs(drivertest.TestProtocol)}
	svc, _, _ := pointScanFixture(t, true, src)

	cap, err := svc.TopicCapability(context.Background(), drivertest.TestProtocol)
	if err != nil {
		t.Fatalf("TopicCapability: %v", err)
	}
	if !cap.Enabled || !cap.Supported {
		t.Fatalf("能力 = %+v，期望都可用", cap)
	}
	if cap.Spec == nil || cap.Spec.Title != "从设备读取 topic 列表" || cap.Spec.Description == "" {
		t.Fatalf("规格 = %+v", cap.Spec)
	}
	if cap.Spec.TitleI18n["en"] == "" {
		t.Error("i18n 译文应透传")
	}

	// 未声明的协议：Supported=false，Spec 为 nil。
	cap, err = svc.TopicCapability(context.Background(), "Other.Protocol")
	if err != nil {
		t.Fatalf("TopicCapability: %v", err)
	}
	if !cap.Enabled || cap.Supported || cap.Spec != nil {
		t.Fatalf("未声明协议能力 = %+v，期望 supported=false 且无 spec", cap)
	}

	// 总开关关闭：Enabled=false，Supported 仍反映协议能力。
	svcOff, _, _ := pointScanFixture(t, false, src)
	cap, err = svcOff.TopicCapability(context.Background(), drivertest.TestProtocol)
	if err != nil {
		t.Fatalf("TopicCapability: %v", err)
	}
	if cap.Enabled || !cap.Supported {
		t.Fatalf("开关关闭时能力 = %+v，期望 enabled=false supported=true", cap)
	}
}

// TestListTopicsSuccess 成功路径：参数透传、结果逐字段映射、不解析 topics 字段。
func TestListTopicsSuccess(t *testing.T) {
	src := &fakePointSource{
		topicSpecs: topicListSpecs(drivertest.TestProtocol),
		topicResult: &driver.TopicListResult{
			Topics: []driver.TopicInfo{
				{Name: "/joint_states", Type: "sensor_msgs/msg/JointState"},
				{Name: "/tf"},
			},
			ElapsedMs: 12,
		},
	}
	svc, _, _ := pointScanFixture(t, true, src)

	// topics 字段写坏/类型不对也必须透传成功 —— 服务层不解析它。
	req := &dto.ListTopicsDTO{
		ProtocolName: drivertest.TestProtocol,
		ProtocolJSON: json.RawMessage(`{"url":"ws://10.0.0.9:9090","topics":123}`),
	}
	res, err := svc.ListTopics(context.Background(), req)
	if err != nil {
		t.Fatalf("ListTopics: %v", err)
	}
	if res.Protocol != drivertest.TestProtocol {
		t.Errorf("Protocol = %q", res.Protocol)
	}
	if len(res.Topics) != 2 || res.Topics[0].Name != "/joint_states" ||
		res.Topics[0].Type != "sensor_msgs/msg/JointState" || res.Topics[1].Type != "" {
		t.Errorf("Topics = %+v", res.Topics)
	}
	if res.ElapsedMs != 12 {
		t.Errorf("ElapsedMs = %d", res.ElapsedMs)
	}
	if src.gotTopicProto != drivertest.TestProtocol {
		t.Errorf("透传协议 = %q", src.gotTopicProto)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(src.gotTopicProtoJS), &sent); err != nil {
		t.Fatalf("透传配置不是合法 JSON: %v (%s)", err, src.gotTopicProtoJS)
	}
	if sent["url"] != "ws://10.0.0.9:9090" {
		t.Errorf("透传配置 url = %v", sent["url"])
	}
	if v, ok := sent["topics"].(float64); !ok || v != 123 {
		t.Errorf("topics 字段不应被服务层改写/拒绝: %v", sent["topics"])
	}
}

// TestListTopicsEmptyResult 空结果序列化为非 nil 空切片。
func TestListTopicsEmptyResult(t *testing.T) {
	src := &fakePointSource{
		topicSpecs:  topicListSpecs(drivertest.TestProtocol),
		topicResult: &driver.TopicListResult{},
	}
	svc, _, _ := pointScanFixture(t, true, src)

	res, err := svc.ListTopics(context.Background(), &dto.ListTopicsDTO{
		ProtocolName: drivertest.TestProtocol,
		ProtocolJSON: json.RawMessage(`{"url":"ws://x"}`),
	})
	if err != nil {
		t.Fatalf("ListTopics: %v", err)
	}
	if res.Topics == nil || len(res.Topics) != 0 {
		t.Fatalf("Topics = %#v，期望非 nil 空切片", res.Topics)
	}
}

// TestListTopicsDisabled 总开关关闭返回 40021 且不调用插件。
func TestListTopicsDisabled(t *testing.T) {
	src := &fakePointSource{topicSpecs: topicListSpecs(drivertest.TestProtocol)}
	svc, _, _ := pointScanFixture(t, false, src)

	_, err := svc.ListTopics(context.Background(), &dto.ListTopicsDTO{
		ProtocolName: drivertest.TestProtocol,
		ProtocolJSON: json.RawMessage(`{"url":"ws://x"}`),
	})
	assertBusinessCode(t, err, enums.DeviceScanDisabledEnum.GetCode())
	if src.gotTopicProto != "" {
		t.Error("开关关闭时不应调用插件来源")
	}
}

// TestListTopicsUnsupportedProtocol 协议未声明能力返回 40028。
func TestListTopicsUnsupportedProtocol(t *testing.T) {
	src := &fakePointSource{}
	svc, _, _ := pointScanFixture(t, true, src)

	_, err := svc.ListTopics(context.Background(), &dto.ListTopicsDTO{
		ProtocolName: drivertest.TestProtocol,
		ProtocolJSON: json.RawMessage(`{"url":"ws://x"}`),
	})
	assertBusinessCode(t, err, enums.DeviceTopicListUnsupportedEnum.GetCode())
}

// TestListTopicsInvalidParams 协议名为空或 protocolJson 不是对象返回 40026。
func TestListTopicsInvalidParams(t *testing.T) {
	src := &fakePointSource{topicSpecs: topicListSpecs(drivertest.TestProtocol)}
	svc, _, _ := pointScanFixture(t, true, src)

	cases := []struct {
		name string
		req  *dto.ListTopicsDTO
	}{
		{"协议名为空", &dto.ListTopicsDTO{ProtocolName: "  ", ProtocolJSON: json.RawMessage(`{"url":"ws://x"}`)}},
		{"配置为空", &dto.ListTopicsDTO{ProtocolName: drivertest.TestProtocol}},
		{"配置为数组", &dto.ListTopicsDTO{ProtocolName: drivertest.TestProtocol, ProtocolJSON: json.RawMessage(`[]`)}},
		{"配置非法 JSON", &dto.ListTopicsDTO{ProtocolName: drivertest.TestProtocol, ProtocolJSON: json.RawMessage(`{bad`)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.ListTopics(context.Background(), tc.req)
			assertBusinessCode(t, err, enums.DeviceScanParamInvalidEnum.GetCode())
		})
	}
	if src.gotTopicProto != "" {
		t.Error("参数非法时不应调用插件来源")
	}
}

// TestListTopicsErrorMapping 失败映射：不支持→40028；超时/动态错误→40026 并带原文。
func TestListTopicsErrorMapping(t *testing.T) {
	makeSvc := func(err error) *DeviceScanService {
		src := &fakePointSource{
			topicSpecs: topicListSpecs(drivertest.TestProtocol),
			topicErr:   err,
		}
		svc, _, _ := pointScanFixture(t, true, src)
		return svc
	}
	req := &dto.ListTopicsDTO{
		ProtocolName: drivertest.TestProtocol,
		ProtocolJSON: json.RawMessage(`{"url":"ws://x"}`),
	}

	// 管理器报不支持（能力刚好在现算与调用之间变化）。
	_, err := makeSvc(pluginhost.ErrTopicListUnsupported).ListTopics(context.Background(), req)
	assertBusinessCode(t, err, enums.DeviceTopicListUnsupportedEnum.GetCode())

	// 超时：40026，提示超时。
	_, err = makeSvc(context.DeadlineExceeded).ListTopics(context.Background(), req)
	assertBusinessCode(t, err, enums.DeviceScanParamInvalidEnum.GetCode())
	if !strings.Contains(err.Error(), "超时") {
		t.Errorf("超时错误应说明超时: %v", err)
	}

	// 动态失败：40026，带插件原文。
	_, err = makeSvc(errors.New("ros2: 连接 rosbridge 失败: dial tcp: i/o timeout")).ListTopics(context.Background(), req)
	assertBusinessCode(t, err, enums.DeviceScanParamInvalidEnum.GetCode())
	if !strings.Contains(err.Error(), "读取 topic 列表失败") || !strings.Contains(err.Error(), "连接 rosbridge 失败") {
		t.Errorf("动态失败应带前缀与插件原文: %v", err)
	}
}
