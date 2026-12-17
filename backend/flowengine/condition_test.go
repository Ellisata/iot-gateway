// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"encoding/json"
	"strings"
	"testing"

	"iot-gateway/model/po"
)

// ---------- 定义校验（condition） ----------

func TestParseDefinitionCondition(t *testing.T) {
	def, err := ParseDefinition([]byte(`{"steps":[
		{"id":"c","type":"condition","config":{"expr":"{{eq params.bin \"A\"}}"},"next":"t","elseNext":"f"},
		{"id":"t","type":"delay","config":{"durationMs":1},"next":"done"},
		{"id":"f","type":"delay","config":{"durationMs":1},"next":"done"},
		{"id":"done","type":"delay","config":{"durationMs":1}}
	]}`))
	if err != nil {
		t.Fatalf("ParseDefinition: %v", err)
	}
	var cfg ConditionConfig
	if err := json.Unmarshal(def.StepByID("c").Config, &cfg); err != nil || cfg.Expr != `{{eq params.bin "A"}}` {
		t.Fatalf("condition config = %+v (%v)", cfg, err)
	}
	if def.StepByID("c").ElseNext != "f" || def.StepByID("c").Next != "t" {
		t.Fatalf("branches = next %q elseNext %q", def.StepByID("c").Next, def.StepByID("c").ElseNext)
	}

	bad := []struct {
		name string
		raw  string
		want string
	}{
		{"缺 expr", `{"steps":[{"id":"c","type":"condition","config":{}}]}`, "缺少条件表达式"},
		{"模板语法错", `{"steps":[{"id":"c","type":"condition","config":{"expr":"{{eq params.bin"}}]}`, "模板不合法"},
		{"elseNext 指向不存在", `{"steps":[{"id":"c","type":"condition","config":{"expr":"true"},"elseNext":"ghost"}]}`, "不存在"},
		{"elseNext 指向自己", `{"steps":[{"id":"c","type":"condition","config":{"expr":"true"},"elseNext":"c"}]}`, "不能指向自己"},
		{"非 condition 设置 elseNext", `{"steps":[{"id":"d","type":"delay","config":{"durationMs":1},"elseNext":"x"},{"id":"x","type":"delay","config":{"durationMs":1}}]}`, "不能设置 elseNext"},
		{"elseNext 环", `{"steps":[{"id":"c","type":"condition","config":{"expr":"true"},"elseNext":"d"},{"id":"d","type":"delay","config":{"durationMs":1},"next":"c"}]}`, "循环引用"},
		{"fork 分支含 condition", `{"steps":[{"id":"f","type":"fork","config":{"branches":["c"],"join":"j"}},{"id":"c","type":"condition","config":{"expr":"true"},"next":"j"},{"id":"j","type":"join","config":{"forkId":"f"}}]}`, "不能包含 condition"},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseDefinition([]byte(tt.raw))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v，期望包含 %q", err, tt.want)
			}
		})
	}
}

func TestParseConditionResult(t *testing.T) {
	cases := []struct {
		in      string
		want    bool
		wantErr bool
	}{
		{"true", true, false},
		{" TRUE ", true, false},
		{"1", true, false},
		{"yes", true, false},
		{"false", false, false},
		{"0", false, false},
		{"no", false, false},
		{"", false, true},
		{"maybe", false, true},
	}
	for _, c := range cases {
		got, err := parseConditionResult(c.in)
		if (err != nil) != c.wantErr {
			t.Fatalf("parseConditionResult(%q) err = %v，wantErr=%v", c.in, err, c.wantErr)
		}
		if err == nil && got != c.want {
			t.Fatalf("parseConditionResult(%q) = %v，want %v", c.in, got, c.want)
		}
	}
}

// ---------- 引擎执行 ----------

const conditionFlow = `{"steps":[
	{"id":"c","type":"condition","config":{"expr":"{{eq params.bin \"A\"}}"},"next":"t","elseNext":"f"},
	{"id":"t","type":"script","config":{"script":"function run(ctx){ return { branch: 'true' } }"},"next":"done"},
	{"id":"f","type":"script","config":{"script":"function run(ctx){ return { branch: 'false' } }"},"next":"done"},
	{"id":"done","type":"script","config":{"script":"function run(ctx){ return { merged: true } }"}}
]}`

func TestEngineConditionBranches(t *testing.T) {
	db := newFlowTestDB(t)
	e := startFlowTestEngine(t, db, &fakeWriter{}, nil)

	// 条件为真：走 next（t），not-taken 的 f 不产生步骤记录，两路汇合到 done。
	submitRunParams(t, e, "run-cond-t", conditionFlow, `{"bin":"A"}`)
	waitRunStatus(t, db, "run-cond-t", po.FlowSucceeded)
	if got := stepStatus(t, db, "run-cond-t", "t"); got != po.FlowStepSucceeded {
		t.Fatalf("true 分支 t 状态 = %q", got)
	}
	if got := stepStatus(t, db, "run-cond-t", "f"); got != "" {
		t.Fatalf("false 分支 f 不应执行，状态 = %q", got)
	}
	if got := stepStatus(t, db, "run-cond-t", "done"); got != po.FlowStepSucceeded {
		t.Fatalf("汇合步骤 done 状态 = %q", got)
	}

	// 条件为假：走 elseNext（f）。
	submitRunParams(t, e, "run-cond-f", conditionFlow, `{"bin":"B"}`)
	waitRunStatus(t, db, "run-cond-f", po.FlowSucceeded)
	if got := stepStatus(t, db, "run-cond-f", "f"); got != po.FlowStepSucceeded {
		t.Fatalf("false 分支 f 状态 = %q", got)
	}
	if got := stepStatus(t, db, "run-cond-f", "t"); got != "" {
		t.Fatalf("true 分支 t 不应执行，状态 = %q", got)
	}

	var sr po.FlowStepRun
	if err := db.Where("run_id = ? AND step_id = ?", "run-cond-f", "c").First(&sr).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sr.OutputJSON, `"result":false`) {
		t.Fatalf("condition 输出 = %s", sr.OutputJSON)
	}
}

func TestEngineConditionElseEndAndStepsTemplate(t *testing.T) {
	db := newFlowTestDB(t)
	e := startFlowTestEngine(t, db, &fakeWriter{}, nil)

	// elseNext 为空：条件为假时流程直接成功结束（next 步骤不执行）。
	def := `{"steps":[
		{"id":"c","type":"condition","config":{"expr":"{{eq params.go \"yes\"}}"},"next":"after"},
		{"id":"after","type":"delay","config":{"durationMs":1}}
	]}`
	submitRunParams(t, e, "run-cond-end", def, `{"go":"no"}`)
	waitRunStatus(t, db, "run-cond-end", po.FlowSucceeded)
	if got := stepStatus(t, db, "run-cond-end", "after"); got != "" {
		t.Fatalf("next 步骤不应执行，状态 = %q", got)
	}

	// 条件表达式可引用已完成步骤输出（steps）。
	defSteps := `{"steps":[
		{"id":"first","type":"script","config":{"script":"function run(ctx){ return { pick: 'right' } }"},"next":"c"},
		{"id":"c","type":"condition","config":{"expr":"{{if eq steps.first.pick \"right\"}}true{{else}}false{{end}}"},"next":"r","elseNext":"w"},
		{"id":"r","type":"delay","config":{"durationMs":1}},
		{"id":"w","type":"delay","config":{"durationMs":1}}
	]}`
	submitRunParams(t, e, "run-cond-steps", defSteps, `{}`)
	waitRunStatus(t, db, "run-cond-steps", po.FlowSucceeded)
	if got := stepStatus(t, db, "run-cond-steps", "r"); got != po.FlowStepSucceeded {
		t.Fatalf("r 状态 = %q", got)
	}
	if got := stepStatus(t, db, "run-cond-steps", "w"); got != "" {
		t.Fatalf("w 不应执行，状态 = %q", got)
	}
}

func TestEngineConditionInvalidResultFails(t *testing.T) {
	db := newFlowTestDB(t)
	e := startFlowTestEngine(t, db, &fakeWriter{}, nil)

	def := `{"steps":[
		{"id":"c","type":"condition","config":{"expr":"{{params.bin}}"}}
	]}`
	submitRunParams(t, e, "run-cond-bad", def, `{"bin":"A"}`)
	waitRunStatus(t, db, "run-cond-bad", po.FlowFailed)
	var run po.FlowRun
	if err := db.Where("id = ?", "run-cond-bad").First(&run).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run.Message, "不是布尔值") {
		t.Fatalf("message = %q", run.Message)
	}

	// 缺失参数（missingkey=error）按步骤失败处理。
	defMissing := `{"steps":[
		{"id":"c","type":"condition","config":{"expr":"{{eq params.missing \"A\"}}"}}
	]}`
	submitRunParams(t, e, "run-cond-missing", defMissing, `{}`)
	waitRunStatus(t, db, "run-cond-missing", po.FlowFailed)
}
