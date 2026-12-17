// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package service

import (
	"context"
	"testing"

	"iot-gateway/enums"
	"iot-gateway/model/dto"
)

func TestFlowDefP4Validation(t *testing.T) {
	db := newFlowServiceTestDB(t)
	svc := NewFlowService(db, &fakeFlowEngine{})
	ctx := context.Background()

	child, err := svc.CreateDef(ctx, defDTO("P4 子流程", delayStep("d")))
	if err != nil {
		t.Fatalf("CreateDef child: %v", err)
	}

	// 合法：fork/join + for_each + action_goal。
	valid := defDTO("P4 主流程",
		map[string]any{"id": "f", "type": "fork", "config": map[string]any{
			"branches": []string{"a", "b"}, "join": "j",
		}},
		map[string]any{"id": "a", "type": "delay", "config": map[string]any{"durationMs": 10}, "next": "j"},
		map[string]any{"id": "b", "type": "delay", "config": map[string]any{"durationMs": 10}, "next": "j"},
		map[string]any{"id": "j", "type": "join", "config": map[string]any{"forkId": "f", "mode": "all"}, "next": "fe"},
		map[string]any{"id": "fe", "type": "for_each", "config": map[string]any{
			"flowId": child.ID, "items": []string{"x", "y"}, "parallel": 2,
		}, "next": "ag"},
		map[string]any{"id": "ag", "type": "action_goal", "config": map[string]any{
			"deviceId": "dev-plc1", "actionName": "/pick", "goal": map[string]any{"bin": "{{params.bin}}"},
		}},
	)
	if _, err := svc.CreateDef(ctx, valid); err != nil {
		t.Fatalf("CreateDef valid P4: %v", err)
	}

	// for_each 引用不存在的流程。
	badFE := defDTO("坏 for_each", map[string]any{
		"id": "fe", "type": "for_each", "config": map[string]any{"flowId": "missing", "items": []string{"a"}},
	})
	if _, err := svc.CreateDef(ctx, badFE); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("for_each 缺失 code = %s", errCode(t, err))
	}
	// action_goal 引用不存在的设备。
	badAG := defDTO("坏 action_goal", map[string]any{
		"id": "ag", "type": "action_goal", "config": map[string]any{"deviceId": "missing", "actionName": "/pick"},
	})
	if _, err := svc.CreateDef(ctx, badAG); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("action_goal 缺设备 code = %s", errCode(t, err))
	}

	// for_each 环：A → for_each B → for_each A。
	a, err := svc.CreateDef(ctx, defDTO("环A", delayStep("d")))
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.CreateDef(ctx, defDTO("环B", map[string]any{
		"id": "fe", "type": "for_each", "config": map[string]any{"flowId": a.ID, "items": []string{"x"}},
	}))
	if err != nil {
		t.Fatalf("CreateDef B: %v", err)
	}
	updA := defDTO("环A", map[string]any{
		"id": "fe", "type": "for_each", "config": map[string]any{"flowId": b.ID, "items": []string{"x"}},
	})
	if _, err := svc.UpdateDef(ctx, &dto.UpdateFlowDefDTO{ID: a.ID, FlowDefDTO: *updA}); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("for_each 环 code = %s", errCode(t, err))
	}
	// for_each 自引用。
	updB := defDTO("环B", map[string]any{
		"id": "fe", "type": "for_each", "config": map[string]any{"flowId": b.ID, "items": []string{"x"}},
	})
	if _, err := svc.UpdateDef(ctx, &dto.UpdateFlowDefDTO{ID: b.ID, FlowDefDTO: *updB}); errCode(t, err) != enums.FlowStepInvalidEnum.GetCode() {
		t.Fatalf("for_each 自引用 code = %s", errCode(t, err))
	}
}
