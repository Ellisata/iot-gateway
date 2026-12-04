// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package dto

import "encoding/json"

// ==================== 设备 DTO ====================

// CreateDeviceDTO 创建设备请求
type CreateDeviceDTO struct {
	// Code 设备编码：字母开头，仅字母/数字/下划线/短横线，最长 64，创建后不可修改。
	Code         string          `json:"code" binding:"required,max=64"`
	Name         string          `json:"name" binding:"required,min=1,max=100"`
	ProtocolID   string          `json:"protocolId" binding:"required"`
	ProtocolJSON json.RawMessage `json:"protocolJson" binding:"required"`
	Description  string          `json:"description"`
}

// UpdateDeviceDTO 更新设备请求
type UpdateDeviceDTO struct {
	ID string `json:"id"`
	// Code 只用于校验不可变性：传了且与库中不同会被拒绝；空串 = 不校验。
	Code         string          `json:"code"`
	Name         string          `json:"name"`
	ProtocolID   string          `json:"protocolId"`
	ProtocolJSON json.RawMessage `json:"protocolJson"`
	Description  string          `json:"description"`
	Status       *int            `json:"status"`
}

// TestDeviceConnectionDTO 测试设备连接请求
// 不同协议的 protocolJson 字段各不相同，故以原始 JSON 直接传递，不做固定结构解析
type TestDeviceConnectionDTO struct {
	ProtocolName string          `json:"protocolName" binding:"required"`
	ProtocolJSON json.RawMessage `json:"protocolJson" binding:"required"`
}

// BatchDeleteDeviceDTO 批量删除设备请求
//
// 没有 BatchDeleteDeviceAddressDTO 那样的 deviceId 范围字段：设备地址挂在某台
// 设备下，所以那条约束是在防「拿 A 设备的 id 去删 B 设备的点位」；设备之间没有
// 从属关系，可删集合就是全部设备，勾选什么删什么。
//
// 上限 200 与设备地址批量删除取同一个数：再多的勾选本来也不是正常操作，
// 挡住的是误传超大列表把一次请求变成一条巨长的 IN。
type BatchDeleteDeviceDTO struct {
	IDs []string `json:"ids" binding:"required,min=1,max=200"`
}

// ==================== 设备地址 DTO ====================

// DeviceAddressThresholdDTO 点位报警条件配置。
//
// 为什么是嵌套对象而不是平铺字段：更新需要三态 —— 未传（不动配置）、传了就整份覆盖、
// 传空算子（等于关掉条件）。平铺字段下「未传」与「传空」都解码成零值，一次不带条件的
// 部分更新就会静默清掉运维刚配的条件。嵌套对象让"整块省不省略"成为一个明确的信号。
type DeviceAddressThresholdDTO struct {
	Enabled *int     `json:"enabled"` // 1 启用 0 关闭；省略 = 0
	Op      *string  `json:"op"`      // 比较符 range|gt|ge|lt|le|eq|ne|in；可用集合按数据类型取
	Values  []string `json:"values"`  // 操作数：range 为 [min,max]；单比较为 1 个；in 为集合
}

// CreateDeviceAddressDTO 创建设备地址请求
// commonDataType 为通用数据类型名，data_type 由服务端结合协议映射得出。
// dataType 字段保留用于兼容旧请求（未传 commonDataType 时视为通用类型名）。
type CreateDeviceAddressDTO struct {
	DeviceID       string `json:"deviceId" binding:"required"`
	Name           string `json:"name" binding:"required,min=1,max=100"`
	Label          string `json:"label" binding:"required,min=1,max=100"` // 地址 name 的中文说明（如温度、电流）
	CommonDataType string `json:"commonDataType"`
	DataType       string `json:"dataType"` // 兼容旧请求，服务端映射后覆盖
	// ByteOrderLayout 点位级字节/字排列布局：空串 = 跟随设备配置；非空须是
	// 当前数据类型宽度对应的布局名（16 位 ABCD/BADC，32 位 ABCD/CDAB/BADC/DCBA，
	// 64 位 ABCDEFGH/CDABGHEF/BADCFEHG/HGFEDCBA/GHEFCDAB/DCBAHGFE；Modbus 字符串
	// 只有 ABCD/BADC）。另外只有实现了该能力的协议（Modbus、欧姆龙 FINS）接受
	// 非空值，FINS 字符串/bool/8 位类型/位地址只能跟随设备。
	ByteOrderLayout string `json:"byteOrderLayout"`
	RwPermission    string `json:"rwPermission" binding:"required,oneof=R W RW"`
	ScanFrequency   int    `json:"scanFrequency"`
	// PropertyID 绑定的物模型属性 id，空串 = 未绑定。
	// 绑定时校验：属性存在且启用、kind 一致、读写权限覆盖；属性可来自任意模型。
	PropertyID string `json:"propertyId"`
	// GroupID 绑定的采集组 id，空串 = 不分组（按 scanFrequency 采集）。
	// 绑定时校验组属于同一设备；绑定后采集周期由组决定，scanFrequency 不生效。
	GroupID     string                     `json:"groupId"`
	Description string                     `json:"description"`
	Threshold   *DeviceAddressThresholdDTO `json:"threshold"`
	// Transform 工程量变换流水线（仅 scale/round/trim/default，见 mappingdsl/normalization.go）。
	// 原始 JSON 交给服务层解析校验；空/省略 = 不配置。
	Transform json.RawMessage `json:"transform"`
}

// UpdateDeviceAddressDTO 更新设备地址请求
//
// Threshold 整个对象**可以省略**：不传 = 完全不动阈值配置（部分更新安全）；
// 传了就整份覆盖。见 DeviceAddressThresholdDTO 的说明。
type UpdateDeviceAddressDTO struct {
	ID             string `json:"id" binding:"required"`
	Name           string `json:"name"`
	Label          string `json:"label" binding:"required,min=1,max=100"` // 地址 name 的中文说明（如温度、电流）
	CommonDataType string `json:"commonDataType"`
	DataType       string `json:"dataType"` // 兼容旧请求，服务端映射后覆盖
	// ByteOrderLayout 三态：省略 = 不动；空串 = 清空覆写（回到跟随设备）；
	// 非空 = 覆写。表单始终整份提交，故正常路径不会落到"省略"分支。
	ByteOrderLayout *string `json:"byteOrderLayout"`
	// RwPermission 与创建接口同枚举：空串 = 不改，显式值必须是 R / W / RW。
	RwPermission  string `json:"rwPermission" binding:"omitempty,oneof=R W RW"`
	ScanFrequency int    `json:"scanFrequency"`
	// PropertyID 三态：省略 = 不改；空串 = 解除绑定；非空 = 绑定到该属性。
	PropertyID *string `json:"propertyId"`
	// GroupID 三态：省略 = 不改；空串 = 解绑（回到 scanFrequency）；非空 = 绑到该组。
	GroupID     *string                    `json:"groupId"`
	Description string                     `json:"description"`
	Status      *int                       `json:"status"`
	Threshold   *DeviceAddressThresholdDTO `json:"threshold"`
	// Transform 三态：省略/null = 不动；[] = 清空；数组 = 整份替换。
	Transform *json.RawMessage `json:"transform"`
}

// BatchDeleteDeviceAddressDTO 批量删除设备地址请求
//
// deviceId 是删除范围的前置约束：这些 id 必须属于这台设备才会被删。
// 不带它的话，一个手工构造的请求可以用当前页看到的 id 去删另一台设备的点位 ——
// 而删点位是静默生效的（采集任务下一轮热加载就少了一个点），事后很难发现。
type BatchDeleteDeviceAddressDTO struct {
	DeviceID string   `json:"deviceId" binding:"required"`
	IDs      []string `json:"ids" binding:"required,min=1,max=200"`
}

// ==================== 通用分页 DTO ====================

// PageDeviceDTO 设备分页查询（关键词模糊检索）
type PageDeviceDTO struct {
	Page int    `form:"page" binding:"required,min=1"`
	Size int    `form:"size" binding:"required,min=1,max=100"`
	Name string `form:"name"` // 匹配设备名称、编码或扫描身份签名 scan_identity（模糊查询）
}

// PageDeviceAddressDTO 设备地址分页查询（按设备ID + 名称模糊检索）
type PageDeviceAddressDTO struct {
	Page     int    `form:"page" binding:"required,min=1"`
	Size     int    `form:"size" binding:"required,min=1,max=100"`
	DeviceID string `form:"deviceId" binding:"required"` // 所属设备ID
	Name     string `form:"name"`                        // 地址名称（模糊查询）
}
