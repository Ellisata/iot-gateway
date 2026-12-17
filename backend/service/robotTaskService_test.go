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
	db        *gorm.DB
	submitted []*po.RobotTaskRun
}

func (f *fakeRobotTaskEngine) Submit(ctx context.Context, task *po.RobotTaskRun) error {
	f.submitted = append(f.submitted, task)
	if f.db != nil {
		return f.db.WithContext(ctx).Create(task).Error
	}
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
		&po.RobotTaskDef{}, &po.RobotTaskRun{}, &po.RobotTaskEvent{}, &po.FlowDef{}); err != nil {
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

func newDefRequest(statusID string) *dto.RobotTaskDefDTO {
	return &dto.RobotTaskDefDTO{
		TaskName:        "pick",
		TargetDeviceID:  "dev-1",
		StatusAddressID: statusID,
		TimeoutMS:       5000,
		Items: []dto.RobotTaskItemDTO{
			{DeviceAddressID: "cmd-1", Value: "1.5"},
		},
	}
}

func TestCreateRobotTaskDef(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, nil)

	got, err := svc.CreateDef(context.Background(), newDefRequest("state-1"))
	if err != nil {
		t.Fatalf("CreateDef: %v", err)
	}
	if got.TaskName != "pick" || got.TargetDeviceCode != "ROBOT_1" {
		t.Errorf("定义 = %+v", got)
	}
	if len(got.Items) != 1 || got.Items[0].Value != "1.5" {
		t.Errorf("items = %+v", got.Items)
	}
}

func TestCreateRobotTaskDefRejectsUnreadableStatusPoint(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, nil)

	// cmd-1 只有 W，不能当状态点。
	if _, err := svc.CreateDef(context.Background(), newDefRequest("cmd-1")); err == nil {
		t.Fatal("只写点位不能作为状态点")
	}
}

func TestCreateRobotTaskDefRejectsUnwritableCommand(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, nil)

	req := newDefRequest("state-1")
	req.Items[0].DeviceAddressID = "ro-1" // 只读点位
	if _, err := svc.CreateDef(context.Background(), req); err == nil {
		t.Fatal("只读点位不能作为下发项")
	}
}

func TestCreateRobotTaskDefAcceptsPointNames(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, nil)

	req := newDefRequest("action:/pick#_state")
	req.CancelAddressID = "action:/pick#target.x"
	req.Items[0].DeviceAddressID = "action:/pick#target.x"
	got, err := svc.CreateDef(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateDef: %v", err)
	}
	if got.StatusAddressID != "state-1" {
		t.Errorf("状态点位应归一为 ID，实际 %q", got.StatusAddressID)
	}
	if got.CancelAddressID != "cmd-1" || len(got.Items) != 1 || got.Items[0].DeviceAddressID != "cmd-1" {
		t.Errorf("点位应归一为 ID，实际 %+v", got)
	}

	// ID 与名称指向同一点位时，应按归一后的 ID 判重复。
	req.TaskName = "pick-dup"
	req.Items = []dto.RobotTaskItemDTO{
		{DeviceAddressID: "cmd-1", Value: "1"},
		{DeviceAddressID: "action:/pick#target.x", Value: "2"},
	}
	if _, err := svc.CreateDef(context.Background(), req); err == nil {
		t.Fatal("ID 与名称指向同一点位时应判重复")
	}
}

func TestCreateRobotTaskDefRejectsDuplicateName(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, nil)

	if _, err := svc.CreateDef(context.Background(), newDefRequest("state-1")); err != nil {
		t.Fatalf("CreateDef: %v", err)
	}
	if _, err := svc.CreateDef(context.Background(), newDefRequest("state-1")); err == nil {
		t.Fatal("重复任务定义名称应被拒绝")
	}
}

func TestUpdateRobotTaskDef(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, nil)

	created, err := svc.CreateDef(context.Background(), newDefRequest("state-1"))
	if err != nil {
		t.Fatalf("CreateDef: %v", err)
	}
	req := newDefRequest("state-1")
	req.TaskName = "pick-2"
	req.TimeoutMS = 8000
	req.Items[0].Value = "2"
	updated, err := svc.UpdateDef(context.Background(), &dto.UpdateRobotTaskDefDTO{ID: created.ID, RobotTaskDefDTO: *req})
	if err != nil {
		t.Fatalf("UpdateDef: %v", err)
	}
	if updated.TaskName != "pick-2" || updated.TimeoutMS != 8000 || updated.Items[0].Value != "2" {
		t.Errorf("更新后的定义 = %+v", updated)
	}
	// 名称不能与其他定义冲突。
	other, err := svc.CreateDef(context.Background(), &dto.RobotTaskDefDTO{
		TaskName: "other", TargetDeviceID: "dev-1", StatusAddressID: "state-1",
		Items: []dto.RobotTaskItemDTO{{DeviceAddressID: "cmd-1", Value: "1"}},
	})
	if err != nil {
		t.Fatalf("CreateDef other: %v", err)
	}
	_ = other
	dup := newDefRequest("state-1")
	dup.TaskName = "other"
	if _, err := svc.UpdateDef(context.Background(), &dto.UpdateRobotTaskDefDTO{ID: created.ID, RobotTaskDefDTO: *dup}); err == nil {
		t.Fatal("更新为已存在的名称应被拒绝")
	}
}

func TestUpdateAndDeleteMissingDef(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, nil)

	req := newDefRequest("state-1")
	if _, err := svc.UpdateDef(context.Background(), &dto.UpdateRobotTaskDefDTO{ID: "missing", RobotTaskDefDTO: *req}); err == nil {
		t.Fatal("更新不存在的定义应报错")
	}
	if err := svc.DeleteDef(context.Background(), "missing"); err == nil {
		t.Fatal("删除不存在的定义应报错")
	}
}

func TestCreateRobotTaskDefActionMode(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, &fakeActionCapability{
		supported: map[string]bool{"ROS.TEST": true},
	})

	got, err := svc.CreateDef(context.Background(), newActionDefRequest())
	if err != nil {
		t.Fatalf("CreateDef: %v", err)
	}
	if got.ActionName != "/pick" || got.GoalJSON != `{"target":{"x":1.5}}` {
		t.Fatalf("定义 = %+v", got)
	}
	if got.StatusAddressID != "" {
		t.Errorf("动作模式不应要求状态点位，实际 %q", got.StatusAddressID)
	}
}

func TestCreateRobotTaskDefActionModeRejectsItems(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, &fakeActionCapability{
		supported: map[string]bool{"ROS.TEST": true},
	})

	req := newActionDefRequest()
	req.Items = []dto.RobotTaskItemDTO{{DeviceAddressID: "cmd-1", Value: "1"}}
	if _, err := svc.CreateDef(context.Background(), req); err == nil {
		t.Fatal("动作模式与下发点位不能混用")
	}
}

func TestCreateRobotTaskDefActionModeRequiresCapability(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, &fakeActionCapability{})

	if _, err := svc.CreateDef(context.Background(), newActionDefRequest()); err == nil {
		t.Fatal("协议未声明 Actions 时应拒绝")
	}
}

func TestCreateRobotTaskDefActionModeGoalMustBeObject(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	svc := NewRobotTaskService(db, &fakeRobotTaskEngine{}, &fakeActionCapability{
		supported: map[string]bool{"ROS.TEST": true},
	})

	req := newActionDefRequest()
	req.Goal = json.RawMessage(`[1,2]`)
	if _, err := svc.CreateDef(context.Background(), req); err == nil {
		t.Fatal("goal 不是对象时应拒绝")
	}
}

type fakeActionCapability struct{ supported map[string]bool }

func (f *fakeActionCapability) ProtocolActions(protocol string) bool { return f.supported[protocol] }

func newActionDefRequest() *dto.RobotTaskDefDTO {
	return &dto.RobotTaskDefDTO{
		TaskName:       "pick_place",
		TargetDeviceID: "dev-1",
		ActionName:     "/pick",
		Goal:           json.RawMessage(`{"target":{"x":1.5}}`),
		TimeoutMS:      5000,
	}
}

func TestExecuteRobotTaskRunFromDef(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	engine := &fakeRobotTaskEngine{db: db}
	svc := NewRobotTaskService(db, engine, nil)

	def, err := svc.CreateDef(context.Background(), newDefRequest("state-1"))
	if err != nil {
		t.Fatalf("CreateDef: %v", err)
	}
	run, err := svc.Execute(context.Background(), &dto.ExecuteRobotTaskRunDTO{TaskDefID: def.ID}, "admin", "alice")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if run.TaskDefID != def.ID || run.TaskName != "pick" || run.Status != po.RobotTaskPending {
		t.Errorf("执行记录 = %+v", run)
	}
	if run.TargetDeviceCode != "ROBOT_1" || len(run.Items) != 1 || run.Items[0].Value != "1.5" {
		t.Errorf("快照 = %+v", run)
	}
	if len(engine.submitted) != 1 || engine.submitted[0].ID != run.ID {
		t.Fatalf("提交 = %+v", engine.submitted)
	}
}

func TestExecuteRobotTaskRunRejectsBusyDevice(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	engine := &fakeRobotTaskEngine{db: db}
	svc := NewRobotTaskService(db, engine, nil)

	if err := db.Create(&po.RobotTaskRun{
		ID: "busy", TaskName: "other", Status: po.RobotTaskPending,
		TargetDeviceID: "dev-1", StatusAddressID: "state-1",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Execute(context.Background(), &dto.ExecuteRobotTaskRunDTO{
		TaskName: "pick", TargetDeviceID: "dev-1", StatusAddressID: "state-1",
		Items: []dto.RobotTaskItemDTO{{DeviceAddressID: "cmd-1", Value: "1"}},
	}, "admin", "alice"); err == nil {
		t.Fatal("目标设备已有未结束执行时应拒绝")
	}
}

func TestExecuteRobotTaskRunRevalidatesPoints(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	engine := &fakeRobotTaskEngine{db: db}
	svc := NewRobotTaskService(db, engine, nil)

	def, err := svc.CreateDef(context.Background(), newDefRequest("state-1"))
	if err != nil {
		t.Fatalf("CreateDef: %v", err)
	}
	// 定义保存后点位被停用：执行时按当前配置重新校验。
	if err := db.Model(&po.DeviceAddress{}).Where("id = ?", "state-1").
		Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Execute(context.Background(), &dto.ExecuteRobotTaskRunDTO{TaskDefID: def.ID}, "admin", "alice"); err == nil {
		t.Fatal("点位停用后执行应被拒绝")
	}
}

func TestEditAndDeleteDefDoNotAffectRuns(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	engine := &fakeRobotTaskEngine{db: db}
	svc := NewRobotTaskService(db, engine, nil)

	def, err := svc.CreateDef(context.Background(), newDefRequest("state-1"))
	if err != nil {
		t.Fatalf("CreateDef: %v", err)
	}
	run, err := svc.Execute(context.Background(), &dto.ExecuteRobotTaskRunDTO{TaskDefID: def.ID}, "admin", "alice")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	// 编辑定义：历史执行记录快照不变。
	edit := newDefRequest("state-1")
	edit.TaskName = "pick-edited"
	edit.TimeoutMS = 9000
	edit.Items[0].Value = "9"
	if _, err := svc.UpdateDef(context.Background(), &dto.UpdateRobotTaskDefDTO{ID: def.ID, RobotTaskDefDTO: *edit}); err != nil {
		t.Fatalf("UpdateDef: %v", err)
	}
	got, err := svc.GetRun(context.Background(), run.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if got.TaskName != "pick" || got.TimeoutMS != 5000 || got.Items[0].Value != "1.5" {
		t.Errorf("执行记录被定义编辑影响: %+v", got)
	}

	// 删除定义：执行记录仍可查询，且重新执行按旧快照重放。
	if err := svc.DeleteDef(context.Background(), def.ID); err != nil {
		t.Fatalf("DeleteDef: %v", err)
	}
	if _, err := svc.GetRun(context.Background(), run.ID); err != nil {
		t.Fatalf("删除定义后 GetRun: %v", err)
	}
	// 先让原执行结束，释放设备槽位。
	if err := db.Model(&po.RobotTaskRun{}).Where("id = ?", run.ID).
		Update("status", po.RobotTaskSucceeded).Error; err != nil {
		t.Fatal(err)
	}
	again, err := svc.ReExecute(context.Background(), run.ID, "admin", "bob")
	if err != nil {
		t.Fatalf("ReExecute: %v", err)
	}
	if again.TaskName != "pick" || again.TimeoutMS != 5000 || again.Items[0].Value != "1.5" {
		t.Errorf("重新执行未按快照: %+v", again)
	}
	if again.TargetDeviceID != "dev-1" {
		t.Errorf("重新执行目标设备 = %q", again.TargetDeviceID)
	}
}

func TestReExecuteUsesSnapshotAfterDefEdit(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	engine := &fakeRobotTaskEngine{db: db}
	svc := NewRobotTaskService(db, engine, &fakeActionCapability{
		supported: map[string]bool{"ROS.TEST": true},
	})

	def, err := svc.CreateDef(context.Background(), newActionDefRequest())
	if err != nil {
		t.Fatalf("CreateDef: %v", err)
	}
	run, err := svc.Execute(context.Background(), &dto.ExecuteRobotTaskRunDTO{TaskDefID: def.ID}, "admin", "alice")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	edit := newActionDefRequest()
	edit.TaskName = "pick_place"
	edit.Goal = json.RawMessage(`{"target":{"x":9}}`)
	if _, err := svc.UpdateDef(context.Background(), &dto.UpdateRobotTaskDefDTO{ID: def.ID, RobotTaskDefDTO: *edit}); err != nil {
		t.Fatalf("UpdateDef: %v", err)
	}
	if err := db.Model(&po.RobotTaskRun{}).Where("id = ?", run.ID).
		Update("status", po.RobotTaskSucceeded).Error; err != nil {
		t.Fatal(err)
	}
	again, err := svc.ReExecute(context.Background(), run.ID, "admin", "bob")
	if err != nil {
		t.Fatalf("ReExecute: %v", err)
	}
	if again.GoalJSON != `{"target":{"x":1.5}}` {
		t.Errorf("重新执行应按旧快照 goal，实际 %s", again.GoalJSON)
	}
}

func TestExecuteInlineWithoutDef(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	engine := &fakeRobotTaskEngine{db: db}
	svc := NewRobotTaskService(db, engine, nil)

	req := &dto.ExecuteRobotTaskRunDTO{
		TaskName:        "临时任务",
		TargetDeviceID:  "dev-1",
		StatusAddressID: "state-1",
		TimeoutMS:       5000,
		Items:           []dto.RobotTaskItemDTO{{DeviceAddressID: "cmd-1", Value: "1"}},
	}
	run, err := svc.Execute(context.Background(), req, "admin", "alice")
	if err != nil {
		t.Fatalf("Execute inline: %v", err)
	}
	if run.TaskDefID != "" || run.TaskName != "临时任务" {
		t.Errorf("内联执行 = %+v", run)
	}
	var defs int64
	if err := db.Model(&po.RobotTaskDef{}).Count(&defs).Error; err != nil {
		t.Fatal(err)
	}
	if defs != 0 {
		t.Fatalf("内联执行不应创建任务定义，实际 %d 条", defs)
	}

	// 同名内联执行允许重复（名称唯一性只在任务定义上）。
	if err := db.Model(&po.RobotTaskRun{}).Where("id = ?", run.ID).
		Update("status", po.RobotTaskSucceeded).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Execute(context.Background(), req, "admin", "alice"); err != nil {
		t.Fatalf("同名内联执行应允许: %v", err)
	}

	// 内联执行 taskName 必填。
	req.TaskName = ""
	if err := db.Model(&po.RobotTaskRun{}).Where("status = ?", po.RobotTaskPending).
		Update("status", po.RobotTaskSucceeded).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Execute(context.Background(), req, "admin", "alice"); err == nil {
		t.Fatal("内联执行缺少 taskName 应被拒绝")
	}
}

func TestEventsUseRunID(t *testing.T) {
	db := newRobotTaskServiceDB(t)
	engine := &fakeRobotTaskEngine{db: db}
	svc := NewRobotTaskService(db, engine, nil)

	run, err := svc.Execute(context.Background(), &dto.ExecuteRobotTaskRunDTO{
		TaskName: "pick", TargetDeviceID: "dev-1", StatusAddressID: "state-1",
		Items: []dto.RobotTaskItemDTO{{DeviceAddressID: "cmd-1", Value: "1"}},
	}, "admin", "alice")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if err := db.Create(&po.RobotTaskEvent{
		RunID: run.ID, FromStatus: po.RobotTaskPending, ToStatus: po.RobotTaskRunning,
	}).Error; err != nil {
		t.Fatal(err)
	}
	events, err := svc.Events(context.Background(), run.ID, 10)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	if len(events) != 1 || events[0].RunID != run.ID || events[0].ToStatus != po.RobotTaskRunning {
		t.Fatalf("事件 = %+v", events)
	}
}
