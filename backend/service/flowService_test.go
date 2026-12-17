// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"iot-gateway/enums"
	"iot-gateway/flowengine"
	"iot-gateway/model/dto"
	"iot-gateway/model/po"
)

type fakeFlowEngine struct {
	db        *gorm.DB
	submitted []*po.FlowRun
	cancelErr error
	cancelled []string
}

func (f *fakeFlowEngine) Submit(ctx context.Context, run *po.FlowRun) error {
	f.submitted = append(f.submitted, run)
	if f.db != nil {
		return f.db.WithContext(ctx).Create(run).Error
	}
	return nil
}

func (f *fakeFlowEngine) Cancel(_ context.Context, runID, _ string) error {
	if f.cancelErr != nil {
		return f.cancelErr
	}
	f.cancelled = append(f.cancelled, runID)
	return nil
}

func newFlowServiceTestDB(t *testing.T) *gorm.DB {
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
	if err := db.AutoMigrate(&po.FlowDef{}, &po.FlowRun{}, &po.FlowStepRun{}, &po.FlowEvent{},
		&po.FlowRunResource{}, &po.FlowSchedule{}, &po.FlowAlarmTrigger{}, &po.AlarmWebhook{},
		&po.RobotTaskDef{}, &po.Device{}, &po.DeviceAddress{}, &po.TriggerRule{},
		&po.IotProtocol{}, &po.CollectorGroup{}, &po.ThingModelProperty{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	if err := db.Create(&po.IotProtocol{ID: "proto-1", Name: "Test.Synthetic.TCP"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&po.Device{ID: "dev-plc1", Name: "PLC1", Status: 1, ProtocolID: "proto-1"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, a := range []po.DeviceAddress{
		{ID: "a-w", DeviceID: "dev-plc1", Name: "M100", RwPermission: "RW", Status: 1, DataType: "bool"},
		{ID: "a-ro", DeviceID: "dev-plc1", Name: "M101", RwPermission: "R", Status: 1, DataType: "bool"},
		{ID: "a-wo", DeviceID: "dev-plc1", Name: "M102", RwPermission: "W", Status: 1, DataType: "bool"},
	} {
		if err := db.Create(&a).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&po.RobotTaskDef{
		ID: "def-1", TaskName: "CNC 上下料", TargetDeviceID: "dev-robot",
		ActionName: "/cnc_load", TimeoutMS: 60000,
	}).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func validFlowDefDTO() *dto.FlowDefDTO {
	def := map[string]any{"steps": []map[string]any{
		{"id": "load", "name": "机器人上下料", "type": "robot_task",
			"config": map[string]any{"taskDefId": "def-1"}, "next": "allow", "onFailure": "fault"},
		{"id": "allow", "type": "write_point",
			"config": map[string]any{"deviceId": "dev-plc1", "items": []map[string]any{
				{"deviceAddressId": "a-w", "value": "1"}}}},
		{"id": "fault", "type": "write_point",
			"config": map[string]any{"deviceId": "dev-plc1", "items": []map[string]any{
				{"deviceAddressId": "a-w", "value": "0"}}}},
	}}
	raw, _ := json.Marshal(def)
	return &dto.FlowDefDTO{Name: "CNC 上下料流程", Description: "加工完成→上下料→通知 PLC", Definition: raw}
}

func TestFlowDefCRUDAndValidation(t *testing.T) {
	db := newFlowServiceTestDB(t)
	svc := NewFlowService(db, &fakeFlowEngine{})
	ctx := context.Background()

	got, err := svc.CreateDef(ctx, validFlowDefDTO())
	if err != nil {
		t.Fatalf("CreateDef: %v", err)
	}
	if got.Name != "CNC 上下料流程" || got.Status != 1 || got.Version != 1 {
		t.Fatalf("def = %+v", got)
	}
	if len(got.Steps) != 3 || got.Steps[0].Type != flowengine.StepTypeRobotTask ||
		got.Steps[0].Next != "allow" || got.Steps[0].OnFailure != "fault" {
		t.Fatalf("steps = %+v", got.Steps)
	}

	// 名称唯一。
	dup := validFlowDefDTO()
	if _, err := svc.CreateDef(ctx, dup); errCode(t, err) != enums.FlowNameExistsEnum.GetCode() {
		t.Fatalf("重名 code = %s", errCode(t, err))
	}

	// 引用只读点位被拒绝。
	bad := validFlowDefDTO()
	bad.Name = "bad-point"
	bad.Definition = json.RawMessage(`{"steps":[{"id":"w","type":"write_point","config":{"deviceId":"dev-plc1","items":[{"deviceAddressId":"a-ro","value":"1"}]}}]}`)
	if _, err := svc.CreateDef(ctx, bad); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("只读点位 code = %s", errCode(t, err))
	}

	// 引用不存在的任务定义被拒绝。
	bad = validFlowDefDTO()
	bad.Name = "bad-task"
	bad.Definition = json.RawMessage(`{"steps":[{"id":"r","type":"robot_task","config":{"taskDefId":"missing"}}]}`)
	if _, err := svc.CreateDef(ctx, bad); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("缺任务定义 code = %s", errCode(t, err))
	}

	// 点位不属于设备被拒绝。
	bad = validFlowDefDTO()
	bad.Name = "bad-owner"
	bad.Definition = json.RawMessage(`{"steps":[{"id":"w","type":"write_point","config":{"deviceId":"missing-dev","items":[{"deviceAddressId":"a-w","value":"1"}]}}]}`)
	if _, err := svc.CreateDef(ctx, bad); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("设备不存在 code = %s", errCode(t, err))
	}

	// 结构错误（循环）返回 FlowInvalid。
	bad = validFlowDefDTO()
	bad.Name = "bad-cycle"
	bad.Definition = json.RawMessage(`{"steps":[{"id":"a","type":"delay","config":{"durationMs":1},"next":"b"},{"id":"b","type":"delay","config":{"durationMs":1},"next":"a"}]}`)
	if _, err := svc.CreateDef(ctx, bad); errCode(t, err) != enums.FlowInvalidEnum.GetCode() {
		t.Fatalf("循环 code = %s", errCode(t, err))
	}

	// 更新：整份覆盖、version +1；status 省略保留原状态。
	if err := db.Model(&po.FlowDef{}).Where("id = ?", got.ID).Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	upd := validFlowDefDTO()
	upd.Name = "改名流程"
	updated, err := svc.UpdateDef(ctx, &dto.UpdateFlowDefDTO{ID: got.ID, FlowDefDTO: *upd})
	if err != nil {
		t.Fatalf("UpdateDef: %v", err)
	}
	if updated.Version != 2 || updated.Status != 0 || updated.Name != "改名流程" {
		t.Fatalf("updated = %+v", updated)
	}

	// 分页与详情。
	page, err := svc.PageDef(ctx, &dto.PageFlowDefDTO{Page: 1, Size: 10})
	if err != nil {
		t.Fatalf("PageDef: %v", err)
	}
	if page.Total != 1 || len(page.Records) != 1 || page.Records[0].Name != "改名流程" {
		t.Fatalf("page = %+v", page)
	}
	// 分页投影保留步骤计数/类型，但不返回步骤 config，避免响应随脚本等大字段膨胀。
	if len(page.Records[0].Steps) != 3 || page.Records[0].Steps[0].Type != flowengine.StepTypeRobotTask ||
		len(page.Records[0].Steps[0].Config) != 0 {
		t.Fatalf("page steps = %+v", page.Records[0].Steps)
	}
	if _, err := svc.GetDef(ctx, "missing"); errCode(t, err) != enums.FlowDefNotExistsEnum.GetCode() {
		t.Fatalf("不存在 code = %s", errCode(t, err))
	}

	if err := svc.DeleteDef(ctx, got.ID); err != nil {
		t.Fatalf("DeleteDef: %v", err)
	}
	if err := svc.DeleteDef(ctx, got.ID); errCode(t, err) != enums.FlowDefNotExistsEnum.GetCode() {
		t.Fatalf("重复删除 code = %s", errCode(t, err))
	}
}

func TestFlowDefDeleteBlockedBySubFlowReference(t *testing.T) {
	db := newFlowServiceTestDB(t)
	svc := NewFlowService(db, &fakeFlowEngine{})
	ctx := context.Background()

	childDef := json.RawMessage(`{"steps":[{"id":"d","type":"delay","config":{"durationMs":10}}]}`)
	child, err := svc.CreateDef(ctx, &dto.FlowDefDTO{Name: "子流程", Definition: childDef})
	if err != nil {
		t.Fatalf("create child: %v", err)
	}
	parentDef := json.RawMessage(`{"steps":[` +
		`{"id":"sub","type":"sub_flow","config":{"flowId":"` + child.ID + `"},"next":"each"},` +
		`{"id":"each","type":"for_each","config":{"flowId":"` + child.ID + `","items":["a"]}}]}`)
	parent, err := svc.CreateDef(ctx, &dto.FlowDefDTO{Name: "父流程", Definition: parentDef})
	if err != nil {
		t.Fatalf("create parent: %v", err)
	}
	if err := svc.DeleteDef(ctx, child.ID); errCode(t, err) != enums.FlowInUseBySubFlowEnum.GetCode() {
		t.Fatalf("被子流程引用仍可删除? code = %s", errCode(t, err))
	}

	// 父流程不再引用后可以删除子流程。
	if _, err := svc.UpdateDef(ctx, &dto.UpdateFlowDefDTO{
		ID: parent.ID,
		FlowDefDTO: dto.FlowDefDTO{
			Name:       "父流程",
			Definition: json.RawMessage(`{"steps":[{"id":"d","type":"delay","config":{"durationMs":10}}]}`),
		},
	}); err != nil {
		t.Fatalf("update parent: %v", err)
	}
	if err := svc.DeleteDef(ctx, child.ID); err != nil {
		t.Fatalf("解除引用后删除子流程失败: %v", err)
	}
}

func TestFlowDefUpdateVersionConflict(t *testing.T) {
	db := newFlowServiceTestDB(t)
	svc := NewFlowService(db, &fakeFlowEngine{})
	ctx := context.Background()

	created, err := svc.CreateDef(ctx, validFlowDefDTO())
	if err != nil {
		t.Fatal(err)
	}
	upd := validFlowDefDTO()
	v1 := 1
	updated, err := svc.UpdateDef(ctx, &dto.UpdateFlowDefDTO{ID: created.ID, Version: &v1, FlowDefDTO: *upd})
	if err != nil {
		t.Fatalf("update v1: %v", err)
	}
	if updated.Version != 2 {
		t.Fatalf("version = %d", updated.Version)
	}
	// 基于旧版本再次保存被拒绝。
	if _, err := svc.UpdateDef(ctx, &dto.UpdateFlowDefDTO{ID: created.ID, Version: &v1, FlowDefDTO: *upd}); errCode(t, err) != enums.FlowVersionConflictEnum.GetCode() {
		t.Fatalf("旧版本覆盖 code = %s", errCode(t, err))
	}
	// 携带最新版本可以继续保存。
	v2 := 2
	if _, err := svc.UpdateDef(ctx, &dto.UpdateFlowDefDTO{ID: created.ID, Version: &v2, FlowDefDTO: *upd}); err != nil {
		t.Fatalf("update v2: %v", err)
	}
}

func TestFlowDefPageNameWildcardEscaped(t *testing.T) {
	db := newFlowServiceTestDB(t)
	svc := NewFlowService(db, &fakeFlowEngine{})
	ctx := context.Background()

	for _, name := range []string{"a%b", "axb"} {
		d := validFlowDefDTO()
		d.Name = name
		if _, err := svc.CreateDef(ctx, d); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	page, err := svc.PageDef(ctx, &dto.PageFlowDefDTO{Page: 1, Size: 10, Name: "%"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Records) != 1 || page.Records[0].Name != "a%b" {
		t.Fatalf("wildcard page = %+v", page)
	}
}

func TestFlowDefDeleteBlockedByTriggerRule(t *testing.T) {
	db := newFlowServiceTestDB(t)
	svc := NewFlowService(db, &fakeFlowEngine{})
	ctx := context.Background()

	def, err := svc.CreateDef(ctx, validFlowDefDTO())
	if err != nil {
		t.Fatal(err)
	}
	rule := &po.TriggerRule{
		ID: "r-flow", Code: "rule-flow", Name: "rule-flow", Status: 1,
		ActionType: po.TriggerActionFlow, FlowID: def.ID,
		ActionAddressIDs: "[]", ConditionsJSON: `{"groups":[{"conditions":[{"addressId":"a-w","op":"eq","values":["1"]}]}]}`,
		TimeoutMs: 2000,
	}
	if err := db.Create(rule).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteDef(ctx, def.ID); errCode(t, err) != enums.FlowInUseByTriggerRuleEnum.GetCode() {
		t.Fatalf("被规则引用仍可删除? code = %s", errCode(t, err))
	}
}

func TestFlowExecuteAndQuery(t *testing.T) {
	db := newFlowServiceTestDB(t)
	eng := &fakeFlowEngine{db: db}
	svc := NewFlowService(db, eng)
	ctx := context.Background()

	def, err := svc.CreateDef(ctx, validFlowDefDTO())
	if err != nil {
		t.Fatal(err)
	}

	// 停用的流程不可执行。
	if err := db.Model(&po.FlowDef{}).Where("id = ?", def.ID).Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Execute(ctx, &dto.ExecuteFlowRunDTO{FlowID: def.ID}, "admin", "alice"); errCode(t, err) != enums.FlowDefDisabledEnum.GetCode() {
		t.Fatalf("停用流程 code = %s", errCode(t, err))
	}
	if err := db.Model(&po.FlowDef{}).Where("id = ?", def.ID).Update("status", 1).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Execute(ctx, &dto.ExecuteFlowRunDTO{FlowID: "missing"}, "admin", "alice"); errCode(t, err) != enums.FlowDefNotExistsEnum.GetCode() {
		t.Fatalf("流程不存在 code = %s", errCode(t, err))
	}

	runVO, err := svc.Execute(ctx, &dto.ExecuteFlowRunDTO{FlowID: def.ID,
		Params: map[string]any{"pallet": "A"}}, "admin", "alice")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if runVO.Status != po.FlowPending || runVO.FlowID != def.ID || runVO.FlowName != def.Name || runVO.Source != "admin" || runVO.Operator != "alice" {
		t.Fatalf("run = %+v", runVO)
	}
	if len(eng.submitted) != 1 {
		t.Fatalf("submitted = %d", len(eng.submitted))
	}
	if eng.submitted[0].ParamsJSON != `{"pallet":"A"}` {
		t.Fatalf("params = %s", eng.submitted[0].ParamsJSON)
	}

	// StartFlow 供事件触发规则调用。
	runID, err := svc.StartFlow(ctx, def.ID, map[string]any{"triggerId": "t1"}, "trigger", "rule-1")
	if err != nil || runID == "" {
		t.Fatalf("StartFlow = %q, %v", runID, err)
	}
	if eng.submitted[1].Source != "trigger" || eng.submitted[1].Operator != "rule-1" {
		t.Fatalf("StartFlow 来源 = %+v", eng.submitted[1])
	}

	// 步骤记录与事件查询。
	if err := db.Create(&po.FlowStepRun{
		RunID: runVO.ID, StepID: "load", StepName: "机器人上下料", StepType: flowengine.StepTypeRobotTask,
		Status: po.FlowStepSucceeded, Attempt: 1, ConfigJSON: `{"taskDefId":"def-1"}`,
		OutputJSON: `{"robotTaskRunId":"rt-1"}`, ExternalRef: "rt-1", Message: "",
		StartedAtMS: 1000, FinishedAtMS: 2000,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&po.FlowEvent{RunID: runVO.ID, StepID: "load", FromStatus: "", ToStatus: po.FlowStepRunning}).Error; err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetRun(ctx, runVO.ID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if len(got.Steps) != 1 || got.Steps[0].ExternalRef != "rt-1" || got.Steps[0].StepName != "机器人上下料" {
		t.Fatalf("steps = %+v", got.Steps)
	}
	if _, err := svc.GetRun(ctx, "missing"); errCode(t, err) != enums.FlowRunNotExistsEnum.GetCode() {
		t.Fatalf("GetRun 不存在 code = %s", errCode(t, err))
	}
	events, err := svc.Events(ctx, runVO.ID, 10)
	if err != nil || len(events) != 1 || events[0].ToStatus != po.FlowStepRunning {
		t.Fatalf("events = %+v, err = %v", events, err)
	}
	page, err := svc.PageRuns(ctx, &dto.PageFlowRunDTO{Page: 1, Size: 10, FlowName: "CNC"})
	if err != nil || page.Total != 2 {
		t.Fatalf("PageRuns = %+v, err = %v", page, err)
	}

	// 取消：引擎错误映射为业务错误码。
	if err := svc.Cancel(ctx, runVO.ID, "alice"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	eng.cancelErr = flowengine.ErrRunNotActive
	if err := svc.Cancel(ctx, runVO.ID, "alice"); errCode(t, err) != enums.FlowRunNotActiveEnum.GetCode() {
		t.Fatalf("Cancel 已结束 code = %s", errCode(t, err))
	}
}
