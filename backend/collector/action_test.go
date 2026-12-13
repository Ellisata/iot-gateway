// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package collector

import (
	"context"
	"errors"
	"testing"

	"github.com/Ellisata/iot-gateway-sdk/driver"
)

type mockActionDriver struct {
	*mockDriver
	sends   []driver.ActionRequest
	cancels []driver.ActionRef
}

func (d *mockActionDriver) SendAction(req driver.ActionRequest) (driver.ActionHandle, error) {
	d.sends = append(d.sends, req)
	return driver.ActionHandle{Name: req.Name, GoalID: "g-1", Accepted: true}, nil
}

func (d *mockActionDriver) CancelAction(ref driver.ActionRef) error {
	d.cancels = append(d.cancels, ref)
	return nil
}

func (d *mockActionDriver) ActionStatus(refs []driver.ActionRef) ([]driver.ActionStatus, error) {
	out := make([]driver.ActionStatus, len(refs))
	for i, ref := range refs {
		out[i] = driver.ActionStatus{Name: ref.Name, GoalID: ref.GoalID, State: driver.ActionStateSucceeded}
	}
	return out, nil
}

func TestEngineActionUsesLiveSession(t *testing.T) {
	drv := &mockActionDriver{mockDriver: &mockDriver{}}
	e := newControlTestEngine(t, drv)

	handle, err := e.SendAction(context.Background(), "dev-1", driver.ActionRequest{Name: "/pick", GoalJSON: `{"x":1}`})
	if err != nil {
		t.Fatalf("SendAction: %v", err)
	}
	if !handle.Accepted || handle.GoalID != "g-1" {
		t.Fatalf("handle = %+v", handle)
	}
	if len(drv.sends) != 1 || drv.sends[0].GoalJSON != `{"x":1}` {
		t.Fatalf("驱动收到 = %+v", drv.sends)
	}

	statuses, err := e.ActionStatus(context.Background(), "dev-1", []driver.ActionRef{{Name: "/pick", GoalID: "g-1"}})
	if err != nil || len(statuses) != 1 || statuses[0].State != driver.ActionStateSucceeded {
		t.Fatalf("ActionStatus = %+v, %v", statuses, err)
	}

	if err := e.CancelAction(context.Background(), "dev-1", driver.ActionRef{Name: "/pick", GoalID: "g-1"}); err != nil {
		t.Fatalf("CancelAction: %v", err)
	}
	if len(drv.cancels) != 1 || drv.cancels[0].GoalID != "g-1" {
		t.Fatalf("取消 = %+v", drv.cancels)
	}
}

func TestEngineActionUnsupported(t *testing.T) {
	e := newControlTestEngine(t, &mockDriver{})

	_, err := e.SendAction(context.Background(), "dev-1", driver.ActionRequest{Name: "/pick"})
	if !errors.Is(err, ErrActionUnsupported) {
		t.Fatalf("err = %v，期望 ErrActionUnsupported", err)
	}
}
