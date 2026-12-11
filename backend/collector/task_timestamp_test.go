// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package collector

import (
	"testing"
	"time"

	"github.com/Ellisata/iot-gateway-sdk/driver"

	"iot-gateway/model/po"
)

// TestToRecordsUsesDriverTimestamp 源端时间（driver.ReadResult.TimestampMS）
// 必须落到 CollectedRecord.CollectedAt，时序通道才会逐条用它而不是批次时间。
func TestToRecordsUsesDriverTimestamp(t *testing.T) {
	task := &gatewayTask{}
	dev := &po.Device{ID: "dev-1", Name: "robot"}
	addrs := []po.DeviceAddress{{ID: "a1", DeviceID: "dev-1", Name: "/joint_states#position[0]"}}
	ms := time.Date(2026, 12, 9, 10, 11, 12, 345*int(time.Millisecond), time.Local).UnixMilli()

	recs := task.toRecords(dev, addrs, []driver.ReadResult{{
		DeviceAddressID: "a1",
		Value:           "1.5",
		DataType:        "float64",
		Kind:            driver.KindFloat,
		Quality:         driver.QualityGood,
		TimestampMS:     ms,
	}})
	if len(recs) != 1 {
		t.Fatalf("records = %d, want 1", len(recs))
	}
	got, err := time.ParseInLocation(collectedAtLayout, recs[0].CollectedAt, time.Local)
	if err != nil {
		t.Fatalf("CollectedAt = %q 不是 %q 格式: %v", recs[0].CollectedAt, collectedAtLayout, err)
	}
	if got.UnixMilli() != ms {
		t.Fatalf("CollectedAt = %q (%d ms), want %d ms", recs[0].CollectedAt, got.UnixMilli(), ms)
	}
}

// TestToRecordsLeavesCollectedAtEmptyWithoutDriverTimestamp 0/负值必须留空，
// 让推送引擎继续按批次落地时间补齐（本地轮询驱动的既有行为）。
func TestToRecordsLeavesCollectedAtEmptyWithoutDriverTimestamp(t *testing.T) {
	task := &gatewayTask{}
	dev := &po.Device{ID: "dev-1", Name: "plc"}
	addrs := []po.DeviceAddress{{ID: "a1", DeviceID: "dev-1", Name: "40001"}}

	for _, ms := range []int64{0, -1} {
		recs := task.toRecords(dev, addrs, []driver.ReadResult{{
			DeviceAddressID: "a1",
			Value:           "1",
			DataType:        "int16",
			Kind:            driver.KindInt,
			Quality:         driver.QualityGood,
			TimestampMS:     ms,
		}})
		if len(recs) != 1 {
			t.Fatalf("TimestampMS=%d: records = %d, want 1", ms, len(recs))
		}
		if recs[0].CollectedAt != "" {
			t.Errorf("TimestampMS=%d: CollectedAt = %q, want empty", ms, recs[0].CollectedAt)
		}
	}
}
