// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package enums

import (
	"context"
	"iot-gateway/i18n"
)

// BusinessEnum 业务枚举
type BusinessEnum struct {
	code    string
	message string
	msgKey  string
}

func NewBusinessEnum(code, message, msgKey string) *BusinessEnum {
	return &BusinessEnum{
		code:    code,
		message: message,
		msgKey:  msgKey,
	}
}

func (e *BusinessEnum) GetCode() string {
	return e.code
}

func (e *BusinessEnum) GetMessage() string {
	return e.message
}

func (e *BusinessEnum) GetMsgKey() string {
	return e.msgKey
}

func (e *BusinessEnum) GetMessageCtx(ctx context.Context) string {
	if e == nil || e.msgKey == "" {
		return e.message
	}
	return i18n.TCtx(ctx, e.msgKey)
}

// 业务错误码枚举
var (
	// 通用错误码
	SuccessEnum      = NewBusinessEnum("0", "成功", "")
	SystemErrorEnum  = NewBusinessEnum("-1", "系统错误", "err.system_error")
	ParamValidEnum   = NewBusinessEnum("10001", "参数校验错误", "err.param_valid")
	UnauthorizedEnum = NewBusinessEnum("10002", "未授权", "err.unauthorized")
	ForbiddenEnum    = NewBusinessEnum("10003", "禁止访问", "err.forbidden")
	NotFoundEnum     = NewBusinessEnum("10004", "资源不存在", "err.not_found")
	// AgentApiDisabledEnum /agentApi 分组的总开关（agentApi.enabled）关闭。
	// 归在通用错误码：它拦的是**整组**接口，不属于任何业务领域。
	AgentApiDisabledEnum = NewBusinessEnum("10005", "Agent API 未启用", "err.agent_api_disabled")

	// 用户相关错误码
	UserExistsEnum    = NewBusinessEnum("20001", "用户已存在", "err.user_exists")
	UserNotExistsEnum = NewBusinessEnum("20002", "用户不存在", "err.user_not_exists")
	PasswordErrEnum   = NewBusinessEnum("20003", "密码错误", "err.password_error")
	TokenExpiredErr   = NewBusinessEnum("20004", "令牌已过期", "err.token_expired")
	TokenInvalidErr   = NewBusinessEnum("20005", "无效的令牌", "err.token_invalid")
	TokenEmptyErr     = NewBusinessEnum("20006", "令牌为空", "err.token_empty")

	// 设备相关错误码
	DeviceExistsEnum    = NewBusinessEnum("40001", "设备名称已存在", "err.device_exists")
	DeviceNotExistsEnum = NewBusinessEnum("40002", "设备不存在", "err.device_not_found")
	DevicePingFailEnum  = NewBusinessEnum("40003", "设备连接测试失败", "err.device_ping_fail")
	// 设备编码是面向 MQTT 主题/外部引用的稳定标识：格式受约束、全局唯一、
	// 创建后不可修改（与物模型 code 同一套语义）。
	DeviceCodeInvalidEnum   = NewBusinessEnum("40004", "设备编码不合法（字母开头，仅字母数字下划线短横线）", "err.device_code_invalid")
	DeviceCodeExistsEnum    = NewBusinessEnum("40005", "设备编码已存在", "err.device_code_exists")
	DeviceCodeImmutableEnum = NewBusinessEnum("40006", "设备编码不可修改", "err.device_code_immutable")

	// 采集相关错误码
	CollectionStartFailEnum = NewBusinessEnum("30001", "开始采集失败", "collection.start.failed")
	CollectionStopFailEnum  = NewBusinessEnum("30002", "停止采集失败", "collection.stop.failed")

	// 协议相关错误码
	ProtocolExistsEnum    = NewBusinessEnum("50001", "协议名称已存在", "err.protocol_exists")
	ProtocolNotExistsEnum = NewBusinessEnum("50002", "协议不存在", "err.protocol_not_found")
	// ProtocolNameImmutableEnum 协议名是与插件驱动的唯一纽带
	// （iot_protocol.name == driver.Register 名），改名会让引用它的设备静默停采。
	ProtocolNameImmutableEnum = NewBusinessEnum("50003", "协议名称不可修改", "err.protocol_name_immutable")
	// 以下两条是「恢复插件默认表单」的两种失败原因，分开是为了让用户知道
	// 该去找什么：前者说明插件文件不在（或被移除过），后者说明插件本身没带表单。
	ProtocolPluginAbsentEnum  = NewBusinessEnum("50004", "该协议当前没有已加载的插件提供", "err.protocol_plugin_absent")
	ProtocolNoDefaultFormEnum = NewBusinessEnum("50005", "该插件未为该协议声明默认表单", "err.protocol_no_default_form")

	// 设备地址相关错误码
	DeviceAddressExistsEnum      = NewBusinessEnum("40011", "设备地址名称已存在", "err.device_address_exists")
	DeviceAddressNotExistsEnum   = NewBusinessEnum("40012", "设备地址不存在", "err.device_address_not_found")
	DeviceAddressDataTypeErrEnum = NewBusinessEnum("40013", "协议不支持该数据类型", "err.device_address_data_type")

	// 控制下发相关错误码。
	//
	// 归在设备域（4003x）：用户视角是"给这台设备的这个点写值"，
	// 不是"协议配置错了"。与设备扫描（4002x）相邻但不重叠。
	ControlDisabledEnum            = NewBusinessEnum("40031", "控制下发功能未启用", "err.control_disabled")
	ControlProtocolNotWritableEnum = NewBusinessEnum("40032", "该协议不支持控制下发", "err.control_protocol_not_writable")
	ControlAddressNotWritableEnum  = NewBusinessEnum("40033", "该点位没有写权限", "err.control_address_not_writable")
	ControlAddressNotFoundEnum     = NewBusinessEnum("40034", "点位不存在或不属于该设备", "err.control_address_not_found")
	ControlDeviceOfflineEnum       = NewBusinessEnum("40035", "设备当前不在采集或链路离线", "err.control_device_offline")
	ControlParamInvalidEnum        = NewBusinessEnum("40036", "控制下发参数不合法", "err.control_param_invalid")
	ControlWriteFailedEnum         = NewBusinessEnum("40037", "控制下发失败（链路错误，写入状态未知）", "err.control_write_failed")
	ControlRateLimitedEnum         = NewBusinessEnum("40038", "控制下发过于频繁，请稍后再试", "err.control_rate_limited")
	// 物模型属性是写入能力的硬上界：点位物理可写（rw_permission 含 W）不代表
	// 业务语义允许写（属性 access_mode 为 R）。两者都允许才是真的可写。
	ControlPropertyNotWritableEnum = NewBusinessEnum("40039", "该点位绑定的物模型属性为只读", "err.control_property_not_writable")
	// 长任务/动作能力（driver.Actioner）是协议级可选声明。
	ControlActionUnsupportedEnum = NewBusinessEnum("40040", "该协议不支持机器人动作", "err.control_action_unsupported")

	// 局域网设备扫描发现相关错误码。
	//
	// 归在设备域而不是协议域：「该协议不支持扫描」虽然是协议能力问题，但用户
	// 视角是"我想发现设备"，且同域的 4000x 已覆盖设备的增删查测。放 5xxxx
	// 会让人以为这是协议配置的问题，从而去协议页找原因。
	DeviceScanDisabledEnum     = NewBusinessEnum("40021", "局域网扫描功能未启用", "err.device_scan_disabled")
	DeviceScanBusyEnum         = NewBusinessEnum("40022", "已有扫描任务在运行，请等待它结束或先取消", "err.device_scan_busy")
	DeviceScanJobNotFoundEnum  = NewBusinessEnum("40023", "扫描任务不存在或已过期", "err.device_scan_job_not_found")
	DeviceScanUnsupportedEnum  = NewBusinessEnum("40024", "该协议不支持局域网扫描", "err.device_scan_unsupported")
	DeviceScanNoTargetsEnum    = NewBusinessEnum("40025", "没有可扫描的目标", "err.device_scan_no_targets")
	DeviceScanParamInvalidEnum = NewBusinessEnum("40026", "扫描参数不合法", "err.device_scan_param_invalid")

	// 点位范围扫描相关错误码。
	//
	// 只新增这一个，其余全部复用上面设备扫描那一组：点扫与设备扫描是同一个页面、
	// 同一个总开关（deviceScan.enabled）上的两个动作，用户视角里"扫描没成功"是
	// 一回事 —— 为它再分一套码会让前端的错误处理分裂成两份。
	//
	// 唯一必须分开的是"该协议不支持点位扫描"：它与 40024（不支持局域网扫描）
	// 的下一步动作完全不同（要去看该协议的 PointDiscovery 声明，而不是换插件），
	// 混用会让用户去错误的地方找原因。
	DevicePointScanUnsupportedEnum = NewBusinessEnum("40027", "该协议不支持点位扫描", "err.device_point_scan_unsupported")

	// 设备表单「从设备读取 topic 列表」相关错误码。
	//
	// 与点扫同理：只新增"该协议不支持读取 topic 列表"这一个，其余复用设备扫描
	// 那一组（开关关闭 40021、参数/动态失败 40026）—— 它与 40027/40024 的下一步
	// 动作不同（要去看该协议的 TopicList 声明），单独成码。
	DeviceTopicListUnsupportedEnum = NewBusinessEnum("40028", "该协议不支持读取 topic 列表", "err.device_topic_list_unsupported")

	// 采集组相关错误码（归属设备域，沿用 4004x 分段）
	CollectorGroupExistsEnum          = NewBusinessEnum("40041", "采集组名称已存在", "err.collector_group_exists")
	CollectorGroupNotExistsEnum       = NewBusinessEnum("40042", "采集组不存在", "err.collector_group_not_found")
	CollectorGroupInUseEnum           = NewBusinessEnum("40043", "采集组已被点位绑定，不能删除", "err.collector_group_in_use")
	CollectorGroupDeviceMismatchEnum  = NewBusinessEnum("40044", "采集组不属于该设备", "err.collector_group_device_mismatch")
	CollectorGroupNameInvalidEnum     = NewBusinessEnum("40045", "采集组名称不合法（不能为空、不能含 / + #，且不能为 legacy）", "err.collector_group_name_invalid")
	CollectorGroupIntervalInvalidEnum = NewBusinessEnum("40046", "采集组周期不合法（100-600000 毫秒）", "err.collector_group_interval_invalid")
	// 组编码是主题里的稳定段：设备内唯一、创建后不可修改，且同样不能占用 legacy。
	CollectorGroupCodeInvalidEnum   = NewBusinessEnum("40047", "采集组编码不合法（字母开头，仅字母数字下划线短横线，且不能为 legacy）", "err.collector_group_code_invalid")
	CollectorGroupCodeExistsEnum    = NewBusinessEnum("40048", "采集组编码已存在", "err.collector_group_code_exists")
	CollectorGroupCodeImmutableEnum = NewBusinessEnum("40049", "采集组编码不可修改", "err.collector_group_code_immutable")
	// 组被推送通道的 config_json.groupIds 订阅时同样拒绝删除：表间没有外键，
	// 删掉后通道配置里会留下一个永远匹配不到任何批次的组 ID。
	CollectorGroupInUseByChannelEnum = NewBusinessEnum("40050", "采集组已被推送通道订阅，不能删除", "err.collector_group_subscribed")

	// 事件触发采集规则错误码（同属采集/设备域，接在 40049 之后）
	TriggerRuleExistsEnum                   = NewBusinessEnum("40051", "触发规则名称已存在", "err.trigger_rule_exists")
	TriggerRuleNotExistsEnum                = NewBusinessEnum("40052", "触发规则不存在", "err.trigger_rule_not_found")
	TriggerRuleNameInvalidEnum              = NewBusinessEnum("40053", "触发规则名称不合法（不能为空，最长 64 字符）", "err.trigger_rule_name_invalid")
	TriggerRuleConditionInvalidEnum         = NewBusinessEnum("40054", "触发条件不合法", "err.trigger_rule_condition_invalid")
	TriggerRuleAddressNotFoundEnum          = NewBusinessEnum("40055", "触发规则引用的点位不存在或未启用", "err.trigger_rule_address_not_found")
	TriggerRuleActionDeviceMismatchEnum     = NewBusinessEnum("40056", "动作点位不属于动作设备", "err.trigger_rule_action_device_mismatch")
	TriggerRuleActionAddressNotReadableEnum = NewBusinessEnum("40057", "动作点位没有读权限", "err.trigger_rule_action_address_not_readable")
	TriggerRuleChannelNotExistsEnum         = NewBusinessEnum("40058", "目标推送通道不存在或未启用", "err.trigger_rule_channel_not_found")
	TriggerRuleDeviceNotExistsEnum          = NewBusinessEnum("40059", "触发规则引用的设备不存在或未启用", "err.trigger_rule_device_not_found")
	TriggerRuleCodeInvalidEnum              = NewBusinessEnum("40060", "触发规则编码不合法（字母开头，仅字母/数字/下划线/短横线，最长 64）", "err.trigger_rule_code_invalid")
	TriggerRuleCodeExistsEnum               = NewBusinessEnum("40061", "触发规则编码已存在", "err.trigger_rule_code_exists")
	TriggerRuleCodeImmutableEnum            = NewBusinessEnum("40062", "触发规则编码创建后不可修改", "err.trigger_rule_code_immutable")
	// 设备/点位被规则引用时拒绝删除：删掉之后规则会持续报
	// "condition address ... not found" 且再也不触发，先让用户解除引用。
	DeviceReferencedByTriggerRuleEnum        = NewBusinessEnum("40063", "设备已被事件触发规则引用，请先修改或删除相关规则", "err.device_referenced_by_trigger_rule")
	DeviceAddressReferencedByTriggerRuleEnum = NewBusinessEnum("40064", "点位已被事件触发规则引用，请先修改或删除相关规则", "err.device_address_referenced_by_trigger_rule")
	// 删设备会级联删掉名下采集组：若有组被推送通道订阅，同样先让用户解除引用。
	DeviceReferencedByPushChannelEnum = NewBusinessEnum("40065", "设备下的采集组已被推送通道订阅，请先修改或删除相关推送通道", "err.device_referenced_by_push_channel")

	// 机器人任务相关错误码（任务编排域，4300x 分段）
	RobotTaskNotExistsEnum         = NewBusinessEnum("43001", "机器人任务不存在", "err.robot_task_not_found")
	RobotTaskDeviceNotExistsEnum   = NewBusinessEnum("43002", "任务目标设备不存在或未启用", "err.robot_task_device_not_found")
	RobotTaskDeviceBusyEnum        = NewBusinessEnum("43003", "目标设备已有未完成的机器人任务", "err.robot_task_device_busy")
	RobotTaskAddressInvalidEnum    = NewBusinessEnum("43004", "任务引用的状态点位或下发点位不合法", "err.robot_task_address_invalid")
	RobotTaskInvalidEnum           = NewBusinessEnum("43005", "机器人任务参数不合法", "err.robot_task_invalid")
	RobotTaskCancelUnsupportedEnum = NewBusinessEnum("43006", "该任务未配置取消点位，无法取消执行中的任务", "err.robot_task_cancel_unsupported")
	RobotTaskNotActiveEnum         = NewBusinessEnum("43007", "任务不存在或已结束", "err.robot_task_not_active")
	RobotTaskActionUnsupportedEnum = NewBusinessEnum("43008", "目标设备协议不支持机器人动作", "err.robot_task_action_unsupported")
	RobotTaskNameExistsEnum        = NewBusinessEnum("43009", "任务名称已存在", "err.robot_task_name_exists")
	RobotTaskDefNotExistsEnum      = NewBusinessEnum("43010", "任务定义不存在", "err.robot_task_def_not_found")

	// 流程编排（任务调度引擎）相关错误码（4400x 分段）
	FlowDefNotExistsEnum           = NewBusinessEnum("44001", "流程定义不存在", "err.flow_def_not_found")
	FlowNameExistsEnum             = NewBusinessEnum("44002", "流程名称已存在", "err.flow_name_exists")
	FlowDefDisabledEnum            = NewBusinessEnum("44003", "流程未启用", "err.flow_def_disabled")
	FlowInvalidEnum                = NewBusinessEnum("44004", "流程参数或定义不合法", "err.flow_invalid")
	FlowStepInvalidEnum            = NewBusinessEnum("44005", "流程步骤配置不合法", "err.flow_step_invalid")
	FlowRunNotExistsEnum           = NewBusinessEnum("44006", "流程执行记录不存在", "err.flow_run_not_found")
	FlowRunNotActiveEnum           = NewBusinessEnum("44007", "流程执行不存在或已结束", "err.flow_run_not_active")
	FlowInUseByTriggerRuleEnum     = NewBusinessEnum("44008", "流程已被事件触发规则引用，请先修改或删除相关规则", "err.flow_referenced_by_trigger_rule")
	FlowInUseByScheduleEnum        = NewBusinessEnum("44009", "流程已被定时调度引用，请先修改或删除相关调度", "err.flow_referenced_by_schedule")
	FlowScheduleNotExistsEnum      = NewBusinessEnum("44010", "定时调度不存在", "err.flow_schedule_not_found")
	FlowScheduleNameExistsEnum     = NewBusinessEnum("44011", "定时调度名称已存在", "err.flow_schedule_name_exists")
	FlowScheduleInvalidEnum        = NewBusinessEnum("44012", "定时调度参数不合法", "err.flow_schedule_invalid")
	FlowInUseByAlarmTriggerEnum    = NewBusinessEnum("44013", "流程已被报警触发引用，请先修改或删除相关配置", "err.flow_referenced_by_alarm_trigger")
	FlowAlarmTriggerNotExistsEnum  = NewBusinessEnum("44014", "报警触发配置不存在", "err.flow_alarm_trigger_not_found")
	FlowAlarmTriggerNameExistsEnum = NewBusinessEnum("44015", "报警触发配置名称已存在", "err.flow_alarm_trigger_name_exists")
	FlowAlarmTriggerInvalidEnum    = NewBusinessEnum("44016", "报警触发配置不合法", "err.flow_alarm_trigger_invalid")
	FlowInUseBySubFlowEnum         = NewBusinessEnum("44017", "流程已被其他流程的子流程步骤引用，请先修改或删除相关流程", "err.flow_referenced_by_sub_flow")
	FlowVersionConflictEnum        = NewBusinessEnum("44018", "流程定义已被其他人修改，请刷新后重试", "err.flow_version_conflict")
	// 触发规则动作类型为 flow 时引用的流程不存在或未启用。
	TriggerRuleFlowNotExistsEnum = NewBusinessEnum("40066", "触发规则引用的流程不存在或未启用", "err.trigger_rule_flow_not_found")
	// 设备/点位被流程定义引用时拒绝删除（与事件触发规则引用保护同一口径）。
	DeviceReferencedByFlowEnum        = NewBusinessEnum("40067", "设备已被流程引用，请先修改或删除相关流程", "err.device_referenced_by_flow")
	DeviceAddressReferencedByFlowEnum = NewBusinessEnum("40068", "点位已被流程引用，请先修改或删除相关流程", "err.device_address_referenced_by_flow")
	// 机器人任务定义被流程的 robot_task 步骤引用时拒绝删除。
	RobotTaskInUseByFlowEnum = NewBusinessEnum("43011", "任务定义已被流程引用，请先修改或删除相关流程", "err.robot_task_in_use_by_flow")

	// 物模型相关错误码（归属设备域，沿用 4000x 分段）
	ThingModelExistsEnum            = NewBusinessEnum("41001", "物模型标识或名称已存在", "err.thing_model_exists")
	ThingModelNotExistsEnum         = NewBusinessEnum("41002", "物模型不存在", "err.thing_model_not_found")
	ThingModelPropertyExistsEnum    = NewBusinessEnum("41003", "属性标识符已存在", "err.thing_model_property_exists")
	ThingModelPropertyNotExistsEnum = NewBusinessEnum("41004", "物模型属性不存在", "err.thing_model_property_not_found")
	ThingModelInUseEnum             = NewBusinessEnum("41005", "物模型属性仍被点位绑定，不能删除", "err.thing_model_in_use")
	ThingModelPropertyInUseEnum     = NewBusinessEnum("41006", "属性已被点位绑定，不能删除", "err.thing_model_property_in_use")
	ThingModelCodeInvalidEnum       = NewBusinessEnum("41007", "物模型标识不合法（字母开头，仅字母数字下划线短横线）", "err.thing_model_code_invalid")
	ThingModelIdentifierInvalidEnum = NewBusinessEnum("41008", "属性标识符不合法（字母开头，仅字母数字下划线）", "err.thing_model_identifier_invalid")
	// 41009 不再下发（属性标识符改为可改名）；保留编码与文案，避免老客户端映射断档。
	ThingModelIdentifierImmutableEnum    = NewBusinessEnum("41009", "属性标识符不可修改（已废弃）", "err.thing_model_identifier_immutable")
	ThingModelCategoryInvalidEnum        = NewBusinessEnum("41010", "物模型分类不合法", "err.thing_model_category_invalid")
	ThingModelCodeImmutableEnum          = NewBusinessEnum("41011", "物模型标识不可修改", "err.thing_model_code_immutable")
	ThingModelDisabledEnum               = NewBusinessEnum("41012", "物模型已停用，不能绑定", "err.thing_model_disabled")
	ThingModelBindingLockedEnum          = NewBusinessEnum("41013", "设备点位已绑定属性，请先解除绑定再更换物模型", "err.thing_model_binding_locked")
	ThingModelBindingMismatchEnum        = NewBusinessEnum("41014", "设备未绑定该属性所属的物模型", "err.thing_model_binding_mismatch")
	ThingModelPropertyDisabledEnum       = NewBusinessEnum("41015", "属性已停用，不能绑定", "err.thing_model_property_disabled")
	ThingModelKindMismatchEnum           = NewBusinessEnum("41016", "点位数据类型与属性类型不一致", "err.thing_model_kind_mismatch")
	ThingModelAccessMismatchEnum         = NewBusinessEnum("41017", "点位读写权限不覆盖属性读写模式", "err.thing_model_access_mismatch")
	ThingModelPropertyBoundImmutableEnum = NewBusinessEnum("41018", "属性已被点位绑定，不能修改数据类型或读写模式", "err.thing_model_property_bound_immutable")
	ThingModelPointBoundElsewhereEnum    = NewBusinessEnum("41019", "点位已绑定其他属性，请先解除该绑定", "err.thing_model_point_bound_elsewhere")
	ThingModelBindingLimitEnum           = NewBusinessEnum("41020", "一次最多绑定 200 个对象", "err.thing_model_binding_limit")
	ThingModelDevicePointDupEnum         = NewBusinessEnum("41021", "同一设备对同一属性只能绑定一个点位", "err.thing_model_device_point_duplicate")
	ThingModelPropertySinglePointEnum    = NewBusinessEnum("41022", "一个属性只能绑定一个点位", "err.thing_model_property_single_point")

	// 配置同步相关错误码（开放接口 /openApi/config/*）
	CfgTypeUnsupportedEnum             = NewBusinessEnum("42001", "不支持的配置类型", "err.cfg_type_unsupported")
	CfgProtocolNotExistsEnum           = NewBusinessEnum("42002", "设备配置中的协议不存在", "err.cfg_protocol_not_exists")
	CfgThingModelNotExistsEnum         = NewBusinessEnum("42003", "设备配置中的物模型不存在或已停用", "err.cfg_thing_model_not_exists")
	CfgThingModelPointsMissingEnum     = NewBusinessEnum("42004", "设备已绑定属性的点位未随模型变更一并提交", "err.cfg_thing_model_points_missing")
	CfgProtocolChangePointsMissingEnum = NewBusinessEnum("42005", "协议变更需要提交该设备的全部点位", "err.cfg_protocol_change_points_missing")
	CfgCollectorGroupNotExistsEnum     = NewBusinessEnum("42006", "点位引用的采集组不存在", "err.cfg_collector_group_not_exists")
	CfgHashVersionUnsupportedEnum      = NewBusinessEnum("42007", "配置内容 hash 版本不支持", "err.cfg_hash_version_unsupported")
	CfgBatchLimitEnum                  = NewBusinessEnum("42008", "批量条目数超限", "err.cfg_batch_limit")
	CfgDeviceConfigInvalidEnum         = NewBusinessEnum("42009", "设备配置不合法", "err.cfg_device_config_invalid")

	// 数据推送通道相关错误码
	PushChannelExistsEnum      = NewBusinessEnum("60001", "数据推送通道名称已存在", "err.push_channel_exists")
	PushChannelNotExistsEnum   = NewBusinessEnum("60002", "数据推送通道不存在", "err.push_channel_not_found")
	PushChannelConnectFailEnum = NewBusinessEnum("60003", "数据推送通道连通性测试失败", "err.push_channel_connect_fail")

	// 数据推送通道表单相关错误码
	PushChannelFormExistsEnum    = NewBusinessEnum("60011", "数据推送通道表单名称已存在", "err.push_channel_form_exists")
	PushChannelFormNotExistsEnum = NewBusinessEnum("60012", "数据推送通道表单不存在", "err.push_channel_form_not_found")

	// MQTT 订阅相关错误码
	MqttSubscriptionExistsEnum      = NewBusinessEnum("60021", "MQTT 订阅名称已存在", "err.mqtt_subscription_exists")
	MqttSubscriptionNotExistsEnum   = NewBusinessEnum("60022", "MQTT 订阅不存在", "err.mqtt_subscription_not_found")
	MqttSubscriptionConnectFailEnum = NewBusinessEnum("60023", "MQTT 订阅连通性测试失败", "err.mqtt_subscription_connect_fail")

	// 订阅设备/点位索引（手工维护）错误码
	MqttSubscriptionDevicePointExistsEnum    = NewBusinessEnum("60024", "订阅设备点位已存在", "err.mqtt_subscription_device_point_exists")
	MqttSubscriptionDevicePointNotExistsEnum = NewBusinessEnum("60025", "订阅设备点位不存在", "err.mqtt_subscription_device_point_not_found")
	// 自动行由订阅报文推导，删掉也会被下一条报文重新收录 —— 拒绝是为了不让用户
	// 得到一个"删了又回来"的假象。
	MqttSubscriptionDevicePointAutoNotDeletableEnum = NewBusinessEnum("60026", "自动收录的订阅设备点位不可删除", "err.mqtt_subscription_device_point_auto_not_deletable")

	// 开放接口密钥相关错误码
	OpenApiSecretExistsEnum    = NewBusinessEnum("70001", "开放接口密钥名称已存在", "err.open_api_secret_exists")
	OpenApiSecretNotExistsEnum = NewBusinessEnum("70002", "开放接口密钥不存在", "err.open_api_secret_not_found")
	OpenApiSecretKeyEmptyEnum  = NewBusinessEnum("70003", "开放接口密钥为空", "err.open_api_secret_key_empty")
	OpenApiSecretInvalidEnum   = NewBusinessEnum("70004", "开放接口密钥无效", "err.open_api_secret_invalid")
	// 默认密钥（名 default）是启动播种的、随局域网广播发布的内置凭据，
	// 删除会让已发现本网关的管理平台集体失效，改名则让删除守卫失去判据。
	OpenApiSecretBuiltinEnum = NewBusinessEnum("70005", "默认密钥不允许删除或重命名", "err.open_api_secret_builtin")

	// 网关自身身份相关错误码
	GatewayNotExistsEnum = NewBusinessEnum("80001", "网关身份不存在", "err.gateway_not_exists")

	// 运行期配置开关相关错误码（system_config 覆盖值）
	SystemConfigUnknownKeyEnum   = NewBusinessEnum("80002", "配置项不支持动态修改", "err.system_config_unknown_key")
	SystemConfigInvalidValueEnum = NewBusinessEnum("80003", "配置值不合法", "err.system_config_invalid_value")
	SystemConfigApplyFailedEnum  = NewBusinessEnum("80004", "配置已回滚：应用失败", "err.system_config_apply_failed")
	SystemConfigPersistFailEnum  = NewBusinessEnum("80005", "配置保存失败", "err.system_config_persist_fail")
	SystemConfigClosedEnum       = NewBusinessEnum("80006", "网关正在停机，配置修改已关闭", "err.system_config_closed")

	// 协议插件上传/卸载相关错误码
	PluginDisabledEnum    = NewBusinessEnum("90001", "插件功能未启用，上传的插件不会被加载", "err.plugin_disabled")
	PluginNoFileEnum      = NewBusinessEnum("90002", "未接收到上传的插件文件", "err.plugin_no_file")
	PluginTooManyEnum     = NewBusinessEnum("90003", "单次上传的插件文件数量超限", "err.plugin_too_many")
	PluginDuplicateEnum   = NewBusinessEnum("90004", "同一批次中存在重名的插件文件", "err.plugin_duplicate")
	PluginDirInvalidEnum  = NewBusinessEnum("90005", "插件目录不可用", "err.plugin_dir_invalid")
	PluginInstallFailEnum = NewBusinessEnum("90006", "插件安装失败", "err.plugin_install_fail")
	// PluginChecksumMismatchEnum 上传内容与 X-Content-SHA256 声明不一致。
	PluginChecksumMismatchEnum = NewBusinessEnum("90007", "插件内容校验和不一致", "err.plugin_checksum_mismatch")
	PluginNotFoundEnum         = NewBusinessEnum("90008", "插件不存在或未加载", "err.plugin_not_found")
	PluginInUseEnum            = NewBusinessEnum("90009", "插件仍被设备使用，不能卸载", "err.plugin_in_use")
	PluginUninstallFailEnum    = NewBusinessEnum("90010", "插件卸载失败", "err.plugin_uninstall_fail")

	// 报警通知 Webhook 相关错误码（钉钉 / 企微 / 飞书 / 自定义）
	AlarmWebhookExistsEnum        = NewBusinessEnum("95001", "报警通知名称已存在", "err.alarm_webhook_exists")
	AlarmWebhookNotExistsEnum     = NewBusinessEnum("95002", "报警通知不存在", "err.alarm_webhook_not_found")
	AlarmWebhookConfigInvalidEnum = NewBusinessEnum("95003", "报警通知配置不合法", "err.alarm_webhook_config_invalid")
	AlarmWebhookTestSendFailEnum  = NewBusinessEnum("95004", "报警通知测试发送失败", "err.alarm_webhook_test_send_fail")
	AlarmWebhookFormExistsEnum    = NewBusinessEnum("95005", "报警通知表单名称已存在", "err.alarm_webhook_form_exists")
	AlarmWebhookFormNotExistsEnum = NewBusinessEnum("95006", "报警通知表单不存在", "err.alarm_webhook_form_not_found")
)
