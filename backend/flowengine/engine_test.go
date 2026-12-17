// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"iot-gateway/model/dto"
	"iot-gateway/model/po"
	"iot-gateway/model/vo"
)

type fakeWriter struct {
	mu       sync.Mutex
	reqs     []*dto.ControlDTO
	sources  []string
	blockDur time.Duration
	failAddr string
}

func (w *fakeWriter) Write(ctx context.Context, req *dto.ControlDTO, source, _ string) (*vo.ControlResultVO, error) {
	if w.blockDur > 0 {
		select {
		case <-time.After(w.blockDur):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	w.mu.Lock()
	w.reqs = append(w.reqs, req)
	w.sources = append(w.sources, source)
	w.mu.Unlock()
	res := &vo.ControlResultVO{RequestID: req.RequestID, DeviceID: req.DeviceID}
	for _, it := range req.Items {
		ok := it.DeviceAddressID != w.failAddr
		item := vo.ControlItemResultVO{AddressID: it.DeviceAddressID, Value: it.Value, OK: ok}
		if !ok {
			item.Message = "device rejected write"
		}
		res.Results = append(res.Results, item)
	}
	return res, nil
}

func (w *fakeWriter) requests() []*dto.ControlDTO {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]*dto.ControlDTO(nil), w.reqs...)
}

type fakeRobotTasks struct {
	mu               sync.Mutex
	seq              int
	runs             map[string]*vo.RobotTaskRunVO
	polls            map[string]int
	pollsBeforeDone  int
	finalStatus      string
	finalMessage     string
	failExecute      error
	neverDone        bool
	cancelled        []string
	executeRequested []string
}

func newFakeRobotTasks(finalStatus string) *fakeRobotTasks {
	return &fakeRobotTasks{
		runs:            make(map[string]*vo.RobotTaskRunVO),
		polls:           make(map[string]int),
		pollsBeforeDone: 1,
		finalStatus:     finalStatus,
	}
}

func (f *fakeRobotTasks) Execute(_ context.Context, req *dto.ExecuteRobotTaskRunDTO, _, _ string) (*vo.RobotTaskRunVO, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failExecute != nil {
		return nil, f.failExecute
	}
	f.seq++
	id := fmt.Sprintf("rt-%d", f.seq)
	f.executeRequested = append(f.executeRequested, req.TaskDefID)
	run := &vo.RobotTaskRunVO{ID: id, TaskDefID: req.TaskDefID, Status: po.RobotTaskRunning}
	f.runs[id] = run
	cp := *run
	return &cp, nil
}

func (f *fakeRobotTasks) GetRun(_ context.Context, id string) (*vo.RobotTaskRunVO, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	run, ok := f.runs[id]
	if !ok {
		return nil, errors.New("robot task run not found")
	}
	if !f.neverDone && (run.Status == po.RobotTaskPending || run.Status == po.RobotTaskRunning) {
		f.polls[id]++
		if f.polls[id] >= f.pollsBeforeDone {
			run.Status = f.finalStatus
			run.Message = f.finalMessage
			if f.finalStatus == po.RobotTaskSucceeded {
				run.GoalID = "goal-" + id
				run.ResultJSON = `{"ok":true}`
			}
		}
	}
	cp := *run
	return &cp, nil
}

func (f *fakeRobotTasks) Cancel(_ context.Context, id, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelled = append(f.cancelled, id)
	return nil
}

func (f *fakeRobotTasks) cancelledIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.cancelled...)
}

func (f *fakeRobotTasks) requestedDefs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.executeRequested...)
}

// seedRunningRobotRun 预置一条机器人任务执行记录，供重启恢复用例使用。
func (f *fakeRobotTasks) seedRunningRobotRun(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs[id] = &vo.RobotTaskRunVO{ID: id, Status: po.RobotTaskRunning}
}

func newFlowTestDB(t *testing.T) *gorm.DB {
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
	if err := db.AutoMigrate(&po.FlowRun{}, &po.FlowStepRun{}, &po.FlowEvent{},
		&po.FlowRunResource{}, &po.FlowSchedule{}, &po.FlowAlarmTrigger{},
		&po.AlarmWebhook{}, &po.FlowDef{},
		&po.DeviceAddress{}, &po.CollectorGroup{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	return db
}

func startFlowTestEngine(t *testing.T, db *gorm.DB, w Writer, rt RobotTaskRunner) *Engine {
	t.Helper()
	e := NewEngine(db)
	e.startupGrace = 0
	e.tickInterval = 20 * time.Millisecond
	if w != nil {
		e.BindWriter(w)
	}
	if rt != nil {
		e.BindRobotTask(rt)
	}
	if err := e.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(e.Stop)
	return e
}

func submitRun(t *testing.T, e *Engine, id, defJSON string) {
	t.Helper()
	run := &po.FlowRun{
		ID:             id,
		FlowID:         "flow-1",
		FlowName:       "test-flow",
		DefinitionJSON: defJSON,
		ParamsJSON:     "{}",
		Status:         po.FlowPending,
		ContextJSON:    "{}",
		Source:         "test",
		Operator:       "tester",
	}
	if err := e.Submit(context.Background(), run); err != nil {
		t.Fatalf("Submit: %v", err)
	}
}

func runStatus(t *testing.T, db *gorm.DB, id string) string {
	t.Helper()
	var run po.FlowRun
	if err := db.Select("status").Where("id = ?", id).First(&run).Error; err != nil {
		t.Fatalf("load run %s: %v", id, err)
	}
	return run.Status
}

func waitRunStatus(t *testing.T, db *gorm.DB, id, want string) {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if runStatus(t, db, id) == want {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("等待流程 %s 状态 %s 超时，当前 %s", id, want, runStatus(t, db, id))
}

func stepStatus(t *testing.T, db *gorm.DB, runID, stepID string) string {
	t.Helper()
	var sr po.FlowStepRun
	if err := db.Where("run_id = ? AND step_id = ?", runID, stepID).First(&sr).Error; err != nil {
		return ""
	}
	return sr.Status
}

func waitStepExists(t *testing.T, db *gorm.DB, runID, stepID string) po.FlowStepRun {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		var sr po.FlowStepRun
		if err := db.Where("run_id = ? AND step_id = ?", runID, stepID).First(&sr).Error; err == nil {
			return sr
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("等待步骤记录 %s/%s 出现超时", runID, stepID)
	return po.FlowStepRun{}
}

const writeAllowFlow = `{"steps":[
	{"id":"s1","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"a1","value":"1"}]},"next":"s2"},
	{"id":"s2","type":"delay","config":{"durationMs":10},"next":"s3"},
	{"id":"s3","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"a2","value":"2"}]}}
]}`

func TestEngineRunsLinearSteps(t *testing.T) {
	db := newFlowTestDB(t)
	w := &fakeWriter{}
	e := startFlowTestEngine(t, db, w, nil)
	submitRun(t, e, "run-1", writeAllowFlow)
	waitRunStatus(t, db, "run-1", po.FlowSucceeded)

	reqs := w.requests()
	if len(reqs) != 2 {
		t.Fatalf("写点次数 = %d，期望 2", len(reqs))
	}
	if reqs[0].RequestID != "flow:run-1:s1" || reqs[1].RequestID != "flow:run-1:s3" {
		t.Fatalf("RequestID = %q / %q", reqs[0].RequestID, reqs[1].RequestID)
	}
	if reqs[0].DeviceID != "plc1" || reqs[0].Items[0].DeviceAddressID != "a1" || reqs[0].Items[0].Value != "1" {
		t.Fatalf("第一次下发 = %+v", reqs[0])
	}
	if w.sources[0] != flowActor {
		t.Fatalf("来源 = %q，期望 %q", w.sources[0], flowActor)
	}
	for _, id := range []string{"s1", "s2", "s3"} {
		if got := stepStatus(t, db, "run-1", id); got != po.FlowStepSucceeded {
			t.Errorf("步骤 %s 状态 = %q", id, got)
		}
	}
	var run po.FlowRun
	if err := db.Where("id = ?", "run-1").First(&run).Error; err != nil {
		t.Fatal(err)
	}
	if run.StartedAtMS == 0 || run.FinishedAtMS == 0 {
		t.Fatalf("时间戳未写入: %+v", run)
	}
	var ctxObj map[string]any
	if err := json.Unmarshal([]byte(run.ContextJSON), &ctxObj); err != nil {
		t.Fatalf("contextJson 非 JSON: %v (%s)", err, run.ContextJSON)
	}
	steps, _ := ctxObj["steps"].(map[string]any)
	if _, ok := steps["s1"]; !ok {
		t.Fatalf("contextJson 缺少 s1 输出: %s", run.ContextJSON)
	}
	var events int64
	if err := db.Model(&po.FlowEvent{}).Where("run_id = ?", "run-1").Count(&events).Error; err != nil {
		t.Fatal(err)
	}
	if events < 4 {
		t.Errorf("事件数 = %d，期望至少 4（3 步骤 + 流程终态）", events)
	}
}

func TestEngineRobotTaskSuccessAndOutput(t *testing.T) {
	db := newFlowTestDB(t)
	w := &fakeWriter{}
	rt := newFakeRobotTasks(po.RobotTaskSucceeded)
	e := startFlowTestEngine(t, db, w, rt)
	def := `{"steps":[
		{"id":"load","type":"robot_task","config":{"taskDefId":"def-load"},"next":"allow","onFailure":"fault"},
		{"id":"allow","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"allow-1","value":"1"}]}},
		{"id":"fault","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"fault-1","value":"1"}]}}
	]}`
	submitRun(t, e, "run-ok", def)
	waitRunStatus(t, db, "run-ok", po.FlowSucceeded)

	if got := rt.requestedDefs(); len(got) != 1 || got[0] != "def-load" {
		t.Fatalf("提交的任务定义 = %v", got)
	}
	reqs := w.requests()
	if len(reqs) != 1 || reqs[0].Items[0].DeviceAddressID != "allow-1" {
		t.Fatalf("回写请求 = %+v", reqs)
	}
	var sr po.FlowStepRun
	if err := db.Where("run_id = ? AND step_id = ?", "run-ok", "load").First(&sr).Error; err != nil {
		t.Fatal(err)
	}
	if sr.ExternalRef != "rt-1" {
		t.Fatalf("external_ref = %q，期望 rt-1", sr.ExternalRef)
	}
	if !strings.Contains(sr.OutputJSON, `"robotTaskRunId":"rt-1"`) {
		t.Fatalf("步骤输出 = %s", sr.OutputJSON)
	}
	if got := stepStatus(t, db, "run-ok", "fault"); got != "" {
		t.Fatalf("成功路径不应执行失败分支，fault 状态 = %q", got)
	}
}

func TestEngineRobotTaskFailureRunsFailureBranch(t *testing.T) {
	db := newFlowTestDB(t)
	w := &fakeWriter{}
	rt := newFakeRobotTasks(po.RobotTaskFailed)
	rt.finalMessage = "gripper stuck"
	e := startFlowTestEngine(t, db, w, rt)
	def := `{"steps":[
		{"id":"load","type":"robot_task","config":{"taskDefId":"def-load"},"next":"allow","onFailure":"fault"},
		{"id":"allow","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"allow-1","value":"1"}]}},
		{"id":"fault","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"fault-1","value":"1"}]}}
	]}`
	submitRun(t, e, "run-bad", def)
	waitRunStatus(t, db, "run-bad", po.FlowFailed)

	reqs := w.requests()
	if len(reqs) != 1 || reqs[0].Items[0].DeviceAddressID != "fault-1" {
		t.Fatalf("应只写失败分支：%+v", reqs)
	}
	if got := stepStatus(t, db, "run-bad", "allow"); got != "" {
		t.Fatalf("失败路径不应执行 allow，状态 = %q", got)
	}
	if got := stepStatus(t, db, "run-bad", "fault"); got != po.FlowStepSucceeded {
		t.Fatalf("fault 状态 = %q", got)
	}
	var run po.FlowRun
	if err := db.Where("id = ?", "run-bad").First(&run).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run.Message, "gripper stuck") || run.FailureReason == "" {
		t.Fatalf("失败信息缺失: message=%q failure_reason=%q", run.Message, run.FailureReason)
	}
}

func TestEngineRobotTaskSubmitBusyFailsStep(t *testing.T) {
	db := newFlowTestDB(t)
	w := &fakeWriter{}
	rt := newFakeRobotTasks(po.RobotTaskSucceeded)
	rt.failExecute = errors.New("目标设备已有未完成的机器人任务")
	e := startFlowTestEngine(t, db, w, rt)
	def := `{"steps":[
		{"id":"load","type":"robot_task","config":{"taskDefId":"def-load"},"onFailure":"fault"},
		{"id":"fault","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"fault-1","value":"1"}]}}
	]}`
	submitRun(t, e, "run-busy", def)
	waitRunStatus(t, db, "run-busy", po.FlowFailed)
	reqs := w.requests()
	if len(reqs) != 1 || reqs[0].Items[0].DeviceAddressID != "fault-1" {
		t.Fatalf("机器人忙应走失败分支，写点 = %+v", reqs)
	}
}

func TestEngineCancelRunningRobotTask(t *testing.T) {
	db := newFlowTestDB(t)
	rt := newFakeRobotTasks(po.RobotTaskSucceeded)
	rt.neverDone = true
	e := startFlowTestEngine(t, db, &fakeWriter{}, rt)
	def := `{"steps":[
		{"id":"load","type":"robot_task","config":{"taskDefId":"def-load"}}
	]}`
	submitRun(t, e, "run-cancel", def)

	sr := waitStepExists(t, db, "run-cancel", "load")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var cur po.FlowStepRun
		_ = db.Where("id = ?", sr.ID).First(&cur).Error
		if cur.ExternalRef != "" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}

	if err := e.Cancel(context.Background(), "run-cancel", "op"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if got := runStatus(t, db, "run-cancel"); got != po.FlowCancelled {
		t.Fatalf("流程状态 = %q", got)
	}
	if got := stepStatus(t, db, "run-cancel", "load"); got != po.FlowStepCancelled {
		t.Fatalf("步骤状态 = %q", got)
	}
	if ids := rt.cancelledIDs(); len(ids) != 1 || ids[0] != "rt-1" {
		t.Fatalf("应取消机器人任务 rt-1，实际 %v", ids)
	}
	if err := e.Cancel(context.Background(), "run-cancel", "op"); !errors.Is(err, ErrRunNotActive) {
		t.Fatalf("重复取消错误 = %v，期望 ErrRunNotActive", err)
	}
}

func TestEngineStepTimeout(t *testing.T) {
	db := newFlowTestDB(t)
	e := startFlowTestEngine(t, db, &fakeWriter{}, nil)
	def := `{"steps":[
		{"id":"wait","type":"delay","config":{"durationMs":2000},"timeoutMs":40}
	]}`
	start := time.Now()
	submitRun(t, e, "run-timeout", def)
	waitRunStatus(t, db, "run-timeout", po.FlowFailed)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("超时未生效，耗时 %v", elapsed)
	}
	var sr po.FlowStepRun
	if err := db.Where("run_id = ? AND step_id = ?", "run-timeout", "wait").First(&sr).Error; err != nil {
		t.Fatal(err)
	}
	if sr.Status != po.FlowStepFailed || !strings.Contains(sr.Message, "超时") {
		t.Fatalf("步骤 = %q / %q", sr.Status, sr.Message)
	}
}

func TestEngineReconcileResumesRobotTaskAndFailsLostSteps(t *testing.T) {
	t.Run("robot_task 按外部句柄恢复跟踪", func(t *testing.T) {
		db := newFlowTestDB(t)
		rt := newFakeRobotTasks(po.RobotTaskSucceeded)
		rt.pollsBeforeDone = 2
		rt.seedRunningRobotRun("rt-9")
		def := `{"steps":[
			{"id":"load","type":"robot_task","config":{"taskDefId":"def-load"},"next":"allow"},
			{"id":"allow","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"allow-1","value":"1"}]}}
		]}`
		run := &po.FlowRun{
			ID: "run-resume", FlowID: "flow-1", FlowName: "f", DefinitionJSON: def,
			ParamsJSON: "{}", Status: po.FlowRunning, CurrentStepID: "load", ContextJSON: "{}",
			Source: "test", Operator: "tester", StartedAtMS: time.Now().UnixMilli(),
		}
		if err := db.Create(run).Error; err != nil {
			t.Fatal(err)
		}
		sr := &po.FlowStepRun{
			RunID: "run-resume", StepID: "load", StepName: "load", StepType: StepTypeRobotTask,
			Status: po.FlowStepRunning, Attempt: 1, ConfigJSON: `{"taskDefId":"def-load"}`,
			ExternalRef: "rt-9", StartedAtMS: time.Now().UnixMilli(),
		}
		if err := db.Create(sr).Error; err != nil {
			t.Fatal(err)
		}

		w := &fakeWriter{}
		startFlowTestEngine(t, db, w, rt)
		waitRunStatus(t, db, "run-resume", po.FlowSucceeded)
		reqs := w.requests()
		if len(reqs) != 1 || reqs[0].Items[0].DeviceAddressID != "allow-1" {
			t.Fatalf("恢复后应继续执行下一步：%+v", reqs)
		}
	})

	t.Run("无句柄的执行中步骤判失败并走失败分支", func(t *testing.T) {
		db := newFlowTestDB(t)
		w := &fakeWriter{}
		def := `{"steps":[
			{"id":"write","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"x","value":"1"}]},"onFailure":"fault"},
			{"id":"fault","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"fault-1","value":"1"}]}}
		]}`
		run := &po.FlowRun{
			ID: "run-lost", FlowID: "flow-1", FlowName: "f", DefinitionJSON: def,
			ParamsJSON: "{}", Status: po.FlowRunning, CurrentStepID: "write", ContextJSON: "{}",
			Source: "test", Operator: "tester", StartedAtMS: time.Now().UnixMilli(),
		}
		if err := db.Create(run).Error; err != nil {
			t.Fatal(err)
		}
		sr := &po.FlowStepRun{
			RunID: "run-lost", StepID: "write", StepName: "write", StepType: StepTypeWritePoint,
			Status: po.FlowStepRunning, Attempt: 1, ConfigJSON: `{"deviceId":"plc1","items":[{"deviceAddressId":"x","value":"1"}]}`,
			StartedAtMS: time.Now().UnixMilli(),
		}
		if err := db.Create(sr).Error; err != nil {
			t.Fatal(err)
		}

		startFlowTestEngine(t, db, w, nil)
		waitRunStatus(t, db, "run-lost", po.FlowFailed)
		reqs := w.requests()
		if len(reqs) != 1 || reqs[0].Items[0].DeviceAddressID != "fault-1" {
			t.Fatalf("应只执行失败分支：%+v", reqs)
		}
		var got po.FlowRun
		if err := db.Where("id = ?", "run-lost").First(&got).Error; err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got.Message, "网关重启") {
			t.Fatalf("失败原因 = %q", got.Message)
		}
	})
}

func TestEngineWriteRejectedFailsStep(t *testing.T) {
	db := newFlowTestDB(t)
	w := &fakeWriter{failAddr: "a1"}
	e := startFlowTestEngine(t, db, w, nil)
	submitRun(t, e, "run-reject", writeAllowFlow)
	waitRunStatus(t, db, "run-reject", po.FlowFailed)
	if got := stepStatus(t, db, "run-reject", "s1"); got != po.FlowStepFailed {
		t.Fatalf("s1 状态 = %q", got)
	}
	if got := stepStatus(t, db, "run-reject", "s2"); got != "" {
		t.Fatalf("s2 不应执行，状态 = %q", got)
	}
}
