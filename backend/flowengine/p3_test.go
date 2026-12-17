// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"iot-gateway/alarm"
	"iot-gateway/model/dto"
	"iot-gateway/model/po"
	"iot-gateway/model/vo"
)

// ---------- 定义校验（P3） ----------

func TestParseDefinitionP3Steps(t *testing.T) {
	def, err := ParseDefinition([]byte(`{
		"steps":[
			{"id":"sub","type":"sub_flow","config":{"flowId":"child-1","params":{"bin":"{{params.bin}}"},"wait":true},"next":"goal"},
			{"id":"goal","type":"robot_task","config":{"taskDefId":"def-1","goal":{"bin":"{{steps.sub.flowRunId}}"}},"next":"h"},
			{"id":"h","type":"http","config":{"method":"post","url":"{{params.base}}/api/{{steps.goal.x}}","headers":{"X-Token":"t-{{params.id}}"},"body":"{\"id\":\"{{params.id}}\"}","successStatus":[200,201]},"next":"n"},
			{"id":"n","type":"notify","config":{"webhookId":"wh-1","title":"流程 {{params.id}}","content":"完成 {{steps.h.statusCode}}"}}
		]}`))
	if err != nil {
		t.Fatalf("ParseDefinition: %v", err)
	}
	var sub SubFlowConfig
	if err := json.Unmarshal(def.StepByID("sub").Config, &sub); err != nil || sub.FlowID != "child-1" || sub.Wait == nil || !*sub.Wait {
		t.Fatalf("sub_flow config = %s (%v)", def.StepByID("sub").Config, err)
	}
	var hcfg HTTPConfig
	if err := json.Unmarshal(def.StepByID("h").Config, &hcfg); err != nil || hcfg.Method != "POST" || len(hcfg.SuccessStatus) != 2 {
		t.Fatalf("http config = %s (%v)", def.StepByID("h").Config, err)
	}
	var ncfg NotifyConfig
	if err := json.Unmarshal(def.StepByID("n").Config, &ncfg); err != nil || ncfg.Level != "warning" {
		t.Fatalf("notify config = %s (%v)", def.StepByID("n").Config, err)
	}
	var gcfg RobotTaskConfig
	if err := json.Unmarshal(def.StepByID("goal").Config, &gcfg); err != nil || !strings.Contains(string(gcfg.Goal), "{{steps.sub.flowRunId}}") {
		t.Fatalf("robot_task goal config = %s (%v)", def.StepByID("goal").Config, err)
	}

	bad := []struct {
		name string
		raw  string
		want string
	}{
		{"sub_flow 缺 flowId", `{"steps":[{"id":"a","type":"sub_flow","config":{}}]}`, "缺少 flowId"},
		{"sub_flow params 非对象", `{"steps":[{"id":"a","type":"sub_flow","config":{"flowId":"f","params":[1,2]}}]}`, "JSON 对象"},
		{"http 方法非法", `{"steps":[{"id":"a","type":"http","config":{"method":"TRACE","url":"https://x"}}]}`, "HTTP 方法"},
		{"http 静态 url 非法", `{"steps":[{"id":"a","type":"http","config":{"url":"ftp://x/y"}}]}`, "url"},
		{"http 模板语法非法", `{"steps":[{"id":"a","type":"http","config":{"url":"http://x/{{params.bin"}}]}`, "模板"},
		{"http 头含换行", `{"steps":[{"id":"a","type":"http","config":{"url":"http://x","headers":{"X-A":"a\nb"}}}]}`, "请求头"},
		{"notify 空内容", `{"steps":[{"id":"a","type":"notify","config":{"content":"  "}}]}`, "通知内容"},
		{"notify 模板非法", `{"steps":[{"id":"a","type":"notify","config":{"content":"{{params.x"}}]}`, "模板"},
		{"robot goal 非对象", `{"steps":[{"id":"a","type":"robot_task","config":{"taskDefId":"d","goal":[1]}}]}`, "JSON 对象"},
		{"robot goal 模板非法", `{"steps":[{"id":"a","type":"robot_task","config":{"taskDefId":"d","goal":{"x":"{{params.x"}}}]}`, "模板"},
		{"write_point 值模板非法", `{"steps":[{"id":"a","type":"write_point","config":{"deviceId":"d","items":[{"deviceAddressId":"x","value":"{{params.x"}]}}]}`, "模板"},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseDefinition([]byte(tt.raw))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v，期望包含 %q", err, tt.want)
			}
		})
	}
	if got := EffectiveTimeout(&StepDef{Type: StepTypeHTTP}); got != 10*time.Second {
		t.Errorf("http 默认超时 = %v", got)
	}
	if got := EffectiveTimeout(&StepDef{Type: StepTypeNotify}); got != 15*time.Second {
		t.Errorf("notify 默认超时 = %v", got)
	}
}

// ---------- 模板渲染 ----------

func TestRenderTemplate(t *testing.T) {
	env := scriptEnv{
		runID:       "run-1",
		flowID:      "f-1",
		flowName:    "上料",
		source:      "alarm",
		operator:    "op",
		paramsJSON:  `{"bin":"B7","n":3}`,
		contextJSON: `{"steps":{"prev":{"ok":true,"url":"http://x"}}}`,
	}
	data, err := env.templateData()
	if err != nil {
		t.Fatal(err)
	}
	got, err := renderString("bin={{params.bin}} n={{params.n}} ok={{steps.prev.ok}} run={{run.flowName}}", data)
	if err != nil {
		t.Fatal(err)
	}
	if got != "bin=B7 n=3 ok=true run=上料" {
		t.Fatalf("渲染 = %q", got)
	}
	if _, err := renderString("{{params.missing}}", data); err == nil {
		t.Fatal("缺失参数应报错")
	}
	rendered, err := renderJSONRaw([]byte(`{"bin":"{{params.bin}}","meta":{"url":"{{steps.prev.url}}"}}`), data)
	if err != nil {
		t.Fatal(err)
	}
	m := rendered.(map[string]any)
	if m["bin"] != "B7" || m["meta"].(map[string]any)["url"] != "http://x" {
		t.Fatalf("JSON 渲染 = %+v", rendered)
	}
}

// ---------- http 步骤 ----------

func TestEngineHTTPStep(t *testing.T) {
	type gotReq struct {
		method, path, token, body string
	}
	gotCh := make(chan gotReq, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotCh <- gotReq{method: r.Method, path: r.URL.Path, token: r.Header.Get("X-Token"), body: string(b)}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","seq":2}`))
	}))
	defer srv.Close()

	db := newFlowTestDB(t)
	e := startFlowTestEngine(t, db, &fakeWriter{}, nil)
	def := fmt.Sprintf(`{"steps":[
		{"id":"h","type":"http","config":{
			"method":"POST",
			"url":"%s/jobs/{{params.id}}",
			"headers":{"X-Token":"tok-{{params.id}}"},
			"body":"{\"id\":\"{{params.id}}\",\"name\":\"{{params.name}}\"}"
		}}
	]}`, srv.URL)
	submitRunParams(t, e, "run-http", def, `{"id":"42","name":"工件A"}`)
	waitRunStatus(t, db, "run-http", po.FlowSucceeded)

	got := <-gotCh
	if got.method != "POST" || got.path != "/jobs/42" || got.token != "tok-42" || got.body != `{"id":"42","name":"工件A"}` {
		t.Fatalf("请求 = %+v", got)
	}
	var run po.FlowRun
	if err := db.Where("id = ?", "run-http").First(&run).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run.ContextJSON, `"statusCode":200`) || !strings.Contains(run.ContextJSON, `"status":"ok"`) {
		t.Fatalf("HTTP 输出未写入上下文: %s", run.ContextJSON)
	}

	// 非 2xx 判失败。
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer failSrv.Close()
	failDef := fmt.Sprintf(`{"steps":[{"id":"h","type":"http","config":{"url":"%s/x"}}]}`, failSrv.URL)
	submitRun(t, e, "run-http-fail", failDef)
	waitRunStatus(t, db, "run-http-fail", po.FlowFailed)
	var sr po.FlowStepRun
	if err := db.Where("run_id = ? AND step_id = ?", "run-http-fail", "h").First(&sr).Error; err != nil {
		t.Fatal(err)
	}
	if sr.Status != po.FlowStepFailed || !strings.Contains(sr.Message, "500") {
		t.Fatalf("失败步骤 = %q / %q", sr.Status, sr.Message)
	}
}

// ---------- notify 步骤 ----------

func TestEngineNotifyStep(t *testing.T) {
	var mu sync.Mutex
	var payloads []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		mu.Lock()
		payloads = append(payloads, m)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	db := newFlowTestDB(t)
	if err := db.Create(&po.AlarmWebhook{
		ID: "wh-1", Name: "值班群", Type: "custom", URL: srv.URL, MsgType: "markdown", Status: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}
	e := startFlowTestEngine(t, db, &fakeWriter{}, nil)
	def := `{"steps":[
		{"id":"n","type":"notify","config":{"webhookId":"wh-1","title":"上料 {{params.bin}}","content":"子流程完成：{{steps.prev.result}}","level":"info"}}
	]}`
	// 先用一个前置步骤产生 steps.prev 输出，便于验证模板。
	def = `{"steps":[
		{"id":"prev","type":"script","config":{"script":"function run(ctx){ return {result: ctx.params.bin} }"},"next":"n"},
		{"id":"n","type":"notify","config":{"webhookId":"wh-1","title":"上料 {{params.bin}}","content":"子流程完成：{{steps.prev.result}}","level":"info"}}
	]}`
	submitRunParams(t, e, "run-notify", def, `{"bin":"B7"}`)
	waitRunStatus(t, db, "run-notify", po.FlowSucceeded)

	mu.Lock()
	if len(payloads) != 1 {
		mu.Unlock()
		t.Fatalf("webhook 收到 %d 条，期望 1", len(payloads))
	}
	p := payloads[0]
	mu.Unlock()
	if p["targetName"] != "上料 B7" || p["content"] != "子流程完成：B7" || p["level"] != "info" || p["targetType"] != "flow" || p["alarmType"] != "notify" {
		t.Fatalf("通知载荷 = %+v", p)
	}

	// 发送失败（500）步骤判失败。
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer failSrv.Close()
	if err := db.Create(&po.AlarmWebhook{
		ID: "wh-bad", Name: "坏群", Type: "custom", URL: failSrv.URL, MsgType: "markdown", Status: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}
	submitRun(t, e, "run-notify-fail", `{"steps":[{"id":"n","type":"notify","config":{"webhookId":"wh-bad","content":"x"}}]}`)
	waitRunStatus(t, db, "run-notify-fail", po.FlowFailed)
}

// ---------- sub_flow 步骤 ----------

type childCreatingLauncher struct {
	db    *gorm.DB
	mu    sync.Mutex
	calls []scheduleCall
	seq   int
}

func (f *childCreatingLauncher) StartFlow(_ context.Context, flowID string, params map[string]any,
	source, operator string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	id := fmt.Sprintf("child-%d", f.seq)
	cp := make(map[string]any, len(params))
	for k, v := range params {
		cp[k] = v
	}
	f.calls = append(f.calls, scheduleCall{flowID: flowID, source: source, operator: operator, params: cp})
	pb, _ := json.Marshal(params)
	now := time.Now().Format(dbTimeLayout)
	run := &po.FlowRun{
		ID: id, FlowID: flowID, FlowName: "child", DefinitionJSON: waitPointFlow,
		ParamsJSON: string(pb), Status: po.FlowPending, ContextJSON: "{}",
		Source: source, Operator: operator, StartedAtMS: time.Now().UnixMilli(),
		CreatedAt: now, UpdatedAt: now,
	}
	if err := f.db.Create(run).Error; err != nil {
		return "", err
	}
	return id, nil
}

func (f *childCreatingLauncher) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *childCreatingLauncher) at(i int) scheduleCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[i]
}

func waitChildCount(t *testing.T, launcher *childCreatingLauncher, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if launcher.count() >= want {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("等待子流程创建数 %d 超时", want)
}

func TestEngineSubFlowWaitsAndPropagatesOutputs(t *testing.T) {
	db := newFlowTestDB(t)
	seedWaitAddress(t, db)
	w := &fakeWriter{}
	launcher := &childCreatingLauncher{db: db}
	e := startFlowTestEngine(t, db, w, nil)
	e.BindScheduleLauncher(launcher)

	def := `{"steps":[
		{"id":"sub","type":"sub_flow","config":{"flowId":"child-flow","params":{"bin":"{{params.bin}}"}},"next":"write"},
		{"id":"write","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"a1","value":"{{steps.sub.steps.inner}}"}]}}
	]}`
	submitRunParams(t, e, "run-sub", def, `{"bin":"B7"}`)
	waitChildCount(t, launcher, 1)
	call := launcher.at(0)
	if call.flowID != "child-flow" || call.source != "sub_flow" || call.params["bin"] != "B7" {
		t.Fatalf("子流程拉起参数 = %+v", call)
	}
	// 子流程仍在运行：父流程保持 RUNNING。
	time.Sleep(80 * time.Millisecond)
	if got := runStatus(t, db, "run-sub"); got != po.FlowRunning {
		t.Fatalf("子流程未完成时父流程状态 = %q", got)
	}
	// 子流程成功后，父流程继续并拿到子流程 steps。
	if err := db.Model(&po.FlowRun{}).Where("id = ?", "child-1").Updates(map[string]any{
		"status":       po.FlowSucceeded,
		"context_json": `{"steps":{"inner":"42"}}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, db, "run-sub", po.FlowSucceeded)
	reqs := w.requests()
	if len(reqs) != 1 || reqs[0].Items[0].Value != "42" {
		t.Fatalf("父流程写点 = %+v", reqs)
	}

	// wait=false：立即成功。
	noWait := `{"steps":[{"id":"sub","type":"sub_flow","config":{"flowId":"child-flow","wait":false}}]}`
	submitRun(t, e, "run-sub-nowait", noWait)
	waitRunStatus(t, db, "run-sub-nowait", po.FlowSucceeded)
	waitChildCount(t, launcher, 2)
}

func TestEngineSubFlowFailurePropagates(t *testing.T) {
	db := newFlowTestDB(t)
	seedWaitAddress(t, db)
	launcher := &childCreatingLauncher{db: db}
	e := startFlowTestEngine(t, db, &fakeWriter{}, nil)
	e.BindScheduleLauncher(launcher)
	def := `{"steps":[{"id":"sub","type":"sub_flow","config":{"flowId":"child-flow"}}]}`
	submitRun(t, e, "run-sub-fail", def)
	waitChildCount(t, launcher, 1)
	if err := db.Model(&po.FlowRun{}).Where("id = ?", "child-1").Updates(map[string]any{
		"status":         po.FlowFailed,
		"failure_reason": "子任务爆炸",
	}).Error; err != nil {
		t.Fatal(err)
	}
	waitRunStatus(t, db, "run-sub-fail", po.FlowFailed)
	var sr po.FlowStepRun
	if err := db.Where("run_id = ? AND step_id = ?", "run-sub-fail", "sub").First(&sr).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sr.Message, "子任务爆炸") {
		t.Fatalf("子流程失败原因未透传: %q", sr.Message)
	}
}

// ---------- 模板写入与 robot_task goal 覆盖 ----------

type fakeGoalRobotTasks struct {
	mu     sync.Mutex
	reqs   []*dto.ExecuteRobotTaskRunDTO
	cancel []string
}

func (f *fakeGoalRobotTasks) Execute(_ context.Context, req *dto.ExecuteRobotTaskRunDTO, _, _ string) (*vo.RobotTaskRunVO, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *req
	f.reqs = append(f.reqs, &cp)
	return &vo.RobotTaskRunVO{ID: "rt-goal", Status: po.RobotTaskRunning}, nil
}

func (f *fakeGoalRobotTasks) GetRun(_ context.Context, id string) (*vo.RobotTaskRunVO, error) {
	return &vo.RobotTaskRunVO{ID: id, Status: po.RobotTaskSucceeded, GoalID: "g-1", ResultJSON: `{"ok":true}`}, nil
}

func (f *fakeGoalRobotTasks) Cancel(_ context.Context, id, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancel = append(f.cancel, id)
	return nil
}

func TestEngineTemplateWriteAndRobotGoal(t *testing.T) {
	db := newFlowTestDB(t)
	w := &fakeWriter{}
	rt := &fakeGoalRobotTasks{}
	e := startFlowTestEngine(t, db, w, rt)
	def := `{"steps":[
		{"id":"write","type":"write_point","config":{"deviceId":"plc1","items":[{"deviceAddressId":"a1","value":"bin-{{params.bin}}"}]},"next":"load"},
		{"id":"load","type":"robot_task","config":{"taskDefId":"def-1","goal":{"bin":"{{params.bin}}","step":"write"}}}
	]}`
	submitRunParams(t, e, "run-tpl", def, `{"bin":"A1"}`)
	waitRunStatus(t, db, "run-tpl", po.FlowSucceeded)

	reqs := w.requests()
	if len(reqs) != 1 || reqs[0].Items[0].Value != "bin-A1" {
		t.Fatalf("模板写点 = %+v", reqs)
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.reqs) != 1 {
		t.Fatalf("机器人任务请求数 = %d", len(rt.reqs))
	}
	var goal map[string]string
	if err := json.Unmarshal(rt.reqs[0].GoalOverride, &goal); err != nil {
		t.Fatalf("GoalOverride = %s (%v)", rt.reqs[0].GoalOverride, err)
	}
	if goal["bin"] != "A1" || goal["step"] != "write" {
		t.Fatalf("goal = %+v", goal)
	}
}

// ---------- 报警触发流程 ----------

func TestEngineAlarmTriggerFiresFlows(t *testing.T) {
	db := newFlowTestDB(t)
	launcher := &fakeScheduleLauncher{}
	active := &po.FlowAlarmTrigger{
		ID: "at-1", Name: "设备断联通知", FlowID: "flow-a", FlowName: "a",
		OnStatus: AlarmOnActive, AlarmTypesJSON: `["offline"]`, TargetTypesJSON: `["device"]`,
		LevelsJSON: `[]`, ParamsJSON: `{"k":"v"}`, Status: 1,
	}
	cleared := &po.FlowAlarmTrigger{
		ID: "at-2", Name: "设备恢复", FlowID: "flow-b", FlowName: "b",
		OnStatus: AlarmOnCleared, AlarmTypesJSON: `["offline"]`, TargetTypesJSON: `["device"]`,
		LevelsJSON: `[]`, ParamsJSON: `{}`, Status: 1,
	}
	cleared.AlarmTypesJSON = `[]`
	for _, row := range []*po.FlowAlarmTrigger{active, cleared} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	e := NewEngine(db)
	e.startupGrace = 0
	e.tickInterval = 20 * time.Millisecond
	e.BindScheduleLauncher(launcher)
	if err := e.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(e.Stop)

	health := alarm.Event{
		AlarmID: "a-1", TargetID: "d-1", TargetName: "PLC1", TargetType: alarm.TypeDevice,
		AlarmType: alarm.TypeOffline, Level: "warning", Content: "设备 PLC1 断联",
		Status: alarm.StatusActive, FirstOccurTime: "2026-12-17 10:00:00",
		OccurredAt: time.Now(),
	}
	e.Notify(health)
	waitLauncherCalls(t, launcher, 1)
	call := launcher.at(0)
	if call.flowID != "flow-a" || call.source != "alarm" || call.operator != "设备断联通知" {
		t.Fatalf("报警触发调用 = %+v", call)
	}
	if call.params["k"] != "v" || call.params["alarmId"] != "a-1" || call.params["content"] != "设备 PLC1 断联" ||
		call.params["targetName"] != "PLC1" || call.params["alarmTriggerId"] != "at-1" {
		t.Fatalf("报警触发参数 = %+v", call.params)
	}
	var got po.FlowAlarmTrigger
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_ = db.Where("id = ?", "at-1").First(&got).Error
		if got.LastRunID != "" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if got.LastRunID != "run-1" || got.LastError != "" || got.LastFiredAtMS == 0 {
		t.Fatalf("回写 = runId %q err %q fired %d", got.LastRunID, got.LastError, got.LastFiredAtMS)
	}

	// 不匹配目标类型的事件不触发。
	channelEv := health
	channelEv.TargetType = alarm.TypeChannel
	e.Notify(channelEv)
	time.Sleep(80 * time.Millisecond)
	if n := launcher.count(); n != 1 {
		t.Fatalf("不匹配事件触发了流程，次数 = %d", n)
	}

	// 恢复事件只触发 onStatus=cleared 的配置。
	recoverEv := health
	recoverEv.AlarmType = alarm.TypeRecover
	recoverEv.Status = alarm.StatusCleared
	recoverEv.Content = "设备 PLC1 恢复通信"
	e.Notify(recoverEv)
	waitLauncherCalls(t, launcher, 2)
	second := launcher.at(1)
	if second.flowID != "flow-b" || second.operator != "设备恢复" {
		t.Fatalf("恢复事件触发 = %+v", second)
	}
	time.Sleep(60 * time.Millisecond)
	if n := launcher.count(); n != 2 {
		t.Fatalf("恢复事件触发了多余流程，次数 = %d", n)
	}
}

func waitLauncherCalls(t *testing.T, launcher *fakeScheduleLauncher, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if launcher.count() >= want {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("等待流程拉起次数 %d 超时，当前 %d", want, launcher.count())
}
