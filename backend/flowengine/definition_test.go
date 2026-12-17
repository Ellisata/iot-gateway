// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseDefinitionNormalizesConfigAndEdges(t *testing.T) {
	def, err := ParseDefinition([]byte(`{"steps":[
		{"id":"wait","name":"等加工完成","type":"delay","config":{"durationMs":100},"next":"load"},
		{"id":"load","type":"robot_task","config":{"taskDefId":"def-1"},"next":"allow","onFailure":"fault"},
		{"id":"allow","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"a1","value":"1"}]}},
		{"id":"fault","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"a2","value":"1"}]}}
	]}`))
	if err != nil {
		t.Fatalf("ParseDefinition: %v", err)
	}
	if len(def.Steps) != 4 {
		t.Fatalf("steps = %d", len(def.Steps))
	}
	if def.Steps[0].Next != "load" || def.Steps[1].Next != "allow" {
		t.Fatalf("next = %q / %q", def.Steps[0].Next, def.Steps[1].Next)
	}
	// 没有显式 next 的步骤（含失败分支）保持为空：成功后流程结束，不会被
	// 数组顺序串进主路径。
	if def.Steps[2].Next != "" || def.Steps[3].Next != "" {
		t.Fatalf("allow/fault 的 next = %q / %q，期望为空", def.Steps[2].Next, def.Steps[3].Next)
	}
	if def.Steps[1].OnFailure != "fault" {
		t.Fatalf("onFailure = %q", def.Steps[1].OnFailure)
	}
	// 配置归一化：delay 的 durationMs 保留。
	var cfg DelayConfig
	if err := json.Unmarshal(def.Steps[0].Config, &cfg); err != nil || cfg.DurationMS != 100 {
		t.Fatalf("delay config = %s (%v)", def.Steps[0].Config, err)
	}
}

func TestParseDefinitionRejectsInvalid(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"空定义", "", "不能为空"},
		{"无步骤", `{"steps":[]}`, "至少需要"},
		{"重复ID", `{"steps":[{"id":"a","type":"delay","config":{"durationMs":1}},{"id":"a","type":"delay","config":{"durationMs":1}}]}`, "重复"},
		{"ID非法", `{"steps":[{"id":"a b","type":"delay","config":{"durationMs":1}}]}`, "不合法"},
		{"未知类型", `{"steps":[{"id":"a","type":"shell","config":{}}]}`, "不支持"},
		{"延时非法", `{"steps":[{"id":"a","type":"delay","config":{"durationMs":0}}]}`, "durationMs"},
		{"机器人任务缺taskDef", `{"steps":[{"id":"a","type":"robot_task","config":{}}]}`, "taskDefId"},
		{"写点缺设备", `{"steps":[{"id":"a","type":"write_point","config":{"items":[{"deviceAddressId":"x","value":"1"}]}}]}`, "deviceId"},
		{"写点无项", `{"steps":[{"id":"a","type":"write_point","config":{"deviceId":"d","items":[]}}]}`, "至少需要"},
		{"写点重复", `{"steps":[{"id":"a","type":"write_point","config":{"deviceId":"d","items":[{"deviceAddressId":"x","value":"1"},{"deviceAddressId":"x","value":"2"}]}}]}`, "重复"},
		{"next不存在", `{"steps":[{"id":"a","type":"delay","config":{"durationMs":1},"next":"missing"}]}`, "不存在"},
		{"onFailure不存在", `{"steps":[{"id":"a","type":"delay","config":{"durationMs":1},"onFailure":"missing"}]}`, "不存在"},
		{"next自指", `{"steps":[{"id":"a","type":"delay","config":{"durationMs":1},"next":"a"}]}`, "自己"},
		{"循环", `{"steps":[{"id":"a","type":"delay","config":{"durationMs":1},"next":"b"},{"id":"b","type":"delay","config":{"durationMs":1},"next":"a"}]}`, "循环"},
		{"不可达", `{"steps":[{"id":"a","type":"delay","config":{"durationMs":1},"next":"c"},{"id":"b","type":"delay","config":{"durationMs":1}},{"id":"c","type":"delay","config":{"durationMs":1}}]}`, "不可达"},
		{"超时非法", `{"steps":[{"id":"a","type":"delay","config":{"durationMs":1},"timeoutMs":-1}]}`, "超时"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseDefinition([]byte(tt.raw))
			if err == nil {
				t.Fatal("期望报错，实际通过")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("错误 = %v，期望包含 %q", err, tt.want)
			}
		})
	}
}

func TestEffectiveTimeout(t *testing.T) {
	if got := EffectiveTimeout(&StepDef{Type: StepTypeDelay, Config: []byte(`{"durationMs":1000}`)}); got.Milliseconds() != 6000 {
		t.Errorf("delay 默认超时 = %v", got)
	}
	if got := EffectiveTimeout(&StepDef{Type: StepTypeWritePoint}); got.Milliseconds() != 15000 {
		t.Errorf("write_point 默认超时 = %v", got)
	}
	if got := EffectiveTimeout(&StepDef{Type: StepTypeRobotTask}); got != 0 {
		t.Errorf("robot_task 默认超时 = %v，期望 0", got)
	}
	if got := EffectiveTimeout(&StepDef{Type: StepTypeDelay, TimeoutMS: 500, Config: []byte(`{"durationMs":1000}`)}); got.Milliseconds() != 500 {
		t.Errorf("显式超时应优先 = %v", got)
	}
}
