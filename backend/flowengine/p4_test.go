// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"iot-gateway/model/po"
)

// ---------- 定义校验（P4） ----------

func TestParseDefinitionP4Steps(t *testing.T) {
	def, err := ParseDefinition([]byte(`{
		"steps":[
			{"id":"f","type":"fork","config":{"branches":["a","b"],"join":"j"}},
			{"id":"a","type":"delay","config":{"durationMs":10},"next":"j"},
			{"id":"b","type":"delay","config":{"durationMs":10},"next":"j"},
			{"id":"j","type":"join","config":{"forkId":"f","mode":"all"},"next":"fe"},
			{"id":"fe","type":"for_each","config":{"flowId":"child","items":["x","y"],"parallel":2,"params":{"k":"v"}},"next":"ag"},
			{"id":"ag","type":"action_goal","config":{"deviceId":"dev-r","actionName":"/pick","goal":{"bin":"{{params.bin}}"},"taskTimeoutMs":5000}}
		]}`))
	if err != nil {
		t.Fatalf("ParseDefinition: %v", err)
	}
	var fcfg ForkConfig
	if err := json.Unmarshal(def.StepByID("f").Config, &fcfg); err != nil || len(fcfg.Branches) != 2 || fcfg.Join != "j" {
		t.Fatalf("fork config = %s (%v)", def.StepByID("f").Config, err)
	}
	var jcfg JoinConfig
	if err := json.Unmarshal(def.StepByID("j").Config, &jcfg); err != nil || jcfg.ForkID != "f" || jcfg.Mode != JoinModeAll {
		t.Fatalf("join config = %s (%v)", def.StepByID("j").Config, err)
	}
	var fecfg ForEachConfig
	if err := json.Unmarshal(def.StepByID("fe").Config, &fecfg); err != nil || fecfg.FlowID != "child" || fecfg.Parallel != 2 {
		t.Fatalf("for_each config = %s (%v)", def.StepByID("fe").Config, err)
	}
	var agcfg ActionGoalConfig
	if err := json.Unmarshal(def.StepByID("ag").Config, &agcfg); err != nil || agcfg.DeviceID != "dev-r" || agcfg.ActionName != "/pick" {
		t.Fatalf("action_goal config = %s (%v)", def.StepByID("ag").Config, err)
	}

	bad := []struct {
		name string
		raw  string
		want string
	}{
		{"fork next 非空", `{"steps":[{"id":"f","type":"fork","next":"j","config":{"branches":["a"],"join":"j"}},{"id":"a","type":"delay","config":{"durationMs":1},"next":"j"},{"id":"j","type":"join","config":{"forkId":"f"}}]}`, "next 必须为空"},
		{"fork 缺 join", `{"steps":[{"id":"f","type":"fork","config":{"branches":["a"]}},{"id":"a","type":"delay","config":{"durationMs":1}}]}`, "缺少 join"},
		{"分支未到达 join", `{"steps":[{"id":"f","type":"fork","config":{"branches":["a","b"],"join":"j"}},{"id":"a","type":"delay","config":{"durationMs":1},"next":"j"},{"id":"b","type":"delay","config":{"durationMs":1}},{"id":"j","type":"join","config":{"forkId":"f"}}]}`, "未到达 join"},
		{"分支共享步骤", `{"steps":[{"id":"f","type":"fork","config":{"branches":["a","b"],"join":"j"}},{"id":"a","type":"delay","config":{"durationMs":1},"next":"c"},{"id":"b","type":"delay","config":{"durationMs":1},"next":"c"},{"id":"c","type":"delay","config":{"durationMs":1},"next":"j"},{"id":"j","type":"join","config":{"forkId":"f"}}]}`, "同时属于两个并行分支"},
		{"分支 onFailure", `{"steps":[{"id":"f","type":"fork","config":{"branches":["a"],"join":"j"}},{"id":"a","type":"delay","config":{"durationMs":1},"next":"j","onFailure":"z"},{"id":"z","type":"delay","config":{"durationMs":1}},{"id":"j","type":"join","config":{"forkId":"f"}}]}`, "不支持 onFailure"},
		{"join forkId 不一致", `{"steps":[{"id":"f","type":"fork","config":{"branches":["a"],"join":"j"}},{"id":"a","type":"delay","config":{"durationMs":1},"next":"j"},{"id":"j","type":"join","config":{"forkId":"other"}}]}`, "不一致"},
		{"join 未被引用", `{"steps":[{"id":"j","type":"join","config":{"forkId":"f"}}]}`, "没有被任何 fork"},
		{"for_each 缺 items", `{"steps":[{"id":"fe","type":"for_each","config":{"flowId":"c"}}]}`, "缺少 items"},
		{"for_each 空 items", `{"steps":[{"id":"fe","type":"for_each","config":{"flowId":"c","items":[]}}]}`, "不能为空数组"},
		{"for_each parallel 超限", `{"steps":[{"id":"fe","type":"for_each","config":{"flowId":"c","items":["a"],"parallel":9}}]}`, "parallel"},
		{"action_goal 缺设备", `{"steps":[{"id":"ag","type":"action_goal","config":{"actionName":"/pick"}}]}`, "deviceId"},
		{"action_goal 缺动作", `{"steps":[{"id":"ag","type":"action_goal","config":{"deviceId":"d"}}]}`, "actionName"},
		{"action_goal goal 非对象", `{"steps":[{"id":"ag","type":"action_goal","config":{"deviceId":"d","actionName":"/a","goal":[]}}]}`, "JSON 对象"},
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

// ---------- fork / join ----------

const forkAllFlow = `{"steps":[
	{"id":"f","type":"fork","config":{"branches":["a","b"],"join":"j"}},
	{"id":"a","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"a1","value":"A-{{params.tag}}"}]},"next":"j"},
	{"id":"b","type":"delay","config":{"durationMs":40},"next":"b2"},
	{"id":"b2","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"a2","value":"B"}]},"next":"j"},
	{"id":"j","type":"join","config":{"forkId":"f","mode":"all"},"next":"after"},
	{"id":"after","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"a3","value":"{{steps.a.count}}"}]}}
]}`

func TestEngineForkJoinAllSuccess(t *testing.T) {
	db := newFlowTestDB(t)
	w := &fakeWriter{}
	e := startFlowTestEngine(t, db, w, nil)
	submitRunParams(t, e, "run-fork", forkAllFlow, `{"tag":"X"}`)
	waitRunStatus(t, db, "run-fork", po.FlowSucceeded)

	reqs := w.requests()
	if len(reqs) != 3 {
		t.Fatalf("写点次数 = %d，期望 3", len(reqs))
	}
	seen := map[string]string{}
	for _, r := range reqs {
		seen[r.Items[0].DeviceAddressID] = r.Items[0].Value
	}
	if seen["a1"] != "A-X" || seen["a2"] != "B" || seen["a3"] != "1" {
		t.Fatalf("写点内容 = %+v", seen)
	}
	// 主路径 after 必须在两条分支都完成之后执行。
	last := reqs[len(reqs)-1]
	if last.Items[0].DeviceAddressID != "a3" {
		t.Fatalf("最后一步应为 after，实际 %s", last.Items[0].DeviceAddressID)
	}

	var srA, srB, srJ po.FlowStepRun
	_ = db.Where("run_id = ? AND step_id = ?", "run-fork", "a").First(&srA).Error
	_ = db.Where("run_id = ? AND step_id = ?", "run-fork", "b").First(&srB).Error
	_ = db.Where("run_id = ? AND step_id = ?", "run-fork", "j").First(&srJ).Error
	if srA.BranchID != "f#0" || srB.BranchID != "f#1" || srJ.BranchID != "" {
		t.Fatalf("branchId = %q / %q / %q", srA.BranchID, srB.BranchID, srJ.BranchID)
	}
	if srJ.Status != po.FlowStepSucceeded || !strings.Contains(srJ.OutputJSON, `"succeeded":2`) {
		t.Fatalf("join = %q / %s", srJ.Status, srJ.OutputJSON)
	}
	if got := stepStatus(t, db, "run-fork", "f"); got != po.FlowStepSucceeded {
		t.Fatalf("fork 状态 = %q", got)
	}
}

func TestEngineForkJoinAllFailureCancelsSibling(t *testing.T) {
	db := newFlowTestDB(t)
	w := &fakeWriter{failAddr: "bad"}
	rt := newFakeRobotTasks(po.RobotTaskSucceeded)
	rt.neverDone = true
	e := startFlowTestEngine(t, db, w, rt)
	def := `{"steps":[
		{"id":"f","type":"fork","config":{"branches":["a","b"],"join":"j"}},
		{"id":"a","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"bad","value":"1"}]},"next":"j"},
		{"id":"b","type":"robot_task","config":{"taskDefId":"def-1"},"next":"j"},
		{"id":"j","type":"join","config":{"forkId":"f","mode":"all"},"onFailure":"fault"},
		{"id":"fault","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"a1","value":"fault"}]}}
	]}`
	submitRun(t, e, "run-fork-fail", def)
	waitRunStatus(t, db, "run-fork-fail", po.FlowFailed)

	if got := stepStatus(t, db, "run-fork-fail", "j"); got != po.FlowStepFailed {
		t.Fatalf("join 状态 = %q，期望 FAILED", got)
	}
	if got := stepStatus(t, db, "run-fork-fail", "b"); got != po.FlowStepCancelled {
		t.Fatalf("兄弟分支 b 状态 = %q，期望 CANCELLED", got)
	}
	waitRobotCancelled(t, rt, 1)
	cancelled := rt.cancelledIDs()
	if len(cancelled) != 1 || cancelled[0] != "rt-1" {
		t.Fatalf("机器人任务取消 = %v，期望 [rt-1]", cancelled)
	}
	reqs := w.requests()
	// fakeWriter 会记录被拒绝的下发：第 1 次是分支 a 的失败写点，第 2 次是失败分支。
	if len(reqs) != 2 || reqs[0].Items[0].DeviceAddressID != "bad" ||
		reqs[1].Items[0].DeviceAddressID != "a1" || reqs[1].Items[0].Value != "fault" {
		t.Fatalf("应执行失败分支 fault：%+v", reqs)
	}
	var run po.FlowRun
	if err := db.Where("id = ?", "run-fork-fail").First(&run).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run.Message, "并行分支执行失败") {
		t.Fatalf("失败原因 = %q", run.Message)
	}
}

func TestEngineForkJoinAnyMode(t *testing.T) {
	t.Run("任一分支成功即继续并取消其余分支", func(t *testing.T) {
		db := newFlowTestDB(t)
		w := &fakeWriter{}
		rt := newFakeRobotTasks(po.RobotTaskSucceeded)
		rt.neverDone = true
		e := startFlowTestEngine(t, db, w, rt)
		def := `{"steps":[
			{"id":"f","type":"fork","config":{"branches":["a","b"],"join":"j"}},
			{"id":"a","type":"robot_task","config":{"taskDefId":"def-1"},"next":"j"},
			{"id":"b","type":"delay","config":{"durationMs":10},"next":"j"},
			{"id":"j","type":"join","config":{"forkId":"f","mode":"any"},"next":"after"},
			{"id":"after","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"a1","value":"done"}]}}
		]}`
		submitRun(t, e, "run-any", def)
		waitRunStatus(t, db, "run-any", po.FlowSucceeded)

		waitRobotCancelled(t, rt, 1)
		cancelled := rt.cancelledIDs()
		if len(cancelled) != 1 || cancelled[0] != "rt-1" {
			t.Fatalf("未取消慢分支机器人任务：%v", cancelled)
		}
		if got := stepStatus(t, db, "run-any", "a"); got != po.FlowStepCancelled {
			t.Fatalf("慢分支 a 状态 = %q，期望 CANCELLED", got)
		}
		var srJ po.FlowStepRun
		_ = db.Where("run_id = ? AND step_id = ?", "run-any", "j").First(&srJ).Error
		if srJ.Status != po.FlowStepSucceeded || !strings.Contains(srJ.OutputJSON, `"succeeded":1`) {
			t.Fatalf("join = %q / %s", srJ.Status, srJ.OutputJSON)
		}
		reqs := w.requests()
		if len(reqs) != 1 || reqs[0].Items[0].Value != "done" {
			t.Fatalf("后续步骤未执行：%+v", reqs)
		}
	})

	t.Run("全部分支失败则 join 失败", func(t *testing.T) {
		db := newFlowTestDB(t)
		w := &fakeWriter{failAddr: "bad"}
		e := startFlowTestEngine(t, db, w, nil)
		def := `{"steps":[
			{"id":"f","type":"fork","config":{"branches":["a","b"],"join":"j"}},
			{"id":"a","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"bad","value":"1"}]},"next":"j"},
			{"id":"b","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"bad","value":"2"}]},"next":"j"},
			{"id":"j","type":"join","config":{"forkId":"f","mode":"any"}}
		]}`
		submitRun(t, e, "run-any-fail", def)
		waitRunStatus(t, db, "run-any-fail", po.FlowFailed)
		if got := stepStatus(t, db, "run-any-fail", "j"); got != po.FlowStepFailed {
			t.Fatalf("join 状态 = %q", got)
		}
	})
}

// ---------- for_each ----------

func forEachFlow(itemsJSON string, parallel int, continueOnError bool) string {
	cfg := map[string]any{
		"flowId":          "child-flow",
		"items":           json.RawMessage(itemsJSON),
		"params":          map[string]any{"tag": "T", "first": "{{params.prefix}}"},
		"parallel":        parallel,
		"continueOnError": continueOnError,
	}
	raw, _ := json.Marshal(cfg)
	return `{"steps":[
		{"id":"fe","type":"for_each","config":` + string(raw) + `,"next":"after"},
		{"id":"after","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"a1","value":"{{steps.fe.succeeded}}"}]}}
	]}`
}

func TestEngineForEachParallelAndOutputs(t *testing.T) {
	db := newFlowTestDB(t)
	seedWaitAddress(t, db)
	w := &fakeWriter{}
	launcher := &childCreatingLauncher{db: db}
	e := startFlowTestEngine(t, db, w, nil)
	e.BindScheduleLauncher(launcher)

	def := forEachFlow(`"{{json params.bins}}"`, 2, false)
	submitRunParams(t, e, "run-fe", def, `{"bins":["A","B","C"],"prefix":"P"}`)

	// parallel=2：先只启动前两个迭代。
	waitChildCount(t, launcher, 2)
	time.Sleep(80 * time.Millisecond)
	if n := launcher.count(); n != 2 {
		t.Fatalf("parallel=2 时启动了 %d 个子流程", n)
	}
	first := launcher.at(0)
	if first.flowID != "child-flow" || first.source != "for_each" || first.params["item"] != "A" ||
		first.params["index"] != float64(0) && first.params["index"] != int(0) ||
		first.params["tag"] != "T" || first.params["first"] != "P" {
		t.Fatalf("子流程参数 = %+v", first)
	}
	if first.params["total"] != float64(3) && first.params["total"] != int(3) {
		t.Fatalf("total = %#v", first.params["total"])
	}

	// 完成前两个子流程，触发第三个。
	if err := db.Model(&po.FlowRun{}).Where("id = ?", "child-1").Updates(map[string]any{
		"status": po.FlowSucceeded, "context_json": `{"steps":{"out":"A-done"}}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	waitChildCount(t, launcher, 3)
	second := launcher.at(1)
	if second.params["item"] != "B" {
		t.Fatalf("第二个子流程 item = %v", second.params["item"])
	}
	if err := db.Model(&po.FlowRun{}).Where("id = ?", "child-3").Updates(map[string]any{
		"status": po.FlowSucceeded, "context_json": `{"steps":{"out":"C-done"}}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	// child-2 仍需完成。
	if err := db.Model(&po.FlowRun{}).Where("id = ?", "child-2").Updates(map[string]any{
		"status": po.FlowSucceeded, "context_json": `{"steps":{"out":"B-done"}}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, db, "run-fe", po.FlowSucceeded)

	// after 步骤引用 for_each 输出的 succeeded 计数。
	reqs := w.requests()
	if len(reqs) != 1 || reqs[0].Items[0].Value != "3" {
		t.Fatalf("after 写点 = %+v", reqs)
	}
	var sr po.FlowStepRun
	if err := db.Where("run_id = ? AND step_id = ?", "run-fe", "fe").First(&sr).Error; err != nil {
		t.Fatal(err)
	}
	var out struct {
		Total     int `json:"total"`
		Succeeded int `json:"succeeded"`
		Failed    int `json:"failed"`
		Results   []struct {
			Index     int            `json:"index"`
			FlowRunID string         `json:"flowRunId"`
			Status    string         `json:"status"`
			Steps     map[string]any `json:"steps"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(sr.OutputJSON), &out); err != nil {
		t.Fatalf("for_each 输出 = %s (%v)", sr.OutputJSON, err)
	}
	if out.Total != 3 || out.Succeeded != 3 || out.Failed != 0 || len(out.Results) != 3 {
		t.Fatalf("for_each 汇总 = %+v", out)
	}
	if out.Results[0].Steps["out"] != "A-done" || out.Results[1].Steps["out"] != "B-done" || out.Results[2].Steps["out"] != "C-done" {
		t.Fatalf("for_each results = %+v", out.Results)
	}
}

func TestEngineForEachFailureModes(t *testing.T) {
	t.Run("默认任一失败步骤失败", func(t *testing.T) {
		db := newFlowTestDB(t)
		seedWaitAddress(t, db)
		launcher := &childCreatingLauncher{db: db}
		e := startFlowTestEngine(t, db, &fakeWriter{}, nil)
		e.BindScheduleLauncher(launcher)
		submitRunParams(t, e, "run-fe-fail", forEachFlow(`["A","B"]`, 2, false), `{"prefix":"P"}`)
		waitChildCount(t, launcher, 2)
		if err := db.Model(&po.FlowRun{}).Where("id = ?", "child-1").Updates(map[string]any{
			"status": po.FlowFailed, "failure_reason": "迭代炸了",
		}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&po.FlowRun{}).Where("id = ?", "child-2").Updates(map[string]any{
			"status": po.FlowSucceeded, "context_json": `{"steps":{}}`,
		}).Error; err != nil {
			t.Fatal(err)
		}
		waitRunStatus(t, db, "run-fe-fail", po.FlowFailed)
		var sr po.FlowStepRun
		_ = db.Where("run_id = ? AND step_id = ?", "run-fe-fail", "fe").First(&sr).Error
		if sr.Status != po.FlowStepFailed || !strings.Contains(sr.Message, "迭代炸了") {
			t.Fatalf("for_each 失败信息 = %q / %q", sr.Status, sr.Message)
		}
	})

	t.Run("continueOnError 串行继续并汇总失败", func(t *testing.T) {
		db := newFlowTestDB(t)
		seedWaitAddress(t, db)
		launcher := &childCreatingLauncher{db: db}
		e := startFlowTestEngine(t, db, &fakeWriter{}, nil)
		e.BindScheduleLauncher(launcher)
		submitRunParams(t, e, "run-fe-cont", forEachFlow(`["A","B"]`, 1, true), `{"prefix":"P"}`)
		waitChildCount(t, launcher, 1)
		if err := db.Model(&po.FlowRun{}).Where("id = ?", "child-1").Updates(map[string]any{
			"status": po.FlowFailed, "failure_reason": "第一项失败",
		}).Error; err != nil {
			t.Fatal(err)
		}
		waitChildCount(t, launcher, 2)
		if err := db.Model(&po.FlowRun{}).Where("id = ?", "child-2").Updates(map[string]any{
			"status": po.FlowSucceeded, "context_json": `{"steps":{"out":"B"}}`,
		}).Error; err != nil {
			t.Fatal(err)
		}
		waitRunStatus(t, db, "run-fe-cont", po.FlowSucceeded)
		var sr po.FlowStepRun
		_ = db.Where("run_id = ? AND step_id = ?", "run-fe-cont", "fe").First(&sr).Error
		if !strings.Contains(sr.OutputJSON, `"succeeded":1`) || !strings.Contains(sr.OutputJSON, `"failed":1`) ||
			!strings.Contains(sr.OutputJSON, "第一项失败") {
			t.Fatalf("for_each 输出 = %s", sr.OutputJSON)
		}
	})
}

// ---------- action_goal ----------

func TestEngineActionGoalStep(t *testing.T) {
	db := newFlowTestDB(t)
	rt := &fakeGoalRobotTasks{}
	e := startFlowTestEngine(t, db, &fakeWriter{}, rt)
	def := `{"steps":[
		{"id":"act","name":"抓取","type":"action_goal","config":{
			"deviceId":"dev-robot","actionName":"/pick",
			"goal":{"bin":"{{params.bin}}","slot":2},
			"taskTimeoutMs":5000
		}}
	]}`
	submitRunParams(t, e, "run-act", def, `{"bin":"B7"}`)
	waitRunStatus(t, db, "run-act", po.FlowSucceeded)

	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.reqs) != 1 {
		t.Fatalf("动作请求数 = %d", len(rt.reqs))
	}
	req := rt.reqs[0]
	if req.TaskName != "抓取" || req.TargetDeviceID != "dev-robot" || req.ActionName != "/pick" || req.TimeoutMS != 5000 {
		t.Fatalf("动作请求 = %+v", req)
	}
	var goal map[string]any
	if err := json.Unmarshal(req.Goal, &goal); err != nil {
		t.Fatalf("goal = %s (%v)", req.Goal, err)
	}
	if goal["bin"] != "B7" || goal["slot"] != float64(2) {
		t.Fatalf("goal = %+v", goal)
	}
	var run po.FlowRun
	if err := db.Where("id = ?", "run-act").First(&run).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run.ContextJSON, `"robotTaskRunId":"rt-goal"`) || !strings.Contains(run.ContextJSON, `"goalId":"g-1"`) {
		t.Fatalf("action_goal 输出未写入上下文: %s", run.ContextJSON)
	}
}

func TestResolveForEachItems(t *testing.T) {
	data := map[string]any{
		"params": map[string]any{"bins": []any{"A", "B"}, "label": "X"},
		"steps":  map[string]any{},
		"run":    map[string]any{},
	}
	// 字符串模板经 json 函数输出 JSON 数组文本。
	arr, err := resolveForEachItems(json.RawMessage(`"{{json params.bins}}"`), data)
	if err != nil || len(arr) != 2 || arr[0] != "A" || arr[1] != "B" {
		t.Fatalf("items 模板 = %v (%v)", arr, err)
	}
	// 数组内字符串模板逐项渲染。
	arr, err = resolveForEachItems(json.RawMessage(`["{{params.label}}-1", "{{params.label}}-2"]`), data)
	if err != nil || len(arr) != 2 || arr[0] != "X-1" || arr[1] != "X-2" {
		t.Fatalf("数组模板 = %v (%v)", arr, err)
	}
	if _, err := resolveForEachItems(json.RawMessage(`"not-json"`), data); err == nil {
		t.Fatal("非法数组文本应报错")
	}
}

func waitRobotCancelled(t *testing.T, rt *fakeRobotTasks, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(rt.cancelledIDs()) >= want {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("等待机器人任务取消数 %d 超时", want)
}
