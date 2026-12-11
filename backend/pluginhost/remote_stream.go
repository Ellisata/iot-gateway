// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package pluginhost

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Ellisata/iot-gateway-sdk/driver"
	"github.com/Ellisata/iot-gateway-sdk/driversdk"
	"github.com/Ellisata/iot-gateway-sdk/pluginwire"
)

// 事件推送的网关侧代理。
//
// 长轮询：网关反复发 stream.next，插件最多等 WaitMS 后回一个空批次。这样
// 事件推送仍然走"请求/应答"信封，不需要反向事件帧与额外的流控协议；插件侧
// 的 channel 有界，网关消费慢时由插件丢弃并计数，不会阻塞收包协程。
const (
	streamWaitMS = 500

	// streamOpenMinTimeout 建立流的超时下限。
	streamOpenMinTimeout = 5 * time.Second
	// streamOpenGrace 在 Read 超时之外留给进程调度与会话锁排队的余量。
	streamOpenGrace = 5 * time.Second

	// streamNextGrace 在 WaitMS 之外留给插件调度与帧编解码的余量。
	// 超过「WaitMS + grace」仍未应答才判为一次 RPC 超时。
	streamNextGrace = 5 * time.Second
)

var streamNextTimeout = time.Duration(streamWaitMS)*time.Millisecond + streamNextGrace

// streamOpenTimeout 建立一个流允许花的时间。
//
// open 在插件侧走**会话锁**（见 driversdk.handleStreamOpen 的 sessionCall），
// 因此它最坏要排在一条在途 Read 之后，而那个 Read 的持锁时间上限就是
// to.Read。固定 5s 会让慢速串行链路上的 open 必然超时：网关判失败并把
// connected 置 false 触发重连，而插件稍稍后仍会把流建起来（网关并不知道），
// 下一次 open 只会得到 "stream already open for this session"，于是反复
// 重连 —— 这正是要消除的那条错配。按 Read 超时推导即可让 open 合法地排队。
//
// 派生自 ctx 的调用方取消不受影响：Stop 取消 streamCtx 时 openCtx 立即结束，
// 采集停机不会被这条更长的超时拖住。
func (d *remoteDriver) streamOpenTimeout() time.Duration {
	if t := d.to.Read + streamOpenGrace; t > streamOpenMinTimeout {
		return t
	}
	return streamOpenMinTimeout
}

// remoteStreamerDriver 只给 describe 里声明了 Streaming 的协议使用。
type remoteStreamerDriver struct {
	*remoteDriver
}

var _ driver.Streamer = (*remoteStreamerDriver)(nil)

func (d *remoteStreamerDriver) Stream(ctx context.Context, addrs []driver.DeviceAddress) (<-chan driver.StreamEvent, error) {
	return d.remoteDriver.stream(ctx, addrs)
}

// remoteWritableStreamerDriver 同时具备写与推送两种可选能力。
//
// 不能用"给所有 remoteDriver 都加 Stream 方法"来实现组合：那样
// `drv.(driver.Streamer)` 永远成立，能力声明就形同虚设（与 Writable 同一
// 条理由，见 adapter_driver.go）。
type remoteWritableStreamerDriver struct {
	*remoteWritableDriver
}

var _ driver.Streamer = (*remoteWritableStreamerDriver)(nil)

func (d *remoteWritableStreamerDriver) Stream(ctx context.Context, addrs []driver.DeviceAddress) (<-chan driver.StreamEvent, error) {
	return d.remoteWritableDriver.remoteDriver.stream(ctx, addrs)
}

// stream 建立一条事件流并返回可消费的 channel。
//
// 返回 nil error 表示 open 已成功；之后的事件由后台长轮询 goroutine 投递。
// channel 关闭表示流结束（ctx 取消、链路断开或插件侧结束），采集器据此
// 恢复周期轮询。
func (d *remoteDriver) stream(ctx context.Context, addrs []driver.DeviceAddress) (<-chan driver.StreamEvent, error) {
	if !d.streaming.CompareAndSwap(false, true) {
		return nil, errors.New("pluginhost: stream already open for this driver")
	}
	fail := func(err error) (<-chan driver.StreamEvent, error) {
		d.streaming.Store(false)
		return nil, err
	}

	d.mu.Lock()
	sess := d.session
	d.mu.Unlock()
	if sess == 0 || d.stale() {
		d.connected.Store(false)
		return fail(ErrNotConnected)
	}

	openCtx, cancelOpen := context.WithTimeout(ctx, d.streamOpenTimeout())
	defer cancelOpen()

	cl, err := d.proc.acquire(openCtx)
	if err != nil {
		d.connected.Store(false)
		return fail(err)
	}
	epoch := cl.epoch.Load()
	if epoch != d.epochAt.Load() {
		d.connected.Store(false)
		return fail(ErrNotConnected)
	}

	wa := make([]driversdk.WireAddr, len(addrs))
	for i, a := range addrs {
		wa[i] = driversdk.WireAddr{
			ID:              a.ID,
			Name:            a.Name,
			DataType:        a.DataType,
			ByteOrderLayout: a.ByteOrderLayout,
		}
	}
	if err := cl.call(openCtx, pluginwire.MethodStreamOpen,
		driversdk.StreamOpenParams{Session: sess, Addrs: wa}, nil); err != nil {
		// open 失败时插件侧可能已经（或稍后会）把流建起来 —— 典型是 openCtx
		// 超时后插件才拿到会话锁。补发一次幂等的 stream.close 把孤儿流收掉。
		// 若迟到的 open 在本帧之后才登记，下一次 open 的失败路径或会话重连
		// 仍会最终清掉它（见 streamOpenTimeout）。用独立短超时，不能挂在已
		// 结束的 openCtx 上。
		closeCtx, cancelClose := context.WithTimeout(context.Background(), d.to.Close)
		_ = cl.call(closeCtx, pluginwire.MethodStreamClose, driversdk.SessionParams{Session: sess}, nil)
		cancelClose()
		d.connected.Store(false)
		return fail(fmt.Errorf("pluginhost: stream open %s: %w", d.protocol, err))
	}

	streamCtx, streamCancel := context.WithCancel(ctx)
	d.streamMu.Lock()
	d.streamCancel = streamCancel
	d.streamMu.Unlock()

	out := make(chan driver.StreamEvent, 64)
	go d.streamLoop(streamCtx, sess, epoch, out)
	return out, nil
}

// streamLoop 长轮询并把批次投进 out。
//
// 每一轮都重新 acquire 客户端并核对 epoch：插件进程可能在这条流的生命周期内
// 崩溃重启，旧会话 id 在新进程里可能属于另一台设备。
func (d *remoteDriver) streamLoop(ctx context.Context, sess, epoch uint64, out chan<- driver.StreamEvent) {
	defer close(out)
	defer d.streaming.Store(false)
	defer d.clearStreamCancel()
	defer d.closeStream(sess, epoch)

	for {
		if ctx.Err() != nil {
			return
		}
		callCtx, cancel := context.WithTimeout(ctx, streamNextTimeout)
		cl, err := d.proc.acquire(callCtx)
		if err != nil {
			cancel()
			d.connected.Store(false)
			return
		}
		if cl.epoch.Load() != epoch {
			cancel()
			d.connected.Store(false)
			return
		}

		var reply driversdk.StreamReply
		err = cl.call(callCtx, pluginwire.MethodStreamNext,
			driversdk.StreamNextParams{Session: sess, WaitMS: streamWaitMS}, &reply)
		cancel()
		if err != nil {
			// 包括 RPC 超时/进程下线/插件报错。流不能再视为健康，关闭 channel
			// 让采集器回落到周期轮询。
			d.connected.Store(false)
			return
		}
		if reply.Closed {
			d.connected.Store(false)
			return
		}
		if len(reply.Results) == 0 {
			continue
		}

		select {
		case out <- driver.StreamEvent{Results: reply.Results}:
		case <-ctx.Done():
			return
		}
	}
}

// stopStream 取消当前长轮询（如果有）。可重复调用。
func (d *remoteDriver) stopStream() {
	d.streamMu.Lock()
	cancel := d.streamCancel
	d.streamCancel = nil
	d.streamMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (d *remoteDriver) clearStreamCancel() {
	d.streamMu.Lock()
	d.streamCancel = nil
	d.streamMu.Unlock()
}

// closeStream 尽力通知插件结束流。用独立的短超时，不能挂在已取消的 ctx 上。
func (d *remoteDriver) closeStream(sess, epoch uint64) {
	if sess == 0 || !d.proc.isUp() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), d.to.Close)
	defer cancel()
	cl, err := d.proc.acquire(ctx)
	if err != nil {
		return
	}
	if cl.epoch.Load() != epoch {
		return
	}
	_ = cl.call(ctx, pluginwire.MethodStreamClose, driversdk.SessionParams{Session: sess}, nil)
}
