// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package collector

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Ellisata/iot-gateway-sdk/driver"

	"iot-gateway/model/po"
)

// fakeStreamDriver 连接由 pump 懒建立，事件 channel 交给测试注入。
type fakeStreamDriver struct {
	connected atomic.Bool
	connects  atomic.Int32
	reads     atomic.Int32
	opened    chan chan driver.StreamEvent
	streamErr error
}

func newFakeStreamDriver() *fakeStreamDriver {
	return &fakeStreamDriver{opened: make(chan chan driver.StreamEvent, 1)}
}

func (d *fakeStreamDriver) Connect(string) error {
	d.connects.Add(1)
	d.connected.Store(true)
	return nil
}
func (d *fakeStreamDriver) Ping(string) error { return nil }
func (d *fakeStreamDriver) Read(addrs []driver.DeviceAddress) ([]driver.ReadResult, error) {
	d.reads.Add(1)
	out := make([]driver.ReadResult, len(addrs))
	for i, a := range addrs {
		out[i] = driver.ReadResult{DeviceAddressID: a.ID, Value: "poll", DataType: a.DataType, Kind: driver.KindInt, Quality: driver.QualityGood}
	}
	return out, nil
}
func (d *fakeStreamDriver) IsConnected() bool { return d.connected.Load() }
func (d *fakeStreamDriver) Close() error      { d.connected.Store(false); return nil }

func (d *fakeStreamDriver) Stream(ctx context.Context, addrs []driver.DeviceAddress) (<-chan driver.StreamEvent, error) {
	if d.streamErr != nil {
		return nil, d.streamErr
	}
	out := make(chan driver.StreamEvent, 8)
	initial := make([]driver.ReadResult, len(addrs))
	for i, a := range addrs {
		initial[i] = driver.ReadResult{
			DeviceAddressID: a.ID,
			Value:           "initial",
			DataType:        a.DataType,
			Kind:            driver.KindInt,
			Quality:         driver.QualityGood,
			TimestampMS:     1_700_000_000_123,
		}
	}
	out <- driver.StreamEvent{Results: initial}
	d.opened <- out
	go func() {
		<-ctx.Done()
		close(out)
	}()
	return out, nil
}

type streamCaptureSink struct {
	ch chan []CollectedRecord
}

func (s *streamCaptureSink) PushRecords(recs []CollectedRecord) {
	cp := append([]CollectedRecord(nil), recs...)
	select {
	case s.ch <- cp:
	default:
	}
}

func newStreamTask(t *testing.T, drv driver.Driver, addrs []po.DeviceAddress) *gatewayTask {
	t.Helper()
	byID := make(map[string]po.DeviceAddress, len(addrs))
	for _, a := range addrs {
		byID[a.ID] = a
	}
	ctx, cancel := context.WithCancel(context.Background())
	task := &gatewayTask{
		devices:       []po.Device{{ID: "dev", Name: "robot", ProtocolJSON: "{}"}},
		drivers:       map[string]driver.Driver{"dev": drv},
		allAddrs:      map[string][]po.DeviceAddress{"dev": addrs},
		addrByID:      map[string]map[string]po.DeviceAddress{"dev": byID},
		lastSuccessAt: make(map[string]time.Time),
		streaming:     make(map[string]bool),
		streamErrLog:  make(map[string]string),
		streamCtx:     ctx,
		streamCancel:  cancel,
		quit:          make(chan struct{}),
	}
	t.Cleanup(cancel)
	return task
}

// TestStreamPumpPushesAndSkipsPoll 验证：流事件走同一条 toRecords/sink 管线，
// 流健康时周期轮询被跳过，ctx 取消后状态复位（轮询可恢复）。
func TestStreamPumpPushesAndSkipsPoll(t *testing.T) {
	drv := newFakeStreamDriver()
	addrs := []po.DeviceAddress{{ID: "a1", Name: "/joint_states#position[0]", DataType: "int16"}}
	task := newStreamTask(t, drv, addrs)
	sink := &streamCaptureSink{ch: make(chan []CollectedRecord, 8)}
	task.sink = sink

	task.wg.Add(1)
	go task.streamDevice("dev", drv, addrs)

	// 初始快照。
	select {
	case recs := <-sink.ch:
		if len(recs) != 1 || recs[0].Value != "initial" {
			t.Fatalf("初始记录 = %+v", recs)
		}
		if recs[0].CollectedAt == "" {
			t.Error("源端时间应写入 CollectedAt")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("未收到初始快照")
	}

	var out chan driver.StreamEvent
	select {
	case out = <-drv.opened:
	case <-time.After(2 * time.Second):
		t.Fatal("Stream 未返回 channel")
	}
	waitStreaming(t, task, "dev", true)

	// 流活跃时不得提交轮询任务（pool 为 nil：一旦提交会 panic）。
	g := &frequencyGroup{
		task:     task,
		interval: time.Second,
		addrGroups: map[string][]po.DeviceAddress{
			"dev": addrs,
		},
		inflight: make(map[string]bool),
		quit:     make(chan struct{}),
		done:     make(chan struct{}),
	}
	g.tryScheduleDevice("dev", addrs)
	if g.inflight["dev"] {
		t.Fatal("流活跃时不应调度轮询")
	}

	out <- driver.StreamEvent{Results: []driver.ReadResult{{
		DeviceAddressID: "a1",
		Value:           "changed",
		DataType:        "int16",
		Kind:            driver.KindInt,
		Quality:         driver.QualityGood,
		TimestampMS:     1_700_000_001_000,
	}}}
	select {
	case recs := <-sink.ch:
		if len(recs) != 1 || recs[0].Value != "changed" {
			t.Fatalf("增量记录 = %+v", recs)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("未收到增量事件")
	}

	task.streamCancel()
	task.wg.Wait()
	waitStreaming(t, task, "dev", false)
	if got := drv.reads.Load(); got != 0 {
		t.Errorf("流活跃期间不应调用 Read，实际 %d 次", got)
	}
}

func waitStreaming(t *testing.T, task *gatewayTask, deviceID string, want bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if task.isStreaming(deviceID) == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("等待 streaming=%v 超时", want)
}
