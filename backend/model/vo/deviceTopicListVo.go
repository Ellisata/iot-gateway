// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package vo

// ==================== 表单条目列表查询 VO ====================
//
// 与 devicePointScanVo.go 同一条取舍：不把插件契约类型直接暴露到 HTTP 响应里，
// 前端只看到网关这一层的稳定形状。

// TopicSpecVO 一个协议声明的条目列表能力规格。
type TopicSpecVO struct {
	// Title 按钮/入口的显示名（插件声明，如「从设备读取 topic 列表」）。
	Title string `json:"title"`
	// Description 该协议读取列表的行为说明，作为提示展示给用户。
	Description string `json:"description,omitempty"`
	// TitleI18n / DescriptionI18n 可选的按语言覆盖文案（键 zh-cn / en）。
	TitleI18n       map[string]string `json:"titleI18n,omitempty"`
	DescriptionI18n map[string]string `json:"descriptionI18n,omitempty"`
}

// TopicCapabilityVO 某个协议是否支持「从设备读取 topic 列表」。
//
// Enabled（deviceScan.enabled 总开关）与 Supported（协议能力）分开：
// 前端据两者决定按钮隐藏、禁用还是可用。
type TopicCapabilityVO struct {
	Enabled   bool         `json:"enabled"`
	Supported bool         `json:"supported"`
	Protocol  string       `json:"protocol"`
	Spec      *TopicSpecVO `json:"spec,omitempty"`
}

// TopicVO 设备上存在的一个条目（ROS 2 的 topic）。
type TopicVO struct {
	// Name 条目名，如 /joint_states。
	Name string `json:"name"`
	// Type 消息类型；部分设备/rosapi 版本不返回类型时为空，前端只写 name。
	Type string `json:"type,omitempty"`
}

// TopicListVO 一次条目列表查询的结果。
type TopicListVO struct {
	// Protocol 本次查询用的协议名，供前端回显与排查。
	Protocol string `json:"protocol"`
	// Topics 设备当前存在的条目列表，始终是数组（空结果序列化为 []）。
	Topics []TopicVO `json:"topics"`
	// ElapsedMs 查询耗时（毫秒）。
	ElapsedMs int `json:"elapsedMs,omitempty"`
}
