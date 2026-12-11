// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package collector

import (
	"time"

	"github.com/Ellisata/iot-gateway/tsdb/model"
)

// CollectedRecord 采集记录。
//
// 类型定义在时序入库组件的 model 包中：采集、推送与时序入库共用同一份
// 中性记录模型，跨包传递零转换。字段语义见 model.Record。
type CollectedRecord = model.Record

// RecordTrigger 事件触发元数据。
type RecordTrigger = model.RecordTrigger

// collectedAtLayout 与时序通道、MQTT 订阅映射使用的毫秒精度本地时间格式一致。
const collectedAtLayout = "2006-01-02 15:04:05.000"

// collectedAtFromMillis 把驱动上报的源端 Unix 毫秒时间转成记录格式。
//
// 0（或非法负值）返回空串：时序通道会回落到批次落地时间，与旧驱动行为一致。
// 本地轮询驱动通常不填 TimestampMS；订阅类驱动（如 ROS 2 header.stamp）填。
func collectedAtFromMillis(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).Format(collectedAtLayout)
}
