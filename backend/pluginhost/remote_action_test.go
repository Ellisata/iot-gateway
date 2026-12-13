// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package pluginhost

import (
	"sync"
	"testing"

	"github.com/Ellisata/iot-gateway-sdk/driver"
	"github.com/Ellisata/iot-gateway-sdk/driversdk"
)

// actionCtlDriver 在 ctlDriver 上补一个可编程的 Actioner。
type actionCtlDriver struct {
	*ctlDriver

	mu       sync.Mutex
	requests []driver.ActionRequest
	cancels  []driver.ActionRef
	statuses map[string]driver.ActionStatus
	handle   driver.ActionHandle
}

func (d *actionCtlDriver) SendAction(req driver.ActionRequest) (driver.ActionHandle, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.requests = append(d.requests, req)
	if d.handle.Name != "" {
		return d.handle, nil
	}
	return driver.ActionHandle{Name: req.Name, GoalID: "goal-" + req.Name, Accepted: true}, nil
}

func (d *actionCtlDriver) CancelAction(ref driver.ActionRef) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.cancels = append(d.cancels, ref)
	return nil
}

func (d *actionCtlDriver) ActionStatus(refs []driver.ActionRef) ([]driver.ActionStatus, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]driver.ActionStatus, len(refs))
	for i, ref := range refs {
		if st, ok := d.statuses[ref.GoalID]; ok {
			out[i] = st
		} else {
			out[i] = driver.ActionStatus{Name: ref.Name, GoalID: ref.GoalID, State: driver.ActionStateUnknown}
		}
	}
	return out, nil
}

func actionTestMeta() driversdk.Meta {
	m := testMeta()
	m.Protocols[0].Actions = true
	return m
}

func newTestActionRemote(t *testing.T, stub *actionCtlDriver) (*remoteActionDriver, *fakeProcess) {
	t.Helper()
	p := newFakeProcess(t)
	p.start(t, func() driver.Driver { return stub }, actionTestMeta())
	return &remoteActionDriver{remoteDriver: newRemoteDriver(p, testProtocol, false, DefaultTimeouts())}, p
}

func TestRemoteActionLifecycle(t *testing.T) {
	stub := &actionCtlDriver{
		ctlDriver: &ctlDriver{resultCount: -1},
		statuses: map[string]driver.ActionStatus{
			"goal-/pick": {
				Name: "/pick", GoalID: "goal-/pick",
				State: driver.ActionStateExecuting, FeedbackJSON: `{"ratio":0.25}`,
			},
		},
	}
	rd, _ := newTestActionRemote(t, stub)
	if err := rd.Connect(`{"host":"127.0.0.1"}`); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	handle, err := rd.SendAction(driver.ActionRequest{Name: "/pick", GoalJSON: `{"x":1}`})
	if err != nil {
		t.Fatalf("SendAction: %v", err)
	}
	if !handle.Accepted || handle.GoalID != "goal-/pick" {
		t.Fatalf("handle = %+v", handle)
	}

	statuses, err := rd.ActionStatus([]driver.ActionRef{{Name: "/pick", GoalID: "goal-/pick"}})
	if err != nil {
		t.Fatalf("ActionStatus: %v", err)
	}
	if len(statuses) != 1 || statuses[0].State != driver.ActionStateExecuting {
		t.Fatalf("statuses = %+v", statuses)
	}

	if err := rd.CancelAction(driver.ActionRef{Name: "/pick", GoalID: "goal-/pick"}); err != nil {
		t.Fatalf("CancelAction: %v", err)
	}

	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.requests) != 1 || stub.requests[0].GoalJSON != `{"x":1}` {
		t.Fatalf("驱动收到请求 = %+v", stub.requests)
	}
	if len(stub.cancels) != 1 || stub.cancels[0].GoalID != "goal-/pick" {
		t.Fatalf("驱动收到取消 = %+v", stub.cancels)
	}
}

// 设备明确拒绝时不是 error：调用方据此把任务判失败，而不是当成未知状态重试。
func TestRemoteActionRejectionIsKnown(t *testing.T) {
	stub := &actionCtlDriver{
		ctlDriver: &ctlDriver{resultCount: -1},
		handle: driver.ActionHandle{
			Name: "/pick", Accepted: false, Message: "same action is busy",
		},
	}
	rd, _ := newTestActionRemote(t, stub)
	if err := rd.Connect(`{}`); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	handle, err := rd.SendAction(driver.ActionRequest{Name: "/pick"})
	if err != nil {
		t.Fatalf("拒绝不应返回 error: %v", err)
	}
	if handle.Accepted || handle.Message == "" {
		t.Fatalf("handle = %+v", handle)
	}
}

// 未连接时动作调用必须返回 ErrNotConnected，而不是向插件发陈旧会话。
func TestRemoteActionRequiresSession(t *testing.T) {
	stub := &actionCtlDriver{ctlDriver: &ctlDriver{resultCount: -1}}
	rd, _ := newTestActionRemote(t, stub)

	if _, err := rd.SendAction(driver.ActionRequest{Name: "/pick"}); err == nil {
		t.Fatal("未连接时应报错")
	}
}
