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

// 长任务/动作的网关侧代理。
//
// 能力组合必须用不同的包装类型表达（与 Write/Stream 同一条理由）：给所有
// remoteDriver 都加 SendAction 会让 `drv.(driver.Actioner)` 永远成立，Meta 里
// Actions 的声明就形同虚设。
//
// 会话/世代校验与 Read/Write 完全相同：动作必须落在当前采集会话上；插件进程
// 重启后旧会话 id 在新进程里可能属于另一台设备，绝不能拿它去发 goal。

// remoteActionDriver 只声明了 Actions 的协议。
type remoteActionDriver struct {
	*remoteDriver
}

var _ driver.Actioner = (*remoteActionDriver)(nil)

func (d *remoteActionDriver) SendAction(req driver.ActionRequest) (driver.ActionHandle, error) {
	return d.remoteDriver.sendAction(req)
}

func (d *remoteActionDriver) CancelAction(ref driver.ActionRef) error {
	return d.remoteDriver.cancelAction(ref)
}

func (d *remoteActionDriver) ActionStatus(refs []driver.ActionRef) ([]driver.ActionStatus, error) {
	return d.remoteDriver.actionStatus(refs)
}

// remoteActionWritableDriver 同时具备写与动作能力。
type remoteActionWritableDriver struct {
	*remoteWritableDriver
}

var (
	_ driver.Writer   = (*remoteActionWritableDriver)(nil)
	_ driver.Actioner = (*remoteActionWritableDriver)(nil)
)

func (d *remoteActionWritableDriver) SendAction(req driver.ActionRequest) (driver.ActionHandle, error) {
	return d.remoteDriver.sendAction(req)
}

func (d *remoteActionWritableDriver) CancelAction(ref driver.ActionRef) error {
	return d.remoteDriver.cancelAction(ref)
}

func (d *remoteActionWritableDriver) ActionStatus(refs []driver.ActionRef) ([]driver.ActionStatus, error) {
	return d.remoteDriver.actionStatus(refs)
}

// remoteActionStreamerDriver 同时具备事件推送与动作能力。
type remoteActionStreamerDriver struct {
	*remoteStreamerDriver
}

var (
	_ driver.Streamer = (*remoteActionStreamerDriver)(nil)
	_ driver.Actioner = (*remoteActionStreamerDriver)(nil)
)

func (d *remoteActionStreamerDriver) Stream(ctx context.Context, addrs []driver.DeviceAddress) (<-chan driver.StreamEvent, error) {
	return d.remoteDriver.stream(ctx, addrs)
}

func (d *remoteActionStreamerDriver) SendAction(req driver.ActionRequest) (driver.ActionHandle, error) {
	return d.remoteDriver.sendAction(req)
}

func (d *remoteActionStreamerDriver) CancelAction(ref driver.ActionRef) error {
	return d.remoteDriver.cancelAction(ref)
}

func (d *remoteActionStreamerDriver) ActionStatus(refs []driver.ActionRef) ([]driver.ActionStatus, error) {
	return d.remoteDriver.actionStatus(refs)
}

// remoteActionWritableStreamerDriver 三种可选能力同时具备。
type remoteActionWritableStreamerDriver struct {
	*remoteWritableStreamerDriver
}

var (
	_ driver.Writer   = (*remoteActionWritableStreamerDriver)(nil)
	_ driver.Streamer = (*remoteActionWritableStreamerDriver)(nil)
	_ driver.Actioner = (*remoteActionWritableStreamerDriver)(nil)
)

func (d *remoteActionWritableStreamerDriver) Stream(ctx context.Context, addrs []driver.DeviceAddress) (<-chan driver.StreamEvent, error) {
	return d.remoteDriver.stream(ctx, addrs)
}

func (d *remoteActionWritableStreamerDriver) SendAction(req driver.ActionRequest) (driver.ActionHandle, error) {
	return d.remoteDriver.sendAction(req)
}

func (d *remoteActionWritableStreamerDriver) CancelAction(ref driver.ActionRef) error {
	return d.remoteDriver.cancelAction(ref)
}

func (d *remoteActionWritableStreamerDriver) ActionStatus(refs []driver.ActionRef) ([]driver.ActionStatus, error) {
	return d.remoteDriver.actionStatus(refs)
}

// actionClient 取当前会话与可用的客户端，并完成世代校验。
//
// 与 Write 的取法一致。返回 error 时调用方必须把动作视为"状态未知"：
// 会话可能属于已退役的插件进程，发过去会打到别的设备上。
func (d *remoteDriver) actionClient(ctx context.Context) (uint64, *client, error) {
	d.mu.Lock()
	sess := d.session
	d.mu.Unlock()

	if sess == 0 || d.stale() {
		d.connected.Store(false)
		return 0, nil, ErrNotConnected
	}

	cl, err := d.proc.acquire(ctx)
	if err != nil {
		d.connected.Store(false)
		return 0, nil, err
	}
	if cl.epoch.Load() != d.epochAt.Load() {
		d.connected.Store(false)
		return 0, nil, ErrNotConnected
	}
	return sess, cl, nil
}

// actionTimeout 动作 RPC 的时限。与写共用配置项；未配置时给保守默认值。
func (d *remoteDriver) actionTimeout() time.Duration {
	if d.to.Write > 0 {
		return d.to.Write
	}
	return 15 * time.Second
}

func (d *remoteDriver) sendAction(req driver.ActionRequest) (driver.ActionHandle, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d.actionTimeout())
	defer cancel()

	sess, cl, err := d.actionClient(ctx)
	if err != nil {
		return driver.ActionHandle{Name: req.Name}, err
	}

	var reply driversdk.ActionSendReply
	callErr := cl.call(ctx, pluginwire.MethodActionSend, driversdk.ActionSendParams{
		Session: sess,
		Request: req,
	}, &reply)
	d.observeActionCall(callErr, reply.Connected)
	if callErr != nil {
		return reply.Handle, callErr
	}
	return reply.Handle, nil
}

func (d *remoteDriver) cancelAction(ref driver.ActionRef) error {
	ctx, cancel := context.WithTimeout(context.Background(), d.actionTimeout())
	defer cancel()

	sess, cl, err := d.actionClient(ctx)
	if err != nil {
		return err
	}

	var reply driversdk.ActionCancelReply
	callErr := cl.call(ctx, pluginwire.MethodActionCancel, driversdk.ActionCancelParams{
		Session: sess,
		Ref:     ref,
	}, &reply)
	d.observeActionCall(callErr, reply.Connected)
	return callErr
}

func (d *remoteDriver) actionStatus(refs []driver.ActionRef) ([]driver.ActionStatus, error) {
	// 状态查询是热路径（任务引擎每 2 秒一轮）。等会话锁超过 5 秒就跳过这一轮，
	// 让调用方的轮询超时真正生效，而不是被写超时（15s）拖住。
	timeout := d.actionTimeout()
	if timeout > 5*time.Second {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	sess, cl, err := d.actionClient(ctx)
	if err != nil {
		return nil, err
	}

	var reply driversdk.ActionStatusReply
	callErr := cl.call(ctx, pluginwire.MethodActionStatus, driversdk.ActionStatusParams{
		Session: sess,
		Refs:    refs,
	}, &reply)
	d.observeActionCall(callErr, reply.Connected)
	if callErr != nil {
		return reply.Statuses, callErr
	}
	if len(reply.Statuses) != len(refs) {
		return nil, fmt.Errorf("pluginhost: %s returned %d action statuses for %d refs",
			d.protocol, len(reply.Statuses), len(refs))
	}
	return reply.Statuses, nil
}

// observeActionCall 与 Read/Write 相同的连接状态维护：
// 帧完好（成功或驱动报错）时以应答里的 connected 为权威；RPC 超时/进程下线
// 判为未连接，交由采集引擎的重连退避处理。
func (d *remoteDriver) observeActionCall(callErr error, connected bool) {
	var driverErr *pluginwire.RemoteError
	switch {
	case callErr == nil || errors.As(callErr, &driverErr):
		d.connected.Store(connected)
	default:
		d.connected.Store(false)
	}
}
