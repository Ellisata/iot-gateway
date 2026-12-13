// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"iot-gateway/model/dto"
	"iot-gateway/model/po"
)

type fakeRobotTaskEngine struct {
	submitted []*po.RobotTask
}

func (f *fakeRobotTaskEngine) Submit(_ context.Context, task *po.RobotTask) error {
	f.submitted = append(f.submitted, task)
	return nil
}

func (f *fakeRobotTaskEngine) Cancel(context.Context, string, string) error { return nil }

func newRobotTaskServiceDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&po.Device{}, &po.DeviceAddress{}, &po.IotProtocol{},
		&po.RobotTask{}, &po.RobotTaskEvent{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	if err := db.Create(&po.IotProtocol{ID: "proto-1", Name: "ROS.TEST"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&po.Device{
		ID: "dev-1", Code: "ROBOT_1", Name: "机械臂", Status: 1, ProtocolID: "proto-1",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&po.DeviceAddress{
		ID: "state-1", DeviceID: "dev-1", Name: "action:/pick#_state",
		RwPermission: "R", Status: 1, DataType: "string",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&po.DeviceAddress{
		ID: "cmd-1", DeviceID: "dev-1", Name: "action:/pick#target.x",
		RwPermission: "W", Status: 1, DataType: "float64",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&po.DeviceAddress{
		ID: "ro-1", DeviceID: "dev-1", Name: "topic#x",
		RwPermission: "R", Status: 1, DataType: "float64",
	}).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func newCreateRequest(statusID string) *dto.CreateRobotTaskDTO {
	return &dto.CreateRobotTaskDTO{
		TaskType:        "pick",
		TargetDeviceID:  "dev-1",
		StatusAddressID: statusID,
		TimeoutMS:       5000,
		Items: []dto.RobotTaskItemDTO{
			{DeviceAddressID: "cmd-1", Value: "1.5"},
		},
	}
}

func TestCreateRobotTask(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	engine := &fakeRobotTaskEngine{}
	svc := NewRobotTaskService(db, engine, nil)

	got, err := svc.Create(context.Background(), newCreateRequest("state-1"), "admin", "alice")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got.Status != po.RobotTaskPending || got.TargetDeviceCode != "ROBOT_1" {
		t.Errorf("任务 = %+v", got)
	}
	if len(engine.submitted) != 1 {
		t.Fatalf("提交次数 = %d", len(engine.submitted))
	}
	if engine.submitted[0].CommandItemsJSON == "" {
		t.Error("下发项未序列化")
	}
}

func TestCreateRobotTaskRejectsUnreadableStatusPoint(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, nil)

	// cmd-1 只有 W，不能当状态点。
	if _, err := svc.Create(context.Background(), newCreateRequest("cmd-1"), "admin", "alice"); err == nil {
		t.Fatal("只写点位不能作为状态点")
	}
}

func TestCreateRobotTaskRejectsUnwritableCommand(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, nil)

	req := newCreateRequest("state-1")
	req.Items[0].DeviceAddressID = "ro-1" // 只读点位
	if _, err := svc.Create(context.Background(), req, "admin", "alice"); err == nil {
		t.Fatal("只读点位不能作为下发项")
	}
}

func TestCreateRobotTaskRejectsBusyDevice(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, nil)

	if err := db.Create(&po.RobotTask{
		ID: "busy", TaskType: "other", Status: po.RobotTaskPending,
		TargetDeviceID: "dev-1", StatusAddressID: "state-1",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(context.Background(), newCreateRequest("state-1"), "admin", "alice"); err == nil {
		t.Fatal("目标设备已有未完成任务时应拒绝")
	}
}

type fakeActionCapability struct{ supported map[string]bool }

func (f *fakeActionCapability) ProtocolActions(protocol string) bool { return f.supported[protocol] }

func newActionCreateRequest() *dto.CreateRobotTaskDTO {
	return &dto.CreateRobotTaskDTO{
		TaskType:       "pick_place",
		TargetDeviceID: "dev-1",
		ActionName:     "/pick",
		Goal:           json.RawMessage(`{"target":{"x":1.5}}`),
		TimeoutMS:      5000,
	}
}

func TestCreateRobotTaskActionMode(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	engine := &fakeRobotTaskEngine{}
	svc := NewRobotTaskService(db, engine, &fakeActionCapability{
		supported: map[string]bool{"ROS.TEST": true},
	})

	got, err := svc.Create(context.Background(), newActionCreateRequest(), "admin", "alice")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got.ActionName != "/pick" || got.GoalJSON != `{"target":{"x":1.5}}` {
		t.Fatalf("任务 = %+v", got)
	}
	if got.StatusAddressID != "" {
		t.Errorf("动作模式不应要求状态点位，实际 %q", got.StatusAddressID)
	}
	if len(engine.submitted) != 1 || engine.submitted[0].ActionName != "/pick" {
		t.Fatalf("提交 = %+v", engine.submitted)
	}
}

func TestCreateRobotTaskActionModeRejectsItems(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, &fakeActionCapability{
		supported: map[string]bool{"ROS.TEST": true},
	})

	req := newActionCreateRequest()
	req.Items = []dto.RobotTaskItemDTO{{DeviceAddressID: "cmd-1", Value: "1"}}
	if _, err := svc.Create(context.Background(), req, "admin", "alice"); err == nil {
		t.Fatal("动作模式与下发点位不能混用")
	}
}

func TestCreateRobotTaskActionModeRequiresCapability(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, &fakeActionCapability{})

	if _, err := svc.Create(context.Background(), newActionCreateRequest(), "admin", "alice"); err == nil {
		t.Fatal("协议未声明 Actions 时应拒绝")
	}
}

func TestCreateRobotTaskActionModeGoalMustBeObject(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, &fakeActionCapability{
		supported: map[string]bool{"ROS.TEST": true},
	})

	req := newActionCreateRequest()
	req.Goal = json.RawMessage(`[1,2]`)
	if _, err := svc.Create(context.Background(), req, "admin", "alice"); err == nil {
		t.Fatal("goal 不是对象时应拒绝")
	}
}
