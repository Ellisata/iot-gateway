// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import "github.com/google/wire"

// ServiceProviderSet 业务逻辑层依赖提供者集合
var ServiceProviderSet = wire.NewSet(
	NewUserService,
	NewDeviceService,
	NewDeviceAddressService,
	NewCollectorGroupService,
	NewTriggerRuleService,
	NewThingModelService,
	NewCollectionService,
	NewRealtimeService,
	NewProtocolService,
	NewPushChannelService,
	NewPushChannelFormService,
	NewMqttSubscriptionService,
	NewAlarmService,
	NewAlarmWebhookService,
	NewAlarmWebhookFormService,
	NewLogFileService,
	NewOpenApiSecretService,
	NewOpenApiService,
	NewOpenApiConfigService,
	NewOpenApiRealtimeService,
	NewGatewayService,
	NewPluginService,
	NewDeviceScanService,
	NewSystemConfigService,
	NewDashboardService,
	NewControlService,
	NewBackupService,
	NewRobotTaskService,
	NewFlowService,
	NewFlowScheduleService,
	NewFlowAlarmTriggerService,
)
