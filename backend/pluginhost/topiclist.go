// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package pluginhost

// ==================== 驱动插件适配层：表单条目列表查询 ====================
//
// 本文件与 discovery.go / pointdiscovery.go 逐函数同构，管的是 listTopics
// 方法（设备配置表单的「从设备读取 topic 列表」）。三者的支点各不相同：
//
//	discovery.go      扫**网络**：无会话、一次 RPC 一个目标、可取消。
//	pointdiscovery.go 扫**设备点位**：目标是一台已存在的设备，复用它的采集会话。
//	本文件             读**设备条目**：目标是表单当前尚未保存的连接配置，无会话、
//	                无部分结果 —— 只是一次元数据查询。
//
// 与会话无关，因此本文件没有串口回退逻辑；但预算钳制与点扫**同一条理由**
// （同步 HTTP + main.go 的 10s 关机宽限），直接复用同一个 clamp 常量与余量。

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/Ellisata/iot-gateway-sdk/driver"
	"github.com/Ellisata/iot-gateway-sdk/driversdk"
	"github.com/Ellisata/iot-gateway-sdk/pluginwire"
)

// ErrTopicListUnsupported 当前没有任何已加载的插件为该协议提供条目列表能力。
var ErrTopicListUnsupported = errors.New("pluginhost: 该协议不支持读取 topic 列表")

// TopicListSpecs 返回当前已加载插件声明的全部条目列表能力（按协议名排序）。
//
// **每次现算，不维护缓存表。** 热升级只替换 lp.meta，而 registrationSig 不含
// TopicList —— 与 Discovery / PointDiscovery 是同一个坑、同一条取舍：缓存会停在
// 旧值上，症状是"插件明明加了能力、前端却一直没有"，且两边日志都写着成功。
// 返回的 spec 是副本（含 i18n map 的独立拷贝），避免调用方改写污染已加载插件的 meta。
func (m *Manager) TopicListSpecs() []driver.ProtocolTopicList {
	m.mu.Lock()
	defer m.mu.Unlock()

	var out []driver.ProtocolTopicList
	for _, lp := range m.plugins {
		for i := range lp.meta.Protocols {
			p := &lp.meta.Protocols[i]
			if p.TopicList == nil {
				continue
			}
			spec := *p.TopicList
			spec.TitleI18n = cloneStringMap(spec.TitleI18n)
			spec.DescriptionI18n = cloneStringMap(spec.DescriptionI18n)
			out = append(out, driver.ProtocolTopicList{Protocol: p.Name, Spec: spec})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Protocol < out[j].Protocol })
	return out
}

// topicListSpecFor 找到提供该协议的插件的链接与它声明的条目列表规格。
//
// 返回 link 而不是进程指针：热升级要能把调用从旧进程挪到新进程（同 scanSpecFor）。
func (m *Manager) topicListSpecFor(protocol string) (*pluginLink, driver.TopicListSpec, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, lp := range m.plugins {
		for i := range lp.meta.Protocols {
			p := &lp.meta.Protocols[i]
			if p.Name != protocol || p.TopicList == nil {
				continue
			}
			return lp.link, *p.TopicList, true
		}
	}
	return nil, driver.TopicListSpec{}, false
}

// ListTopics 让提供 protocol 的插件进程按表单当前配置读取设备上的条目列表。
//
// protocolJSON 是**表单里尚未保存的配置**（客户端传入，与 DiscoverPoints 从
// device 行读取的信任边界不同）—— 它只决定插件这一次去连哪个地址，不落库、
// 不改变任何已保存设备；与「测试连接」是同一个信任边界。
//
// **无会话**：不分配插件侧会话、不持有跨调用资源，与 ProbeTargets 同一条取舍。
//
// 超时 = min(插件自报的 MaxBudgetMs, pointScanGatewayBudgetCapMs) + pointScanRPCGrace。
// 与点扫共用同一组钳制常量：这条链路同样是**同步 HTTP**，最坏 9s < main.go 的
// 10s 关机宽限（见 pointdiscovery.go 里那两个常量的说明）。
func (m *Manager) ListTopics(ctx context.Context, protocol, protocolJSON string) (*driver.TopicListResult, error) {
	link, spec, ok := m.topicListSpecFor(protocol)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrTopicListUnsupported, protocol)
	}

	budget := budgetWithinGatewayCap(spec.MaxBudgetMs)
	ctx, cancel := context.WithTimeout(ctx, budget+pointScanRPCGrace)
	defer cancel()

	cl, err := link.acquire(ctx)
	if err != nil {
		return nil, err
	}

	var reply driver.TopicListResult
	if err := cl.call(ctx, pluginwire.MethodListTopics, driversdk.ListTopicsParams{
		Protocol:     protocol,
		ProtocolJSON: protocolJSON,
		BudgetMs:     int(budget / time.Millisecond),
	}, &reply); err != nil {
		return nil, err
	}
	return &reply, nil
}
