// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package pluginhost

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ellisata/iot-gateway-sdk/driver"
)

// TestStreamOpenTimeoutTracksReadTimeout open 在插件侧排在会话锁之后，最坏要
// 等一次 Read 的持锁时间。超时必须按 Read 推导，否则慢速串行链路上的 open
// 会必然超时（网关判失败 → 重连，而插件随后才把流建起来）；下限则保证短
// Read 配置下仍有进程调度余量。
func TestStreamOpenTimeoutTracksReadTimeout(t *testing.T) {
	to := DefaultTimeouts() // Read = 60s
	d := newRemoteDriver(nil, "X", false, to)
	if got, want := d.streamOpenTimeout(), to.Read+streamOpenGrace; got != want {
		t.Errorf("streamOpenTimeout = %v, want %v", got, want)
	}

	// 零值 Timeouts（或任何 Read < 下限-余量 的配置）必须落到下限，
	// 不能把 open 压到比一次进程调度还短。
	short := to
	short.Read = 0
	d = newRemoteDriver(nil, "X", false, short)
	if got := d.streamOpenTimeout(); got != streamOpenMinTimeout {
		t.Errorf("短 Read 时应落到下限 %v，实际 %v", streamOpenMinTimeout, got)
	}
}

// flakyStreamDriver 第一次 Stream 失败、之后成功，用来验证 open 失败路径
// 补发的 stream.close 不会破坏会话，且下一次 open 能正常建立。
type flakyStreamDriver struct {
	*ctlDriver

	mu        sync.Mutex
	failFirst bool
}

func (d *flakyStreamDriver) Stream(context.Context, []driver.DeviceAddress) (<-chan driver.StreamEvent, error) {
	d.mu.Lock()
	fail := d.failFirst
	d.failFirst = false
	d.mu.Unlock()
	if fail {
		return nil, errors.New("subscription failed")
	}
	return make(chan driver.StreamEvent, 4), nil
}

// TestStreamOpenFailureReapsAndRecovers open 失败必须如实上报，并在失败路径
// 补发一次幂等的 stream.close（插件侧可能已/稍后会建起流），随后按采集器的
// 方式重连后，open 仍能成功。
func TestStreamOpenFailureReapsAndRecovers(t *testing.T) {
	meta := testMeta()
	meta.Protocols[0].Streaming = true
	drv := &flakyStreamDriver{ctlDriver: &ctlDriver{resultCount: -1}, failFirst: true}

	p := newFakeProcess(t)
	p.start(t, func() driver.Driver { return drv }, meta)
	rd := newRemoteDriver(p, testProtocol, false, DefaultTimeouts())
	if err := rd.Connect("{}"); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer rd.Close()
	sd := &remoteStreamerDriver{remoteDriver: rd}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addrs := testAddrs()
	da := make([]driver.DeviceAddress, len(addrs))
	for i, a := range addrs {
		da[i] = driver.DeviceAddress{ID: a.ID, Name: a.Name, DataType: a.DataType}
	}

	if _, err := sd.Stream(ctx, da); err == nil || !strings.Contains(err.Error(), "subscription failed") {
		t.Fatalf("open 失败应原样上报驱动错误，实际 %v", err)
	}
	if rd.IsConnected() {
		t.Error("open 失败后应标记为未连接，交由采集器重连")
	}

	// 采集器的路径：重连后重试。
	if err := rd.Connect("{}"); err != nil {
		t.Fatalf("重连: %v", err)
	}
	ch, err := sd.Stream(ctx, da)
	if err != nil {
		t.Fatalf("失败路径补发的 stream.close 不应破坏会话，第二次 open 失败: %v", err)
	}
	cancel()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return // closed —— 契约满足
			}
		case <-deadline:
			t.Fatal("ctx 取消后 event channel 未关闭")
		}
	}
}

var _ driver.Streamer = (*flakyStreamDriver)(nil)

// TestPluginStreamPushesEvents 走真实子进程验证 stream 的整条链路：
// describe 声明 Streaming → remoteStreamerDriver 长轮询 → 插件侧 Stream →
// 事件穿过位置式二进制载荷回到网关。
func TestPluginStreamPushesEvents(t *testing.T) {
	path := installFixture(t)
	opts := fixtureOptions(t, path)
	opts.Env = append(opts.Env, envFixtureVariant+"=streaming")
	p := newPluginProcess(path, opts)
	p.start()
	t.Cleanup(p.stop)

	waitFor(t, 10*time.Second, "夹具进程就绪", p.isUp)
	meta := p.describeMeta()
	if len(meta.Protocols) != 1 || !meta.Protocols[0].Streaming {
		t.Fatalf("describe 未声明 Streaming: %+v", meta.Protocols)
	}

	base := newRemoteDriver(p, fixtureProtocol, false, DefaultTimeouts())
	if err := base.Connect(`{}`); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer base.Close()
	sd := &remoteStreamerDriver{remoteDriver: base}

	addrs := []driver.DeviceAddress{{ID: "a1", Name: "point1", DataType: "int16"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := sd.Stream(ctx, addrs)
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}

	select {
	case ev := <-ch:
		if len(ev.Results) != 1 || !strings.HasPrefix(ev.Results[0].Value, "fixture-stream-initial") {
			t.Fatalf("初始快照 = %+v", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("未收到初始快照")
	}

	select {
	case ev := <-ch:
		if len(ev.Results) != 1 || !strings.HasPrefix(ev.Results[0].Value, "fixture-stream-") {
			t.Fatalf("事件 = %+v", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("未收到增量事件")
	}

	// ctx 取消后 channel 必须关闭（采集器据此恢复轮询）。
	cancel()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("取消后事件 channel 未关闭")
		}
	}
}
