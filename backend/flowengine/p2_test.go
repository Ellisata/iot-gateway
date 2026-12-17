// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/Ellisata/iot-gateway-sdk/driver"

	"iot-gateway/collector"
	"iot-gateway/model/po"
)

// ---------- 定义校验（P2） ----------

func TestParseDefinitionP2StepsAndResources(t *testing.T) {
	def, err := ParseDefinition([]byte(`{
		"resources":["robot-a","cnc-1"],
		"resourcePolicy":"reject",
		"steps":[
			{"id":"w","type":"wait_point","config":{"conditions":{"groups":[{"conditions":[{"addressId":"a1","op":"eq","values":["1"]}]}]}},"next":"s"},
			{"id":"s","type":"script","config":{"script":"function run(ctx){ return 1 }"}}
		]}`))
	if err != nil {
		t.Fatalf("ParseDefinition: %v", err)
	}
	if len(def.Resources) != 2 || def.ResourcePolicy != ResourcePolicyReject {
		t.Fatalf("resources = %v / %q", def.Resources, def.ResourcePolicy)
	}
	var wcfg WaitPointConfig
	if err := json.Unmarshal(def.Steps[0].Config, &wcfg); err != nil || len(wcfg.Conditions.Groups) != 1 {
		t.Fatalf("wait_point config = %s (%v)", def.Steps[0].Config, err)
	}
	var scfg ScriptConfig
	if err := json.Unmarshal(def.Steps[1].Config, &scfg); err != nil || !strings.Contains(scfg.Script, "function run") {
		t.Fatalf("script config = %s (%v)", def.Steps[1].Config, err)
	}

	// 默认策略归一化为 queue。
	def2, err := ParseDefinition([]byte(`{"resources":["r1"],"steps":[{"id":"d","type":"delay","config":{"durationMs":1}}]}`))
	if err != nil {
		t.Fatalf("ParseDefinition default policy: %v", err)
	}
	if def2.ResourcePolicy != ResourcePolicyQueue {
		t.Fatalf("默认 resourcePolicy = %q", def2.ResourcePolicy)
	}

	bad := []struct {
		name string
		raw  string
		want string
	}{
		{"wait 缺条件", `{"steps":[{"id":"a","type":"wait_point","config":{}}]}`, "等待条件"},
		{"wait 无条件组", `{"steps":[{"id":"a","type":"wait_point","config":{"conditions":{"groups":[]}}}]}`, "至少需要"},
		{"script 空", `{"steps":[{"id":"a","type":"script","config":{"script":"  "}}]}`, "脚本不能为空"},
		{"资源重复", `{"resources":["a","a"],"steps":[{"id":"s","type":"delay","config":{"durationMs":1}}]}`, "重复"},
		{"资源名非法", `{"resources":["bad name"],"steps":[{"id":"s","type":"delay","config":{"durationMs":1}}]}`, "不合法"},
		{"资源策略非法", `{"resources":["a"],"resourcePolicy":"drop","steps":[{"id":"s","type":"delay","config":{"durationMs":1}}]}`, "resourcePolicy"},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseDefinition([]byte(tt.raw))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v，期望包含 %q", err, tt.want)
			}
		})
	}
	if got := EffectiveTimeout(&StepDef{Type: StepTypeWaitPoint}); got != 5*time.Minute {
		t.Errorf("wait_point 默认超时 = %v", got)
	}
	if got := EffectiveTimeout(&StepDef{Type: StepTypeScript}); got != 2*time.Second {
		t.Errorf("script 默认超时 = %v", got)
	}
}

// ---------- wait_point ----------

func seedWaitAddress(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Create(&po.DeviceAddress{
		ID: "a1", DeviceID: "dev1", Name: "完成位", DataType: "bool",
		RwPermission: "R", ScanFrequency: 1000, Status: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func waitWaiterCount(t *testing.T, e *Engine, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		e.waitMu.Lock()
		n := len(e.waiters)
		e.waitMu.Unlock()
		if n == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待 wait_point 注册数 = %d 超时", want)
}

const waitPointFlow = `{"steps":[
	{"id":"wait","type":"wait_point","config":{"conditions":{"groups":[{"conditions":[{"addressId":"a1","op":"eq","values":["1"]}]}]}},"next":"after"},
	{"id":"after","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"allow-1","value":"1"}]}}
]}`

func TestEngineWaitPointCompletesOnMatchingRecord(t *testing.T) {
	db := newFlowTestDB(t)
	seedWaitAddress(t, db)
	w := &fakeWriter{}
	e := startFlowTestEngine(t, db, w, nil)
	submitRun(t, e, "run-wait", waitPointFlow)
	waitWaiterCount(t, e, 1)

	// 条件不满足：保持 RUNNING。
	e.PushRecords([]collector.CollectedRecord{{DeviceAddressID: "a1", Value: "0", Kind: "bool", Quality: driver.QualityGood}})
	time.Sleep(80 * time.Millisecond)
	if got := runStatus(t, db, "run-wait"); got != po.FlowRunning {
		t.Fatalf("条件不满足时流程状态 = %q，期望 RUNNING", got)
	}
	// 无关地址不影响。
	e.PushRecords([]collector.CollectedRecord{{DeviceAddressID: "other", Value: "1", Kind: "bool", Quality: driver.QualityGood}})

	// 满足条件：步骤完成并走 next。
	e.PushRecords([]collector.CollectedRecord{{DeviceAddressID: "a1", Value: "1", Kind: "bool", Quality: driver.QualityGood}})
	waitRunStatus(t, db, "run-wait", po.FlowSucceeded)
	reqs := w.requests()
	if len(reqs) != 1 || reqs[0].Items[0].DeviceAddressID != "allow-1" {
		t.Fatalf("写点 = %+v", reqs)
	}
	var sr po.FlowStepRun
	if err := db.Where("run_id = ? AND step_id = ?", "run-wait", "wait").First(&sr).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sr.OutputJSON, `"matchedAtMs"`) || !strings.Contains(sr.OutputJSON, `"a1"`) {
		t.Fatalf("wait 步骤输出 = %s", sr.OutputJSON)
	}
	waitWaiterCount(t, e, 0)
}

func TestEngineWaitPointTimeout(t *testing.T) {
	db := newFlowTestDB(t)
	seedWaitAddress(t, db)
	e := startFlowTestEngine(t, db, &fakeWriter{}, nil)
	def := `{"steps":[
		{"id":"wait","type":"wait_point","timeoutMs":60,"config":{"conditions":{"groups":[{"conditions":[{"addressId":"a1","op":"eq","values":["1"]}]}]}}}
	]}`
	submitRun(t, e, "run-wait-to", def)
	waitRunStatus(t, db, "run-wait-to", po.FlowFailed)
	var sr po.FlowStepRun
	if err := db.Where("run_id = ? AND step_id = ?", "run-wait-to", "wait").First(&sr).Error; err != nil {
		t.Fatal(err)
	}
	if sr.Status != po.FlowStepFailed || !strings.Contains(sr.Message, "超时") {
		t.Fatalf("步骤 = %q / %q", sr.Status, sr.Message)
	}
}

func TestEngineReconcileResumesWaitPoint(t *testing.T) {
	db := newFlowTestDB(t)
	seedWaitAddress(t, db)
	run := &po.FlowRun{
		ID: "run-wait-resume", FlowID: "flow-1", FlowName: "f", DefinitionJSON: waitPointFlow,
		ParamsJSON: "{}", Status: po.FlowRunning, CurrentStepID: "wait", ContextJSON: "{}",
		Source: "test", Operator: "tester", StartedAtMS: time.Now().UnixMilli(),
	}
	if err := db.Create(run).Error; err != nil {
		t.Fatal(err)
	}
	sr := &po.FlowStepRun{
		RunID: "run-wait-resume", StepID: "wait", StepName: "wait", StepType: StepTypeWaitPoint,
		Status: po.FlowStepRunning, Attempt: 1,
		ConfigJSON:  `{"conditions":{"groups":[{"conditions":[{"addressId":"a1","op":"eq","values":["1"]}]}]}}`,
		StartedAtMS: time.Now().UnixMilli(),
	}
	if err := db.Create(sr).Error; err != nil {
		t.Fatal(err)
	}
	w := &fakeWriter{}
	e := startFlowTestEngine(t, db, w, nil)
	waitWaiterCount(t, e, 1)
	e.PushRecords([]collector.CollectedRecord{{DeviceAddressID: "a1", Value: "1", Kind: "bool", Quality: driver.QualityGood}})
	waitRunStatus(t, db, "run-wait-resume", po.FlowSucceeded)
	if reqs := w.requests(); len(reqs) != 1 || reqs[0].Items[0].DeviceAddressID != "allow-1" {
		t.Fatalf("恢复后应继续执行下一步：%+v", reqs)
	}
}

// ---------- script ----------

func submitRunParams(t *testing.T, e *Engine, id, defJSON, paramsJSON string) {
	t.Helper()
	run := &po.FlowRun{
		ID: id, FlowID: "flow-1", FlowName: "test-flow", DefinitionJSON: defJSON,
		ParamsJSON: paramsJSON, Status: po.FlowPending, ContextJSON: "{}",
		Source: "test", Operator: "tester",
	}
	if err := e.Submit(context.Background(), run); err != nil {
		t.Fatalf("Submit: %v", err)
	}
}

func TestEngineScriptStepPassesParamsAndSteps(t *testing.T) {
	db := newFlowTestDB(t)
	e := startFlowTestEngine(t, db, &fakeWriter{}, nil)
	def := `{"steps":[
		{"id":"calc","type":"script","config":{"script":"function run(ctx){ ctx.log('calc', ctx.run.id); var x = Number(ctx.params.x || 0); return { y: x + 1, id: ctx.run.id }; }"},"next":"fmt"},
		{"id":"fmt","type":"script","config":{"script":"function run(ctx){ return ctx.steps.calc.y * 2 }"}}
	]}`
	submitRunParams(t, e, "run-script", def, `{"x":5}`)
	waitRunStatus(t, db, "run-script", po.FlowSucceeded)

	var run po.FlowRun
	if err := db.Where("id = ?", "run-script").First(&run).Error; err != nil {
		t.Fatal(err)
	}
	var ctxObj map[string]any
	if err := json.Unmarshal([]byte(run.ContextJSON), &ctxObj); err != nil {
		t.Fatalf("contextJson 非 JSON: %v (%s)", err, run.ContextJSON)
	}
	steps, _ := ctxObj["steps"].(map[string]any)
	calc, _ := steps["calc"].(map[string]any)
	if calc["y"] != float64(6) || calc["id"] != "run-script" {
		t.Fatalf("calc 输出 = %v", calc)
	}
	fmtOut, _ := steps["fmt"].(map[string]any)
	if fmtOut["result"] != float64(12) {
		t.Fatalf("fmt 输出 = %v", fmtOut)
	}
}

func TestEngineScriptStepFailureAndTimeout(t *testing.T) {
	t.Run("抛异常走失败分支", func(t *testing.T) {
		db := newFlowTestDB(t)
		w := &fakeWriter{}
		e := startFlowTestEngine(t, db, w, nil)
		def := `{"steps":[
			{"id":"bad","type":"script","config":{"script":"function run(ctx){ throw new Error('boom') }"},"onFailure":"fault"},
			{"id":"fault","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"fault-1","value":"1"}]}}
		]}`
		submitRun(t, e, "run-script-bad", def)
		waitRunStatus(t, db, "run-script-bad", po.FlowFailed)
		reqs := w.requests()
		if len(reqs) != 1 || reqs[0].Items[0].DeviceAddressID != "fault-1" {
			t.Fatalf("应执行失败分支：%+v", reqs)
		}
		var run po.FlowRun
		if err := db.Where("id = ?", "run-script-bad").First(&run).Error; err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(run.Message, "boom") {
			t.Fatalf("失败信息 = %q", run.Message)
		}
	})

	t.Run("死循环超时中断", func(t *testing.T) {
		db := newFlowTestDB(t)
		e := startFlowTestEngine(t, db, &fakeWriter{}, nil)
		def := `{"steps":[
			{"id":"loop","type":"script","timeoutMs":60,"config":{"script":"function run(ctx){ while(true){} }"}}
		]}`
		start := time.Now()
		submitRun(t, e, "run-script-loop", def)
		waitRunStatus(t, db, "run-script-loop", po.FlowFailed)
		if time.Since(start) > 2*time.Second {
			t.Fatalf("超时未生效，耗时 %v", time.Since(start))
		}
		var sr po.FlowStepRun
		if err := db.Where("run_id = ? AND step_id = ?", "run-script-loop", "loop").First(&sr).Error; err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(sr.Message, "超时") {
			t.Fatalf("步骤消息 = %q", sr.Message)
		}
	})

	t.Run("缺少 run 函数", func(t *testing.T) {
		db := newFlowTestDB(t)
		e := startFlowTestEngine(t, db, &fakeWriter{}, nil)
		def := `{"steps":[{"id":"noop","type":"script","config":{"script":"var x = 1"}}]}`
		submitRun(t, e, "run-script-nofn", def)
		waitRunStatus(t, db, "run-script-nofn", po.FlowFailed)
		var sr po.FlowStepRun
		if err := db.Where("run_id = ? AND step_id = ?", "run-script-nofn", "noop").First(&sr).Error; err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(sr.Message, "function run(ctx)") {
			t.Fatalf("步骤消息 = %q", sr.Message)
		}
	})
}

// ---------- 资源占用 ----------

func waitRunRunning(t *testing.T, db *gorm.DB, id string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if runStatus(t, db, id) == po.FlowRunning {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("等待流程 %s 进入 RUNNING 超时，当前 %s", id, runStatus(t, db, id))
}

func TestEngineResourcesQueueAndRelease(t *testing.T) {
	db := newFlowTestDB(t)
	w := &fakeWriter{}
	e := startFlowTestEngine(t, db, w, nil)
	hold := `{"resources":["robot-a"],"steps":[
		{"id":"hold","type":"delay","config":{"durationMs":250},"next":"done"},
		{"id":"done","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"ok","value":"1"}]}}
	]}`
	submitRun(t, e, "run-a", hold)
	waitRunRunning(t, db, "run-a")

	submitRun(t, e, "run-b", hold)
	deadline := time.Now().Add(3 * time.Second)
	var waitMsg string
	for time.Now().Before(deadline) {
		var run po.FlowRun
		_ = db.Select("status", "message").Where("id = ?", "run-b").First(&run).Error
		if run.Status == po.FlowPending && strings.Contains(run.Message, "等待资源") {
			waitMsg = run.Message
			break
		}
		if run.Status != po.FlowPending {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !strings.Contains(waitMsg, "robot-a") {
		t.Fatalf("run-b 等待信息 = %q，期望包含 robot-a", waitMsg)
	}

	waitRunStatus(t, db, "run-b", po.FlowSucceeded)
	waitRunStatus(t, db, "run-a", po.FlowSucceeded)
	if reqs := w.requests(); len(reqs) != 2 {
		t.Fatalf("写点次数 = %d，期望 2", len(reqs))
	}
	var runB po.FlowRun
	if err := db.Where("id = ?", "run-b").First(&runB).Error; err != nil {
		t.Fatal(err)
	}
	if runB.Message != "" {
		t.Fatalf("获取资源后 message 应清空: %q", runB.Message)
	}
}

func TestEngineResourcesRejectPolicy(t *testing.T) {
	db := newFlowTestDB(t)
	w := &fakeWriter{}
	e := startFlowTestEngine(t, db, w, nil)
	def := `{"resources":["robot-a"],"resourcePolicy":"reject","steps":[
		{"id":"hold","type":"delay","config":{"durationMs":300}}
	]}`
	submitRun(t, e, "run-hold", def)
	waitRunRunning(t, db, "run-hold")
	submitRun(t, e, "run-reject", def)
	waitRunStatus(t, db, "run-reject", po.FlowFailed)
	var run po.FlowRun
	if err := db.Where("id = ?", "run-reject").First(&run).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run.Message, "资源被占用") || !strings.Contains(run.Message, "robot-a") {
		t.Fatalf("reject 信息 = %q", run.Message)
	}
}

func TestEngineResourcesDifferentNamesDoNotBlock(t *testing.T) {
	db := newFlowTestDB(t)
	e := startFlowTestEngine(t, db, &fakeWriter{}, nil)
	mk := func(res string) string {
		return fmt.Sprintf(`{"resources":[%q],"steps":[{"id":"hold","type":"delay","config":{"durationMs":120}}]}`, res)
	}
	submitRun(t, e, "run-r1", mk("robot-1"))
	submitRun(t, e, "run-r2", mk("robot-2"))
	waitRunStatus(t, db, "run-r1", po.FlowSucceeded)
	waitRunStatus(t, db, "run-r2", po.FlowSucceeded)
}

func TestEngineCancelReleasesResources(t *testing.T) {
	db := newFlowTestDB(t)
	e := startFlowTestEngine(t, db, &fakeWriter{}, nil)
	hold := `{"resources":["robot-a"],"steps":[{"id":"hold","type":"delay","config":{"durationMs":5000}}]}`
	short := `{"resources":["robot-a"],"steps":[{"id":"hold","type":"delay","config":{"durationMs":10}}]}`
	submitRun(t, e, "run-hold", hold)
	waitRunRunning(t, db, "run-hold")
	submitRun(t, e, "run-next", short)
	time.Sleep(60 * time.Millisecond)
	if got := runStatus(t, db, "run-next"); got != po.FlowPending {
		t.Fatalf("run-next 状态 = %q，期望 PENDING", got)
	}
	if err := e.Cancel(context.Background(), "run-hold", "op"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	waitRunStatus(t, db, "run-next", po.FlowSucceeded)
}

// TestEngineConcurrentCancelAndAcquire 验证取消接口（外部协程）与调度协程并发
// 增删资源租约没有数据竞争（配合 go test -race），且取消后租约全部释放。
func TestEngineConcurrentCancelAndAcquire(t *testing.T) {
	db := newFlowTestDB(t)
	e := startFlowTestEngine(t, db, &fakeWriter{}, nil)
	hold := `{"resources":["robot-a"],"steps":[{"id":"hold","type":"delay","config":{"durationMs":5000}}]}`
	short := `{"resources":["robot-a"],"steps":[{"id":"hold","type":"delay","config":{"durationMs":30}}]}`
	submitRun(t, e, "run-hold", hold)
	waitRunRunning(t, db, "run-hold")

	const n = 16
	ids := make([]string, 0, n+1)
	ids = append(ids, "run-hold")
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("run-w-%02d", i)
		ids = append(ids, id)
		submitRun(t, e, id, short)
	}

	var wg sync.WaitGroup
	for _, id := range ids {
		id := id
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = e.Cancel(context.Background(), id, "op")
		}()
	}
	wg.Wait()

	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		allDone := true
		for _, id := range ids {
			st := runStatus(t, db, id)
			if st == po.FlowPending || st == po.FlowRunning {
				allDone = false
				break
			}
		}
		if allDone {
			var held int64
			if err := db.Model(&po.FlowRunResource{}).Count(&held).Error; err != nil {
				t.Fatal(err)
			}
			if held != 0 {
				t.Fatalf("全部执行终结后仍占用 %d 个资源", held)
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("并发取消后仍有执行未进入终态")
}

// ---------- 启动对账：租约表重建 ----------

func TestEngineRebuildResourcesAdoptsRunningAndCleansOrphans(t *testing.T) {
	db := newFlowTestDB(t)
	def := `{"resources":["robot-a","cnc-1"],"steps":[{"id":"hold","type":"delay","config":{"durationMs":1000}}]}`
	mkRun := func(id, status string, startedMS int64) {
		t.Helper()
		run := &po.FlowRun{
			ID: id, FlowID: "f1", FlowName: "f", DefinitionJSON: def, ParamsJSON: "{}",
			Status: status, CurrentStepID: "hold", ContextJSON: "{}",
			Source: "test", Operator: "tester", StartedAtMS: startedMS,
		}
		if err := db.Create(run).Error; err != nil {
			t.Fatalf("create run %s: %v", id, err)
		}
	}
	// RUNNING 执行没有租约行（旧版本残留）：应按定义快照补齐。
	mkRun("run-run", po.FlowRunning, 1000)
	// 已终态执行的遗留租约：启动时应清理。
	mkRun("run-done", po.FlowSucceeded, 500)
	if err := db.Create(&po.FlowRunResource{RunID: "run-done", Resource: "robot-x"}).Error; err != nil {
		t.Fatal(err)
	}

	e := NewEngine(db)
	e.rebuildResources()

	var leases []po.FlowRunResource
	if err := db.Order("resource ASC").Find(&leases).Error; err != nil {
		t.Fatal(err)
	}
	if len(leases) != 2 {
		t.Fatalf("租约 = %+v，期望 2 条", leases)
	}
	if leases[0].Resource != "cnc-1" || leases[0].RunID != "run-run" ||
		leases[1].Resource != "robot-a" || leases[1].RunID != "run-run" {
		t.Fatalf("租约 = %+v", leases)
	}
}

func TestEngineRebuildResourcesConflictFailsLaterRun(t *testing.T) {
	db := newFlowTestDB(t)
	def := `{"resources":["robot-a"],"steps":[{"id":"hold","type":"delay","config":{"durationMs":1000}}]}`
	for _, r := range []struct {
		id        string
		startedMS int64
	}{{"run-early", 1000}, {"run-late", 2000}} {
		run := &po.FlowRun{
			ID: r.id, FlowID: "f1", FlowName: "f", DefinitionJSON: def, ParamsJSON: "{}",
			Status: po.FlowRunning, CurrentStepID: "hold", ContextJSON: "{}",
			Source: "test", Operator: "tester", StartedAtMS: r.startedMS,
		}
		if err := db.Create(run).Error; err != nil {
			t.Fatalf("create run %s: %v", r.id, err)
		}
	}

	e := NewEngine(db)
	e.rebuildResources()

	var lease po.FlowRunResource
	if err := db.Where("resource = ?", "robot-a").First(&lease).Error; err != nil {
		t.Fatalf("load lease: %v", err)
	}
	if lease.RunID != "run-early" {
		t.Fatalf("租约持有者 = %q，期望 run-early", lease.RunID)
	}
	var late po.FlowRun
	if err := db.Where("id = ?", "run-late").First(&late).Error; err != nil {
		t.Fatal(err)
	}
	if late.Status != po.FlowFailed || !strings.Contains(late.Message, "robot-a") {
		t.Fatalf("run-late = %s / %q，期望 FAILED 且说明 robot-a", late.Status, late.Message)
	}
}

// ---------- 定时调度 ----------

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock(t time.Time) *fakeClock { return &fakeClock{t: t} }
func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}
func (c *fakeClock) Set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

type scheduleCall struct {
	flowID   string
	source   string
	operator string
	params   map[string]any
}

type fakeScheduleLauncher struct {
	mu    sync.Mutex
	calls []scheduleCall
}

func (f *fakeScheduleLauncher) StartFlow(_ context.Context, flowID string, params map[string]any,
	source, operator string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := make(map[string]any, len(params))
	for k, v := range params {
		cp[k] = v
	}
	f.calls = append(f.calls, scheduleCall{flowID: flowID, source: source, operator: operator, params: cp})
	return fmt.Sprintf("run-%d", len(f.calls)), nil
}

func (f *fakeScheduleLauncher) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeScheduleLauncher) at(i int) scheduleCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i >= len(f.calls) {
		return scheduleCall{}
	}
	return f.calls[i]
}

func TestEngineScheduleFiresOnCron(t *testing.T) {
	db := newFlowTestDB(t)
	clock := newFakeClock(localTimeSec(2026, 1, 1, 10, 0, 30))
	launcher := &fakeScheduleLauncher{}
	row := &po.FlowSchedule{
		Name: "每分钟", FlowID: "flow-1", FlowName: "f",
		CronExpr: "* * * * *", ParamsJSON: `{"k":"v"}`, Status: 1,
	}
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}

	e := NewEngine(db)
	e.now = clock.Now
	e.startupGrace = 0
	e.tickInterval = 20 * time.Millisecond
	e.BindScheduleLauncher(launcher)
	if err := e.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(e.Stop)

	time.Sleep(80 * time.Millisecond)
	if got := launcher.count(); got != 0 {
		t.Fatalf("尚未到点不应触发，实际 %d 次", got)
	}

	clock.Set(localTimeSec(2026, 1, 1, 10, 1, 5))
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && launcher.count() < 1 {
		time.Sleep(15 * time.Millisecond)
	}
	if got := launcher.count(); got != 1 {
		t.Fatalf("到点后触发次数 = %d，期望 1", got)
	}
	call := launcher.at(0)
	if call.flowID != "flow-1" || call.source != "cron" || call.operator != "每分钟" {
		t.Fatalf("触发参数 = %+v", call)
	}
	if call.params["k"] != "v" || call.params["scheduleId"] != row.ID || call.params["scheduleName"] != "每分钟" {
		t.Fatalf("params = %+v", call.params)
	}

	// 回写最近触发信息。
	var got po.FlowSchedule
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_ = db.Where("id = ?", row.ID).First(&got).Error
		if got.LastRunID != "" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if got.LastRunID != "run-1" || got.LastError != "" {
		t.Fatalf("last 回写 = runId %q err %q", got.LastRunID, got.LastError)
	}
	if got.LastFiredAtMS != localTime(2026, 1, 1, 10, 1).UnixMilli() {
		t.Fatalf("lastFiredAtMs = %d，期望 %d", got.LastFiredAtMS, localTime(2026, 1, 1, 10, 1).UnixMilli())
	}

	// 同一分钟内不重复触发。
	time.Sleep(80 * time.Millisecond)
	if n := launcher.count(); n != 1 {
		t.Fatalf("同一分钟重复触发：%d 次", n)
	}
	// 下一分钟再次触发。
	clock.Set(localTimeSec(2026, 1, 1, 10, 2, 5))
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && launcher.count() < 2 {
		time.Sleep(15 * time.Millisecond)
	}
	if n := launcher.count(); n != 2 {
		t.Fatalf("下一分钟触发次数 = %d，期望 2", n)
	}
}
