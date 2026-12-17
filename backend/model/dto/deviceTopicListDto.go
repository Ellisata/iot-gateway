// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package dto

import "encoding/json"

// ==================== 表单条目列表查询 DTO ====================
//
// 与点位扫描同一个页面族与总开关（deviceScan.enabled），但面向的是**尚未保存**
// 的设备配置表单（protocolJson 由客户端提供），与「测试连接」同一信任边界。

// TopicCapabilityQueryDTO 查询某个协议是否支持「从设备读取 topic 列表」。
type TopicCapabilityQueryDTO struct {
	// ProtocolName 协议名（= iot_protocol.name）。
	ProtocolName string `form:"protocolName" binding:"required"`
}

// ListTopicsDTO 按表单当前的连接配置读取设备上的条目列表（ROS 2 的 topic）。
type ListTopicsDTO struct {
	// ProtocolName 协议名（= Meta.Protocols[].Name）。
	ProtocolName string `json:"protocolName" binding:"required"`

	// ProtocolJSON 表单当前的协议配置对象。可能不完整（topics 尚未填写/写坏），
	// 服务端只校验它是合法 JSON 对象，不要求通过驱动的完整配置解析 —— 插件
	// 只读取连接相关字段。
	ProtocolJSON json.RawMessage `json:"protocolJson" binding:"required"`
}
