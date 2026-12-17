// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package triggerrule

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"iot-gateway/model/po"
)

type fakeFlowLauncher struct {
	mu       sync.Mutex
	flows    []string
	params   []map[string]any
	sources  []string
	operator string
	err      error
}

func (f *fakeFlowLauncher) StartFlow(_ context.Context, flowID string, params map[string]any,
	source, operator string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", f.err
	}
	f.flows = append(f.flows, flowID)
	f.params = append(f.params, params)
	f.sources = append(f.sources, source)
	f.operator = operator
	return "run-123", nil
}

func (f *fakeFlowLauncher) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.flows)
}

func newFlowRuleDB(t *testing.T) *po.TriggerRule {
	t.Helper()
	return &po.TriggerRule{
		ID:               "rf",
		Code:             "rule-flow",
		Name:             "rule-flow",
		Status:           1,
		ActionType:       po.TriggerActionFlow,
		FlowID:           "flow-1",
		ActionAddressIDs: "[]",
		ConditionsJSON:   `{"groups":[{"conditions":[{"addressId":"a1","op":"gt","values":["10"]}]}]}`,
		TimeoutMs:        2000,
		CreatedAt:        time.Now().Format("2006-01-02 15:04:05"),
		UpdatedAt:        time.Now().Format("2006-01-02 15:04:05"),
	}
}

func TestEngineFlowActionStartsFlow(t *testing.T) {
	db := newTriggerTestDB(t)
	if err := db.Create(newFlowRuleDB(t)).Error; err != nil {
		t.Fatal(err)
	}

	e := NewEngine(db, &fakePusher{ok: true})
	e.BindCollector(&fakeReader{})
	launcher := &fakeFlowLauncher{}
	e.BindFlowLauncher(launcher)
	if err := e.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(e.Stop)

	fire(e)
	recs := waitRecords(t, db, 1)
	if recs[0].Status != StatusSuccess {
		t.Fatalf("触发记录状态 = %q (%s)，期望 success", recs[0].Status, recs[0].Error)
	}
	if !strings.Contains(recs[0].ActionResultJSON, `"flowRunId":"run-123"`) ||
		!strings.Contains(recs[0].ActionResultJSON, `"flowId":"flow-1"`) {
		t.Fatalf("action_result_json = %s", recs[0].ActionResultJSON)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && launcher.calls() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	launcher.mu.Lock()
	defer launcher.mu.Unlock()
	if len(launcher.flows) != 1 || launcher.flows[0] != "flow-1" {
		t.Fatalf("启动的流程 = %v", launcher.flows)
	}
	if launcher.sources[0] != "trigger" || launcher.operator != "rule-flow" {
		t.Fatalf("来源/操作人 = %q / %q", launcher.sources[0], launcher.operator)
	}
	if launcher.params[0]["ruleId"] != "rf" || launcher.params[0]["ruleCode"] != "rule-flow" {
		t.Fatalf("触发参数 = %+v", launcher.params[0])
	}
	// 条件快照随流程参数传入：扁平条件列表 + 点位 ID/名称到值的映射。
	conds, ok := launcher.params[0]["conditions"].([]map[string]any)
	if !ok || len(conds) != 1 || conds[0]["value"] != "20" || conds[0]["addressId"] != "a1" {
		t.Fatalf("conditions 参数 = %#v", launcher.params[0]["conditions"])
	}
	values, ok := launcher.params[0]["values"].(map[string]string)
	if !ok || values["a1"] != "20" {
		t.Fatalf("values 参数 = %#v", launcher.params[0]["values"])
	}
}

func TestEngineFlowActionFailureIsRecorded(t *testing.T) {
	db := newTriggerTestDB(t)
	if err := db.Create(newFlowRuleDB(t)).Error; err != nil {
		t.Fatal(err)
	}
	e := NewEngine(db, &fakePusher{ok: true})
	e.BindCollector(&fakeReader{})
	e.BindFlowLauncher(&fakeFlowLauncher{err: errors.New("流程未启用")})
	if err := e.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(e.Stop)

	fire(e)
	recs := waitRecords(t, db, 1)
	if recs[0].Status != StatusActionFailed {
		t.Fatalf("触发记录状态 = %q，期望 %s", recs[0].Status, StatusActionFailed)
	}
	if !strings.Contains(recs[0].Error, "流程未启用") {
		t.Fatalf("错误 = %q", recs[0].Error)
	}
}

func TestEngineSkipsFlowRuleWithoutFlowID(t *testing.T) {
	db := newTriggerTestDB(t)
	rule := newFlowRuleDB(t)
	rule.FlowID = ""
	if err := db.Create(rule).Error; err != nil {
		t.Fatal(err)
	}
	e := NewEngine(db, &fakePusher{ok: true})
	e.BindCollector(&fakeReader{})
	launcher := &fakeFlowLauncher{}
	e.BindFlowLauncher(launcher)
	if err := e.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(e.Stop)

	fire(e)
	time.Sleep(80 * time.Millisecond)
	if launcher.calls() != 0 {
		t.Fatalf("缺少 flow_id 的规则不应触发，calls = %d", launcher.calls())
	}
}
