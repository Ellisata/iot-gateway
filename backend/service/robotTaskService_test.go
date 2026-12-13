// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"context"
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
	if err := db.AutoMigrate(&po.Device{}, &po.DeviceAddress{}, &po.RobotTask{}, &po.RobotTaskEvent{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	if err := db.Create(&po.Device{ID: "dev-1", Code: "ROBOT_1", Name: "机械臂", Status: 1}).Error; err != nil {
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
	svc := NewRobotTaskService(db, engine)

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
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{})

	// cmd-1 只有 W，不能当状态点。
	if _, err := svc.Create(context.Background(), newCreateRequest("cmd-1"), "admin", "alice"); err == nil {
		t.Fatal("只写点位不能作为状态点")
	}
}

func TestCreateRobotTaskRejectsUnwritableCommand(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{})

	req := newCreateRequest("state-1")
	req.Items[0].DeviceAddressID = "ro-1" // 只读点位
	if _, err := svc.Create(context.Background(), req, "admin", "alice"); err == nil {
		t.Fatal("只读点位不能作为下发项")
	}
}

func TestCreateRobotTaskRejectsBusyDevice(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{})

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
