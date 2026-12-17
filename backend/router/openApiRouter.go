// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package router

import (
	"github.com/gin-gonic/gin"

	"iot-gateway/controller"
	"iot-gateway/middleware"
	"iot-gateway/service"
)

// OpenApiRoutes 开放接口路由：仅做 X-Api-Key 密钥鉴权（不走 JWT），
// 供外部系统调用。该分组即对外白名单——默认关闭，只有显式挂载到
// 此分组下的接口才对外开放；新接口在此追加。
//
// 除 /control/write（控制下发）、/thingModel/*（物模型配置写入 / 删除）、
// /plugin/importPlugin（上传可执行插件，等价远程代码执行）与 /deviceScan/*
// （局域网探测）外，其余接口均为只读查询。这些写/探测入口的共同前提是：
// 密钥持有者本就是受信管理者。
func OpenApiRoutes(r gin.IRouter, oass *service.OpenApiSecretService,
	oac *controller.OpenApiController, dsc *controller.DeviceScanController,
	rtc *controller.RobotTaskController, fc *controller.FlowController) {
	openApi := r.Group("/openApi", middleware.OpenApiAuthMiddleware(oass))
	{
		// 对外只读查询
		openApi.GET("/device/page", oac.PageDevices)
		openApi.POST("/device/names", oac.ListDeviceNames)
		openApi.POST("/deviceAddress/labels", oac.ListAddressLabels)
		openApi.GET("/deviceAddress/page", oac.PageDeviceAddresses)
		// 连通性测试：用调用方传来的协议 + 未保存的连接配置真实连一次设备。
		// 不改网关配置、不写设备状态，但会触达现场设备；供管理平台新建设备对象时校验。
		openApi.POST("/device/testConnection", oac.TestDeviceConnection)
		// 实时快照：设备当前在线/采集状态与逐点最新值（管理平台设备实时监控）。
		// 只读，值来自采集引擎内存快照，不读时序库、不触达现场设备。
		openApi.GET("/realtime/snapshot", oac.RealtimeSnapshot)
		// 全量同步：游标分批返回「设备 + 其全部点位」（见 docs/openApi.md 4.5）
		openApi.GET("/device/sync", oac.SyncDevicePoints)
		// 全量同步：游标分批返回「订阅设备 + 其全部点位」，数据源是订阅报文
		// 维护的元信息索引（见 docs/openApi.md 4.12）
		openApi.GET("/subscription/devicePoint/sync", oac.SyncSubscriptionDevicePoints)
		// 可靠性分析：报警口径的设备可用率排行 / 点位异常 top-N，供外部跨网关汇总
		// （见 docs/openApi.md 4.6 / 4.7）
		openApi.GET("/alarm/deviceReliability", oac.DeviceReliability)
		openApi.GET("/alarm/pointAbnormal", oac.PointAbnormal)
		// 报警明细：历史分页 / 当前活跃 / 越限记录。与 4.6/4.7 的聚合报表互补 ——
		// 那两条回答"谁最差"，这三条回答"具体是哪几条报警"（见 docs/openApi.md 4.9-4.11）。
		openApi.GET("/alarm/pageAlarm", oac.PageAlarm)
		openApi.GET("/alarm/listActive", oac.ListActiveAlarm)
		openApi.GET("/alarm/pageThresholdRecord", oac.PageThresholdRecord)

		// 控制下发（**唯一会改变现场设备状态的对外接口**）。
		// 仍需 control.enabled + 协议 Writable + 点位 W 权限三层同时满足。
		openApi.GET("/control/capability", oac.ControlCapability)
		openApi.POST("/control/write", oac.WriteControl)

		// 机器人任务编排：任务定义（可复用配置）与执行记录分离。
		// 执行任务会经控制服务向机器人下发命令点位/动作，风险等级与控制下发相同；
		// 定义读写与执行查询/事件不直接触达设备。
		openApi.POST("/robotTaskDef/create", rtc.CreateDef)
		openApi.POST("/robotTaskDef/update", rtc.UpdateDef)
		openApi.POST("/robotTaskDef/delete", rtc.DeleteDef)
		openApi.GET("/robotTaskDef/page", rtc.PageDef)
		openApi.GET("/robotTaskDef/get", rtc.GetDef)

		openApi.POST("/robotTaskRun/execute", rtc.Execute)
		openApi.POST("/robotTaskRun/reExecute", rtc.ReExecute)
		openApi.GET("/robotTaskRun/page", rtc.PageRun)
		openApi.GET("/robotTaskRun/get", rtc.GetRun)
		openApi.GET("/robotTaskRun/events", rtc.Events)
		openApi.POST("/robotTaskRun/cancel", rtc.Cancel)

		// 流程编排（任务调度引擎）：流程定义（可复用配置）与执行记录分离。
		// 执行流程会写点位/下发机器人任务，风险等级与控制下发相同；定义读写与
		// 执行查询/事件不直接触达设备。
		openApi.POST("/flowDef/create", fc.CreateDef)
		openApi.POST("/flowDef/update", fc.UpdateDef)
		openApi.POST("/flowDef/delete", fc.DeleteDef)
		openApi.GET("/flowDef/page", fc.PageDef)
		openApi.GET("/flowDef/get", fc.GetDef)

		openApi.POST("/flowRun/execute", fc.Execute)
		openApi.GET("/flowRun/page", fc.PageRun)
		openApi.GET("/flowRun/get", fc.GetRun)
		openApi.GET("/flowRun/events", fc.Events)
		openApi.POST("/flowRun/cancel", fc.Cancel)

		// 流程定时调度（cron）：到点以 source=cron 创建一次流程执行。
		openApi.POST("/flowSchedule/create", fc.CreateSchedule)
		openApi.POST("/flowSchedule/update", fc.UpdateSchedule)
		openApi.POST("/flowSchedule/delete", fc.DeleteSchedule)
		openApi.GET("/flowSchedule/page", fc.PageSchedule)
		openApi.GET("/flowSchedule/get", fc.GetSchedule)

		openApi.POST("/flowAlarmTrigger/create", fc.CreateAlarmTrigger)
		openApi.POST("/flowAlarmTrigger/update", fc.UpdateAlarmTrigger)
		openApi.POST("/flowAlarmTrigger/delete", fc.DeleteAlarmTrigger)
		openApi.GET("/flowAlarmTrigger/page", fc.PageAlarmTrigger)
		openApi.GET("/flowAlarmTrigger/get", fc.GetAlarmTrigger)

		// ==================== 配置同步（管理平台统一配置管理） ====================
		// 读接口返回的 payload 就是管理平台应保存的期望态，密钥字段已脱敏；
		// contentHash 由网关按 sha256-canonical-json-v1 计算，供漂移比较。
		openApi.GET("/config/capabilities", oac.Capabilities)
		openApi.GET("/config/protocols", oac.ListProtocolsForConfig)
		openApi.GET("/thingModel/page", oac.PageThingModelsForConfig)
		openApi.GET("/deviceConfig/page", oac.PageDeviceConfigs)
		openApi.GET("/pushChannel/page", oac.PagePushChannelsForConfig)
		openApi.GET("/pushChannel/types", oac.ListPushChannelTypes)
		openApi.GET("/pushChannel/forms", oac.ListPushChannelForms)
		// 运行状态：推送引擎内存快照（管理平台按网关聚合监控）。只读，不触达下游；
		// 计数自引擎启动累计、重启清零，只列已启用且加载成功的通道。见 docs/openApi.md 4.22。
		openApi.GET("/pushChannel/status", oac.PushChannelStatus)
		// 最近报文：推送引擎内存环形缓冲（每通道最近 100 条、载荷 2 KiB 预览）。
		// 只读，不触达下游；通道未运行时 active=false。见 docs/openApi.md 4.23。
		openApi.GET("/pushChannel/recentMessages", oac.PushChannelRecentMessages)
		// 连通性测试：用调用方传来的类型 + 未保存的通道配置真实连接一次下游。
		// 不落库、不改网关配置，但会触达下游系统；供管理平台保存推送通道前校验。
		openApi.POST("/pushChannel/testConnectivity", oac.TestPushChannel)
		// 采集组列表：推送通道 config.groupIds 是网关本地主键，管理平台的
		// 「采集组订阅」下拉框要按 ID 取这份列表（deviceId 可选）。
		openApi.GET("/collectorGroup/list", oac.ListCollectorGroupsForConfig)
		// 出站映射预览：用固定样例批次试编码，不发送、不落库；供管理平台的
		// 可视化映射 / 脚本编辑器即时预览。
		openApi.POST("/pushChannel/previewMapping", oac.PreviewPushChannelMapping)
		openApi.GET("/alarmWebhook/page", oac.PageAlarmWebhooksForConfig)
		openApi.GET("/alarmWebhook/types", oac.ListAlarmWebhookTypes)
		openApi.GET("/alarmWebhook/forms", oac.ListAlarmWebhookForms)
		openApi.GET("/systemConfig/list", oac.ListSystemConfigForOpenApi)

		// 配置写入：只改网关配置，不触达现场设备；逐条部分成功。
		openApi.POST("/pushChannel/batchUpsert", oac.BatchUpsertPushChannels)
		openApi.POST("/pushChannel/batchDelete", oac.BatchDeletePushChannels)
		openApi.POST("/alarmWebhook/batchUpsert", oac.BatchUpsertAlarmWebhooks)
		openApi.POST("/alarmWebhook/batchDelete", oac.BatchDeleteAlarmWebhooks)
		openApi.POST("/systemConfig/batchUpdate", oac.BatchUpdateSystemConfig)
		openApi.POST("/systemConfig/batchReset", oac.BatchResetSystemConfig)
		openApi.POST("/deviceConfig/batchUpsert", oac.BatchUpsertDeviceConfigs)
		openApi.POST("/deviceConfig/batchDelete", oac.BatchDeleteDeviceConfigs)

		// 物模型配置写入：按 code / identifier upsert 物模型与属性。
		// 只改网关配置、不触达现场设备；每个模型一个事务，跨模型部分成功；
		// 请求中未出现的属性不删除（见 docs/openApi.md 4.13）。
		openApi.POST("/thingModel/batchUpsert", oac.BatchUpsertThingModels)

		// 物模型配置删除（见 docs/openApi.md 4.14 / 4.15）：按自然键批量删除
		// 模型（连带其属性）或单个属性；逐条独立，绑定保护与单条删除一致。
		openApi.POST("/thingModel/batchDelete", oac.BatchDeleteThingModels)
		openApi.POST("/thingModelProperty/batchDelete", oac.BatchDeleteThingModelProperties)

		// ==================== 设备扫描（管理平台设备对象主数据） ====================
		// 只提供"扫描"能力，不提供"扫描后直接建库"（createDevices/createAddresses）：
		// 管理平台的设备对象主数据模式是「扫描结果先落平台库，审核后走
		// /openApi/deviceConfig/batchUpsert 下发」。
		// discoverPoints 支持两种定位：已下发按 deviceCode 取网关侧配置；未下发按
		// protocolName + protocolJson 用平台主数据配置扫描（平台是设备配置的事实源）。
		// discoverPointsFromScan 用于设备还没建库时的扫描结果。
		openApi.GET("/deviceScan/capabilities", dsc.Capabilities)
		openApi.POST("/deviceScan/start", dsc.Start)
		openApi.GET("/deviceScan/status", dsc.Status)
		openApi.POST("/deviceScan/continue", dsc.Continue)
		openApi.POST("/deviceScan/cancel", dsc.Cancel)
		openApi.GET("/deviceScan/pointCapability", dsc.PointCapability)
		openApi.POST("/deviceScan/discoverPoints", dsc.DiscoverPointsForOpenApi)
		openApi.POST("/deviceScan/discoverPointsFromScan", dsc.DiscoverPointsFromScan)

		// ==================== 协议插件二进制下发（管理平台按平台选包） ====================
		// info 给出网关平台（os/arch）、命名规则、单文件/单批上限与扫描间隔；
		// status 给出已加载插件的 sha256 供对账；importPlugin 是 multipart 上传，
		// 写入后需等下一轮目录扫描才加载。见 docs/openApi.md 4.17。
		openApi.GET("/plugin/info", oac.PluginInfo)
		openApi.GET("/plugin/status", oac.PluginStatus)
		openApi.POST("/plugin/importPlugin", oac.PluginImport)
	}
}
