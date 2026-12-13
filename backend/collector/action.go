// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package collector

import (
	"context"
	"errors"
	"fmt"

	"github.com/Ellisata/iot-gateway-sdk/driver"

	"iot-gateway/model/po"
)

// ErrActionUnsupported 协议/驱动没有声明动作（driver.Actioner）能力。
//
// 与 ErrWriteUnsupported 平行：它表示"这台设备不支持长任务"，不是链路故障，
// 调用方应把任务判失败而不是重试。
var ErrActionUnsupported = errors.New("collector: protocol does not support actions")

// actionerFor 取设备的活会话与 Actioner，并完成加锁。
//
// 锁序与 Write 完全一致：Engine.mu.RLock → task.mu（GetDriver）→ deviceLock。
// 持锁到动作调用结束，理由同 Write：Refresh/StopCollection 的写锁必须等这次
// 调用完成，否则会拆掉正在提交 goal 的连接。
//
// 返回的 release 必须在动作调用结束后调用（通常 defer）。
func (e *Engine) actionerFor(ctx context.Context, deviceID string) (driver.Actioner, *po.Device, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}

	e.mu.RLock()
	if e.task == nil || !e.running {
		e.mu.RUnlock()
		return nil, nil, nil, ErrNotRunning
	}
	task := e.task
	dev := task.findDevice(deviceID)
	if dev == nil {
		e.mu.RUnlock()
		return nil, nil, nil, fmt.Errorf("%w: %s", ErrDeviceNotActive, deviceID)
	}
	drv := task.GetDriver(deviceID)
	if drv == nil {
		e.mu.RUnlock()
		return nil, nil, nil, fmt.Errorf("%w: %s", ErrDeviceNotActive, deviceID)
	}
	actor, ok := drv.(driver.Actioner)
	if !ok {
		e.mu.RUnlock()
		return nil, nil, nil, fmt.Errorf("%w: %s", ErrActionUnsupported, task.protocols[deviceID])
	}
	if !drv.IsConnected() {
		proto := task.protocols[deviceID]
		e.mu.RUnlock()
		return nil, nil, nil, fmt.Errorf("%w: %s", ErrDeviceOffline, proto)
	}

	dm := task.deviceLock(deviceID)
	if err := dm.LockContext(ctx); err != nil {
		e.mu.RUnlock()
		return nil, nil, nil, fmt.Errorf("%w: %w", ErrDeviceBusy, err)
	}
	release := func() {
		dm.Unlock()
		e.mu.RUnlock()
	}
	if !drv.IsConnected() {
		release()
		return nil, nil, nil, fmt.Errorf("%w: %s", ErrDeviceOffline, dev.Name)
	}
	if err := ctx.Err(); err != nil {
		release()
		return nil, nil, nil, err
	}
	return actor, dev, release, nil
}

// SendAction 通过采集引擎持有的活会话提交一个动作。
//
// 只等待驱动的"接受/拒绝"；执行进度用 ActionStatus 查询。拒绝由
// driver.ActionHandle.Accepted=false 表达，不返回 error。
func (e *Engine) SendAction(ctx context.Context, deviceID string, req driver.ActionRequest) (driver.ActionHandle, error) {
	actor, _, release, err := e.actionerFor(ctx, deviceID)
	if err != nil {
		return driver.ActionHandle{Name: req.Name}, err
	}
	defer release()
	return actor.SendAction(req)
}

// CancelAction 取消指定 goal。幂等，失败不改变本地会话。
func (e *Engine) CancelAction(ctx context.Context, deviceID string, ref driver.ActionRef) error {
	actor, _, release, err := e.actionerFor(ctx, deviceID)
	if err != nil {
		return err
	}
	defer release()
	return actor.CancelAction(ref)
}

// ActionStatus 查询一批 goal 的当前状态，结果与 refs 等长同序。
func (e *Engine) ActionStatus(ctx context.Context, deviceID string, refs []driver.ActionRef) ([]driver.ActionStatus, error) {
	actor, _, release, err := e.actionerFor(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	defer release()
	return actor.ActionStatus(refs)
}
