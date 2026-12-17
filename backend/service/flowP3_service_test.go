// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"context"
	"encoding/json"
	"testing"

	"iot-gateway/enums"
	"iot-gateway/model/dto"
	"iot-gateway/model/po"
)

func defDTO(name string, steps ...map[string]any) *dto.FlowDefDTO {
	raw, _ := json.Marshal(map[string]any{"steps": steps})
	return &dto.FlowDefDTO{Name: name, Definition: raw}
}

func delayStep(id string) map[string]any {
	return map[string]any{"id": id, "type": "delay", "config": map[string]any{"durationMs": 10}}
}

func TestFlowDefP3Validation(t *testing.T) {
	db := newFlowServiceTestDB(t)
	svc := NewFlowService(db, &fakeFlowEngine{})
	ctx := context.Background()

	child, err := svc.CreateDef(ctx, defDTO("子流程", delayStep("d")))
	if err != nil {
		t.Fatalf("CreateDef child: %v", err)
	}

	// notify 引用不存在的 Webhook 被拒绝。
	badNotify := defDTO("通知流程", map[string]any{
		"id": "n", "type": "notify",
		"config": map[string]any{"webhookId": "missing", "content": "hi"},
	})
	if _, err := svc.CreateDef(ctx, badNotify); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("notify 缺失 webhook code = %s", errCode(t, err))
	}
	if err := db.Create(&po.AlarmWebhook{
		ID: "wh-1", Name: "值班群", Type: "custom", URL: "http://127.0.0.1:1/x", MsgType: "markdown", Status: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// sub_flow 引用不存在/未启用的流程被拒绝。
	badSub := defDTO("坏子流程", map[string]any{
		"id": "s", "type": "sub_flow", "config": map[string]any{"flowId": "missing"},
	})
	if _, err := svc.CreateDef(ctx, badSub); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("sub_flow 缺失 code = %s", errCode(t, err))
	}
	if err := db.Model(&po.FlowDef{}).Where("id = ?", child.ID).Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	disabledSub := defDTO("停用子流程", map[string]any{
		"id": "s", "type": "sub_flow", "config": map[string]any{"flowId": child.ID},
	})
	if _, err := svc.CreateDef(ctx, disabledSub); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("sub_flow 停用 code = %s", errCode(t, err))
	}
	if err := db.Model(&po.FlowDef{}).Where("id = ?", child.ID).Update("status", 1).Error; err != nil {
		t.Fatal(err)
	}

	// 合法：sub_flow + http + notify + 模板 goal。
	parent, err := svc.CreateDef(ctx, defDTO("主流程",
		map[string]any{"id": "sub", "type": "sub_flow", "config": map[string]any{
			"flowId": child.ID, "params": map[string]any{"bin": "{{params.bin}}"},
		}, "next": "h"},
		map[string]any{"id": "h", "type": "http", "config": map[string]any{
			"method": "POST", "url": "http://127.0.0.1:1/api/{{params.id}}", "body": `{"id":"{{params.id}}"}`,
		}, "next": "n"},
		map[string]any{"id": "n", "type": "notify", "config": map[string]any{
			"webhookId": "wh-1", "title": "完成 {{params.id}}", "content": "子流程完成",
		}},
	))
	if err != nil {
		t.Fatalf("CreateDef parent: %v", err)
	}

	// 自引用被拒绝。
	selfRef := defDTO("主流程", map[string]any{
		"id": "s", "type": "sub_flow", "config": map[string]any{"flowId": parent.ID},
	})
	if _, err := svc.UpdateDef(ctx, &dto.UpdateFlowDefDTO{ID: parent.ID, FlowDefDTO: *selfRef}); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("自引用 code = %s", errCode(t, err))
	}

	// 循环调用：A → B → A。
	a, err := svc.CreateDef(ctx, defDTO("流程A", delayStep("d")))
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.CreateDef(ctx, defDTO("流程B", delayStep("d")))
	if err != nil {
		t.Fatal(err)
	}
	updA := defDTO("流程A", map[string]any{"id": "s", "type": "sub_flow", "config": map[string]any{"flowId": b.ID}})
	if _, err := svc.UpdateDef(ctx, &dto.UpdateFlowDefDTO{ID: a.ID, FlowDefDTO: *updA}); err != nil {
		t.Fatalf("UpdateDef A: %v", err)
	}
	updB := defDTO("流程B", map[string]any{"id": "s", "type": "sub_flow", "config": map[string]any{"flowId": a.ID}})
	_, err = svc.UpdateDef(ctx, &dto.UpdateFlowDefDTO{ID: b.ID, FlowDefDTO: *updB})
	if errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("循环调用 code = %s (%v)", errCode(t, err), err)
	}
}

func TestFlowDefDeleteBlockedByAlarmTrigger(t *testing.T) {
	db := newFlowServiceTestDB(t)
	svc := NewFlowService(db, &fakeFlowEngine{})
	ctx := context.Background()
	def, err := svc.CreateDef(ctx, defDTO("被报警触发引用", delayStep("d")))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&po.FlowAlarmTrigger{
		ID: "at-1", Name: "触发", FlowID: def.ID, FlowName: def.Name,
		OnStatus: "active", AlarmTypesJSON: "[]", TargetTypesJSON: "[]", LevelsJSON: "[]",
		ParamsJSON: "{}", Status: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteDef(ctx, def.ID); errCode(t, err) != enums.FlowInUseByAlarmTriggerEnum.GetCode() {
		t.Fatalf("删除引用中的流程 code = %s", errCode(t, err))
	}
}

type fakeAlarmTriggerReloader struct{ calls int }

func (f *fakeAlarmTriggerReloader) RefreshAlarmTriggers() { f.calls++ }

func TestFlowAlarmTriggerServiceCRUD(t *testing.T) {
	db := newFlowServiceTestDB(t)
	flowSvc := NewFlowService(db, &fakeFlowEngine{})
	ctx := context.Background()
	def, err := flowSvc.CreateDef(ctx, defDTO("报警处理流程", delayStep("d")))
	if err != nil {
		t.Fatal(err)
	}
	reloader := &fakeAlarmTriggerReloader{}
	svc := NewFlowAlarmTriggerService(db, reloader)

	got, err := svc.Create(ctx, &dto.FlowAlarmTriggerDTO{
		Name: "设备断联", FlowID: def.ID,
		AlarmTypes:  []string{"offline", "offline", " "},
		TargetTypes: []string{"device"},
		Params:      map[string]any{"k": "v"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got.ID == "" || got.Status != 1 || got.FlowName != def.Name || got.OnStatus != "active" {
		t.Fatalf("created = %+v", got)
	}
	if len(got.AlarmTypes) != 1 || got.AlarmTypes[0] != "offline" || len(got.TargetTypes) != 1 {
		t.Fatalf("过滤归一化 = %+v / %+v", got.AlarmTypes, got.TargetTypes)
	}
	if reloader.calls != 1 {
		t.Fatalf("reload calls = %d，期望 1", reloader.calls)
	}

	// 重名、非法过滤值、缺流程、流程停用。
	if _, err := svc.Create(ctx, &dto.FlowAlarmTriggerDTO{Name: "设备断联", FlowID: def.ID}); errCode(t, err) != enums.FlowAlarmTriggerNameExistsEnum.GetCode() {
		t.Fatalf("重名 code = %s", errCode(t, err))
	}
	if _, err := svc.Create(ctx, &dto.FlowAlarmTriggerDTO{
		Name: "坏类型", FlowID: def.ID, AlarmTypes: []string{"bogus"},
	}); errCode(t, err) != enums.FlowAlarmTriggerInvalidEnum.GetCode() {
		t.Fatalf("坏 alarmTypes code = %s", errCode(t, err))
	}
	if _, err := svc.Create(ctx, &dto.FlowAlarmTriggerDTO{
		Name: "坏目标", FlowID: def.ID, TargetTypes: []string{"bogus"},
	}); errCode(t, err) != enums.FlowAlarmTriggerInvalidEnum.GetCode() {
		t.Fatalf("坏 targetTypes code = %s", errCode(t, err))
	}
	if _, err := svc.Create(ctx, &dto.FlowAlarmTriggerDTO{Name: "无流程", FlowID: "missing"}); errCode(t, err) != enums.FlowDefNotExistsEnum.GetCode() {
		t.Fatalf("缺流程 code = %s", errCode(t, err))
	}
	if err := db.Model(&po.FlowDef{}).Where("id = ?", def.ID).Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, &dto.FlowAlarmTriggerDTO{Name: "停用流程", FlowID: def.ID}); errCode(t, err) != enums.FlowDefDisabledEnum.GetCode() {
		t.Fatalf("停用流程 code = %s", errCode(t, err))
	}
	if err := db.Model(&po.FlowDef{}).Where("id = ?", def.ID).Update("status", 1).Error; err != nil {
		t.Fatal(err)
	}

	// 最近触发信息在更新时保留；status 省略保持原状态。
	if err := db.Model(&po.FlowAlarmTrigger{}).Where("id = ?", got.ID).Updates(map[string]any{
		"last_run_id": "run-x", "last_fired_at_ms": int64(123), "status": 0,
	}).Error; err != nil {
		t.Fatal(err)
	}
	upd, err := svc.Update(ctx, &dto.UpdateFlowAlarmTriggerDTO{
		ID: got.ID,
		FlowAlarmTriggerDTO: dto.FlowAlarmTriggerDTO{
			Name: "改名触发", FlowID: def.ID, OnStatus: "cleared",
			AlarmTypes: []string{"recover"},
		},
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if upd.Name != "改名触发" || upd.OnStatus != "cleared" || upd.Status != 0 ||
		upd.LastRunID != "run-x" || upd.LastFiredAtMS != 123 {
		t.Fatalf("updated = %+v", upd)
	}
	if len(upd.AlarmTypes) != 1 || upd.AlarmTypes[0] != "recover" {
		t.Fatalf("updated alarmTypes = %+v", upd.AlarmTypes)
	}

	page, err := svc.Page(ctx, &dto.PageFlowAlarmTriggerDTO{Page: 1, Size: 10, Name: "改名"})
	if err != nil {
		t.Fatalf("Page: %v", err)
	}
	if page.Total != 1 || page.Records[0].ID != got.ID {
		t.Fatalf("page = %+v", page)
	}
	if _, err := svc.Get(ctx, "missing"); errCode(t, err) != enums.FlowAlarmTriggerNotExistsEnum.GetCode() {
		t.Fatalf("不存在 code = %s", errCode(t, err))
	}

	if err := svc.Delete(ctx, got.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := svc.Delete(ctx, got.ID); errCode(t, err) != enums.FlowAlarmTriggerNotExistsEnum.GetCode() {
		t.Fatalf("重复删除 code = %s", errCode(t, err))
	}
	if reloader.calls != 3 {
		t.Fatalf("reload calls = %d，期望 3", reloader.calls)
	}
}
