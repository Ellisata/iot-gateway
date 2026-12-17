// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"context"
	"testing"

	"iot-gateway/enums"
	"iot-gateway/model/dto"
	"iot-gateway/model/po"
)

type fakeScheduleReloader struct{ calls int }

func (f *fakeScheduleReloader) RefreshSchedules() { f.calls++ }

func TestFlowScheduleCRUD(t *testing.T) {
	db := newFlowServiceTestDB(t)
	flowSvc := NewFlowService(db, &fakeFlowEngine{})
	ctx := context.Background()
	def, err := flowSvc.CreateDef(ctx, validFlowDefDTO())
	if err != nil {
		t.Fatal(err)
	}
	reloader := &fakeScheduleReloader{}
	svc := NewFlowScheduleService(db, reloader)

	got, err := svc.Create(ctx, &dto.FlowScheduleDTO{
		Name: "每5分钟", FlowID: def.ID, CronExpr: "*/5 * * * *",
		Params: map[string]any{"x": float64(1)},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got.ID == "" || got.Status != 1 || got.FlowName != def.Name || got.NextFireAtMS == 0 {
		t.Fatalf("created = %+v", got)
	}
	if reloader.calls != 1 {
		t.Fatalf("reload calls = %d，期望 1", reloader.calls)
	}

	// 重名、非法 cron、流程不存在或未启用。
	if _, err := svc.Create(ctx, &dto.FlowScheduleDTO{
		Name: "每5分钟", FlowID: def.ID, CronExpr: "*/5 * * * *",
	}); errCode(t, err) != enums.FlowScheduleNameExistsEnum.GetCode() {
		t.Fatalf("重名 code = %s", errCode(t, err))
	}
	if _, err := svc.Create(ctx, &dto.FlowScheduleDTO{
		Name: "坏表达式", FlowID: def.ID, CronExpr: "61 * * * *",
	}); errCode(t, err) != enums.FlowScheduleInvalidEnum.GetCode() {
		t.Fatalf("坏 cron code = %s", errCode(t, err))
	}
	if _, err := svc.Create(ctx, &dto.FlowScheduleDTO{
		Name: "无流程", FlowID: "missing", CronExpr: "* * * * *",
	}); errCode(t, err) != enums.FlowDefNotExistsEnum.GetCode() {
		t.Fatalf("缺流程 code = %s", errCode(t, err))
	}
	if err := db.Model(&po.FlowDef{}).Where("id = ?", def.ID).Update("status", 0).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, &dto.FlowScheduleDTO{
		Name: "停用流程", FlowID: def.ID, CronExpr: "* * * * *",
	}); errCode(t, err) != enums.FlowDefDisabledEnum.GetCode() {
		t.Fatalf("停用流程 code = %s", errCode(t, err))
	}
	if err := db.Model(&po.FlowDef{}).Where("id = ?", def.ID).Update("status", 1).Error; err != nil {
		t.Fatal(err)
	}

	// 最近触发信息在更新时保留；status 省略保持原状态。
	if err := db.Model(&po.FlowSchedule{}).Where("id = ?", got.ID).Updates(map[string]any{
		"last_run_id": "run-x", "last_fired_at_ms": int64(123), "status": 0,
	}).Error; err != nil {
		t.Fatal(err)
	}
	upd, err := svc.Update(ctx, &dto.UpdateFlowScheduleDTO{
		ID: got.ID,
		FlowScheduleDTO: dto.FlowScheduleDTO{
			Name: "改名调度", FlowID: def.ID, CronExpr: "0 8 * * *",
		},
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if upd.Name != "改名调度" || upd.CronExpr != "0 8 * * *" || upd.Status != 0 ||
		upd.LastRunID != "run-x" || upd.LastFiredAtMS != 123 {
		t.Fatalf("updated = %+v", upd)
	}
	// 停用时 nextFireAtMs 为 0。
	if upd.NextFireAtMS != 0 {
		t.Fatalf("停用调度 nextFireAtMs = %d，期望 0", upd.NextFireAtMS)
	}

	page, err := svc.Page(ctx, &dto.PageFlowScheduleDTO{Page: 1, Size: 10, Name: "改名"})
	if err != nil {
		t.Fatalf("Page: %v", err)
	}
	if page.Total != 1 || page.Records[0].ID != got.ID {
		t.Fatalf("page = %+v", page)
	}
	if _, err := svc.Get(ctx, "missing"); errCode(t, err) != enums.FlowScheduleNotExistsEnum.GetCode() {
		t.Fatalf("不存在 code = %s", errCode(t, err))
	}

	if err := svc.Delete(ctx, got.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := svc.Delete(ctx, got.ID); errCode(t, err) != enums.FlowScheduleNotExistsEnum.GetCode() {
		t.Fatalf("重复删除 code = %s", errCode(t, err))
	}
	if reloader.calls != 3 {
		t.Fatalf("reload calls = %d，期望 3（Create/Update/Delete 各一次）", reloader.calls)
	}
}
