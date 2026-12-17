// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Ellisata/iot-gateway-sdk/driver"

	"iot-gateway/enums"
	"iot-gateway/model/dto"
	"iot-gateway/model/po"
	"iot-gateway/testutil/drivertest"
)

func waitPointDefJSON(t *testing.T, def map[string]any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestFlowDefWaitPointScriptResources(t *testing.T) {
	drivertest.EnsureSyntheticProtocol()
	db := newFlowServiceTestDB(t)
	svc := NewFlowService(db, &fakeFlowEngine{})
	ctx := context.Background()

	good := map[string]any{
		"resources":      []string{"robot-a"},
		"resourcePolicy": "queue",
		"steps": []map[string]any{
			{"id": "wait", "type": "wait_point", "next": "fmt",
				"config": map[string]any{"conditions": map[string]any{"groups": []map[string]any{{
					"conditions": []map[string]any{{"addressId": "a-ro", "op": "eq", "values": []string{"1"}}},
				}}}}},
			{"id": "fmt", "type": "script",
				"config": map[string]any{"script": "function run(ctx){ return ctx.steps }"}},
		},
	}
	got, err := svc.CreateDef(ctx, &dto.FlowDefDTO{Name: "p2 流程", Definition: waitPointDefJSON(t, good)})
	if err != nil {
		t.Fatalf("CreateDef: %v", err)
	}
	if len(got.Resources) != 1 || got.Resources[0] != "robot-a" || got.ResourcePolicy != "queue" {
		t.Fatalf("resources = %v / %q", got.Resources, got.ResourcePolicy)
	}
	if len(got.Steps) != 2 || got.Steps[0].Type != "wait_point" || got.Steps[1].Type != "script" {
		t.Fatalf("steps = %+v", got.Steps)
	}

	detail, err := svc.GetDef(ctx, got.ID)
	if err != nil {
		t.Fatalf("GetDef: %v", err)
	}
	if len(detail.ConditionAddresses) != 1 {
		t.Fatalf("conditionAddresses = %+v", detail.ConditionAddresses)
	}
	meta := detail.ConditionAddresses[0]
	if meta.ID != "a-ro" || meta.DeviceID != "dev-plc1" || meta.Kind != driver.KindBool || meta.DeviceName != "PLC1" {
		t.Fatalf("条件点位元信息 = %+v", meta)
	}

	// 只写点位不能作为等待条件。
	badPerm := map[string]any{"steps": []map[string]any{
		{"id": "wait", "type": "wait_point",
			"config": map[string]any{"conditions": map[string]any{"groups": []map[string]any{{
				"conditions": []map[string]any{{"addressId": "a-wo", "op": "eq", "values": []string{"1"}}},
			}}}}},
	}}
	if _, err := svc.CreateDef(ctx, &dto.FlowDefDTO{Name: "bad-perm", Definition: waitPointDefJSON(t, badPerm)}); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("只写点位 code = %s", errCode(t, err))
	}

	// 算子与数据类型不匹配。
	badOp := map[string]any{"steps": []map[string]any{
		{"id": "wait", "type": "wait_point",
			"config": map[string]any{"conditions": map[string]any{"groups": []map[string]any{{
				"conditions": []map[string]any{{"addressId": "a-ro", "op": "gt", "values": []string{"1"}}},
			}}}}},
	}}
	if _, err := svc.CreateDef(ctx, &dto.FlowDefDTO{Name: "bad-op", Definition: waitPointDefJSON(t, badOp)}); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("布尔 gt code = %s", errCode(t, err))
	}

	// 点位不存在。
	badAddr := map[string]any{"steps": []map[string]any{
		{"id": "wait", "type": "wait_point",
			"config": map[string]any{"conditions": map[string]any{"groups": []map[string]any{{
				"conditions": []map[string]any{{"addressId": "missing", "op": "eq", "values": []string{"1"}}},
			}}}}},
	}}
	if _, err := svc.CreateDef(ctx, &dto.FlowDefDTO{Name: "bad-addr", Definition: waitPointDefJSON(t, badAddr)}); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("缺失点位 code = %s", errCode(t, err))
	}

	// 脚本语法错误在保存时拒绝。
	badScript := map[string]any{"steps": []map[string]any{
		{"id": "s", "type": "script", "config": map[string]any{"script": "function run(ctx) {"}},
	}}
	if _, err := svc.CreateDef(ctx, &dto.FlowDefDTO{Name: "bad-script", Definition: waitPointDefJSON(t, badScript)}); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("脚本语法错误 code = %s", errCode(t, err))
	}
}

func TestFlowDefDeleteBlockedBySchedule(t *testing.T) {
	db := newFlowServiceTestDB(t)
	svc := NewFlowService(db, &fakeFlowEngine{})
	ctx := context.Background()

	def, err := svc.CreateDef(ctx, validFlowDefDTO())
	if err != nil {
		t.Fatal(err)
	}
	sched := &po.FlowSchedule{
		Name: "每分钟", FlowID: def.ID, FlowName: def.Name,
		CronExpr: "* * * * *", ParamsJSON: "{}", Status: 1,
	}
	if err := db.Create(sched).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteDef(ctx, def.ID); errCode(t, err) != enums.FlowInUseByScheduleEnum.GetCode() {
		t.Fatalf("被调度引用删除 code = %s", errCode(t, err))
	}
}

func TestFlowResourceOptions(t *testing.T) {
	db := newFlowServiceTestDB(t)
	svc := NewFlowService(db, &fakeFlowEngine{})
	ctx := context.Background()

	if opts, err := svc.ResourceOptions(ctx); err != nil || len(opts) != 0 {
		t.Fatalf("空库 options = %v / %v", opts, err)
	}
	mk := func(name string, resources []string) *dto.FlowDefDTO {
		return &dto.FlowDefDTO{Name: name, Definition: waitPointDefJSON(t, map[string]any{
			"resources": resources,
			"steps": []map[string]any{
				{"id": "fmt", "type": "script", "config": map[string]any{"script": "function run(ctx){ return 1 }"}},
			},
		})}
	}
	if _, err := svc.CreateDef(ctx, mk("f1", []string{"robot-a", "cnc-1"})); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateDef(ctx, mk("f2", []string{"cnc-1", "robot-b"})); err != nil {
		t.Fatal(err)
	}
	// 直接改库塞一条坏定义：选项汇总应跳过它而不是报错。
	if err := db.Model(&po.FlowDef{}).Where("name = ?", "f2").Update("definition_json", "{bad").Error; err != nil {
		t.Fatal(err)
	}
	opts, err := svc.ResourceOptions(ctx)
	if err != nil {
		t.Fatalf("ResourceOptions: %v", err)
	}
	want := []string{"cnc-1", "robot-a"}
	if len(opts) != len(want) || opts[0] != want[0] || opts[1] != want[1] {
		t.Fatalf("options = %v，期望 %v", opts, want)
	}
}
