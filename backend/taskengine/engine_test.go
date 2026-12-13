// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package taskengine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ellisata/iot-gateway-sdk/driver"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"iot-gateway/collector"
	"iot-gateway/model/dto"
	"iot-gateway/model/po"
	"iot-gateway/model/vo"
)

type fakeDispatcher struct {
	mu   sync.Mutex
	reqs []*dto.ControlDTO
	fail bool
}

func (f *fakeDispatcher) Write(_ context.Context, req *dto.ControlDTO, _, _ string) (*vo.ControlResultVO, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	fail := f.fail
	f.mu.Unlock()
	if fail {
		return nil, errors.New("write failed")
	}
	res := &vo.ControlResultVO{DeviceID: req.DeviceID}
	for _, it := range req.Items {
		res.Results = append(res.Results, vo.ControlItemResultVO{AddressID: it.DeviceAddressID, OK: true})
	}
	return res, nil
}

func (f *fakeDispatcher) requests() []*dto.ControlDTO {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*dto.ControlDTO(nil), f.reqs...)
}

func newEngineDB(t *testing.T) *gorm.DB {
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
	if err := db.AutoMigrate(&po.RobotTask{}, &po.RobotTaskEvent{}); err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	return db
}

func newTask(id string, timeoutMS int) *po.RobotTask {
	return &po.RobotTask{
		ID:               id,
		TaskType:         "pick",
		Status:           po.RobotTaskPending,
		TargetDeviceID:   "dev-1",
		StatusAddressID:  "state-1",
		CommandItemsJSON: `[{"deviceAddressId":"cmd-1","value":"1"}]`,
		TimeoutMS:        timeoutMS,
		Source:           "test",
		Operator:         "tester",
	}
}

func dbStatus(t *testing.T, db *gorm.DB, id string) string {
	t.Helper()
	var task po.RobotTask
	if err := db.Select("status").Where("id = ?", id).First(&task).Error; err != nil {
		t.Fatalf("load task %s: %v", id, err)
	}
	return task.Status
}

func waitStatus(t *testing.T, db *gorm.DB, id, want string) {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if dbStatus(t, db, id) == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("等待任务 %s 状态 %s 超时，当前 %s", id, want, dbStatus(t, db, id))
}

func record(value string, at time.Time) collector.CollectedRecord {
	return collector.CollectedRecord{
		DeviceID:        "dev-1",
		DeviceAddressID: "state-1",
		Value:           value,
		Quality:         driver.QualityGood,
		CollectedAt:     at.Format(collectedAtLayout),
	}
}

func TestEngineLifecycle(t *testing.T) {
	db := newEngineDB(t)
	e := NewEngine(db)
	fd := &fakeDispatcher{}
	e.BindDispatcher(fd)
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	defer e.Stop()

	if err := e.Submit(context.Background(), newTask("t1", 5000)); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, db, "t1", po.RobotTaskRunning)

	reqs := fd.requests()
	if len(reqs) != 1 || reqs[0].DeviceID != "dev-1" {
		t.Fatalf("下发请求 = %+v", reqs)
	}
	if len(reqs[0].Items) != 1 || reqs[0].Items[0].DeviceAddressID != "cmd-1" {
		t.Fatalf("下发项 = %+v", reqs[0].Items)
	}

	e.PushRecords([]collector.CollectedRecord{record("EXECUTING", time.Now())})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var task po.RobotTask
		_ = db.Select("last_state").Where("id = ?", "t1").First(&task).Error
		if task.LastState == "EXECUTING" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	e.PushRecords([]collector.CollectedRecord{record("SUCCEEDED", time.Now())})
	waitStatus(t, db, "t1", po.RobotTaskSucceeded)

	var events int64
	if err := db.Model(&po.RobotTaskEvent{}).Where("task_id = ?", "t1").Count(&events).Error; err != nil {
		t.Fatal(err)
	}
	if events != 2 {
		t.Errorf("事件数 = %d，期望 PENDING→RUNNING 与 RUNNING→SUCCEEDED 两条", events)
	}
}

// TestEngineIgnoresStaleState 上一个任务遗留的 SUCCEEDED 不能被当成本次结果：
// 记录时间早于任务下发时间的样本必须丢弃。
func TestEngineIgnoresStaleState(t *testing.T) {
	db := newEngineDB(t)
	e := NewEngine(db)
	e.BindDispatcher(&fakeDispatcher{})
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	defer e.Stop()

	if err := e.Submit(context.Background(), newTask("t1", 5000)); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, db, "t1", po.RobotTaskRunning)

	e.PushRecords([]collector.CollectedRecord{record("SUCCEEDED", time.Now().Add(-time.Minute))})
	time.Sleep(300 * time.Millisecond)
	if got := dbStatus(t, db, "t1"); got != po.RobotTaskRunning {
		t.Fatalf("旧状态不应结束任务，当前 = %s", got)
	}

	e.PushRecords([]collector.CollectedRecord{record("SUCCEEDED", time.Now())})
	waitStatus(t, db, "t1", po.RobotTaskSucceeded)
}

func TestEngineTimeout(t *testing.T) {
	db := newEngineDB(t)
	e := NewEngine(db)
	e.BindDispatcher(&fakeDispatcher{})
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	defer e.Stop()

	if err := e.Submit(context.Background(), newTask("t1", 100)); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, db, "t1", po.RobotTaskTimeout)
}

func TestEngineCancelPending(t *testing.T) {
	db := newEngineDB(t)
	e := NewEngine(db)

	task := newTask("t1", 5000)
	if err := db.Create(task).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.Cancel(context.Background(), "t1", "tester"); err != nil {
		t.Fatal(err)
	}
	if got := dbStatus(t, db, "t1"); got != po.RobotTaskCancelled {
		t.Fatalf("状态 = %s", got)
	}
}

func TestEngineCancelRunningRequiresPoint(t *testing.T) {
	db := newEngineDB(t)
	e := NewEngine(db)
	fd := &fakeDispatcher{}
	e.BindDispatcher(fd)

	task := newTask("t1", 5000)
	task.Status = po.RobotTaskRunning
	if err := db.Create(task).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.Cancel(context.Background(), "t1", "tester"); !errors.Is(err, ErrCancelUnsupported) {
		t.Fatalf("没有取消点位应返回 ErrCancelUnsupported，实际 %v", err)
	}

	task.CancelAddressID = "cancel-1"
	if err := db.Model(&po.RobotTask{}).Where("id = ?", "t1").
		Update("cancel_address_id", "cancel-1").Error; err != nil {
		t.Fatal(err)
	}
	if err := e.Cancel(context.Background(), "t1", "tester"); err != nil {
		t.Fatal(err)
	}
	reqs := fd.requests()
	if len(reqs) != 1 || len(reqs[0].Items) != 1 || reqs[0].Items[0].DeviceAddressID != "cancel-1" {
		t.Fatalf("取消请求 = %+v", reqs)
	}
	if got := dbStatus(t, db, "t1"); got != po.RobotTaskCancelled {
		t.Fatalf("状态 = %s", got)
	}
}

// ==================== 原生动作模式 ====================

type fakeActionDispatcher struct {
	mu       sync.Mutex
	sends    []driver.ActionRequest
	cancels  []driver.ActionRef
	handle   driver.ActionHandle
	statuses map[string]driver.ActionStatus
}

func (f *fakeActionDispatcher) SendAction(_ context.Context, deviceID string, req driver.ActionRequest, _, _ string) (driver.ActionHandle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sends = append(f.sends, req)
	if f.handle.Name != "" {
		return f.handle, nil
	}
	return driver.ActionHandle{Name: req.Name, GoalID: "goal-" + req.Name, Accepted: true}, nil
}

func (f *fakeActionDispatcher) CancelAction(_ context.Context, _ string, ref driver.ActionRef, _, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancels = append(f.cancels, ref)
	return nil
}

func (f *fakeActionDispatcher) ActionStatus(_ context.Context, _ string, refs []driver.ActionRef) ([]driver.ActionStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]driver.ActionStatus, len(refs))
	for i, ref := range refs {
		if st, ok := f.statuses[ref.GoalID]; ok {
			out[i] = st
		} else {
			out[i] = driver.ActionStatus{Name: ref.Name, GoalID: ref.GoalID, State: driver.ActionStateUnknown}
		}
	}
	return out, nil
}

func (f *fakeActionDispatcher) setStatus(goalID string, st driver.ActionStatus) {
	f.mu.Lock()
	if f.statuses == nil {
		f.statuses = make(map[string]driver.ActionStatus)
	}
	f.statuses[goalID] = st
	f.mu.Unlock()
}

func (f *fakeActionDispatcher) sendsSnapshot() []driver.ActionRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]driver.ActionRequest(nil), f.sends...)
}

func (f *fakeActionDispatcher) cancelsSnapshot() []driver.ActionRef {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]driver.ActionRef(nil), f.cancels...)
}

func newActionTask(id string, timeoutMS int) *po.RobotTask {
	return &po.RobotTask{
		ID:             id,
		TaskType:       "pick_place",
		Status:         po.RobotTaskPending,
		TargetDeviceID: "dev-1",
		ActionName:     "/pick",
		GoalJSON:       `{"x":1}`,
		TimeoutMS:      timeoutMS,
		Source:         "test",
		Operator:       "tester",
	}
}

func waitGoalID(t *testing.T, db *gorm.DB, id, want string) {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		var task po.RobotTask
		_ = db.Select("goal_id").Where("id = ?", id).First(&task).Error
		if task.GoalID == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	var task po.RobotTask
	_ = db.Select("goal_id").Where("id = ?", id).First(&task).Error
	t.Fatalf("等待任务 %s 的 goalId=%s 超时，当前 %q", id, want, task.GoalID)
}

func TestEngineActionLifecycle(t *testing.T) {
	db := newEngineDB(t)
	e := NewEngine(db)
	fd := &fakeDispatcher{}
	fad := &fakeActionDispatcher{}
	e.BindDispatcher(fd)
	e.BindActionDispatcher(fad)
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	defer e.Stop()

	if err := e.Submit(context.Background(), newActionTask("a1", 10000)); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, db, "a1", po.RobotTaskRunning)
	waitGoalID(t, db, "a1", "goal-/pick")

	sends := fad.sendsSnapshot()
	if len(sends) != 1 || sends[0].Name != "/pick" || sends[0].GoalJSON != `{"x":1}` {
		t.Fatalf("动作下发 = %+v", sends)
	}
	if reqs := fd.requests(); len(reqs) != 0 {
		t.Fatalf("动作模式不应下点位，实际 %+v", reqs)
	}

	fad.setStatus("goal-/pick", driver.ActionStatus{
		Name: "/pick", GoalID: "goal-/pick",
		State: driver.ActionStateExecuting, FeedbackJSON: `{"ratio":0.5}`,
	})
	e.pollActions()
	var mid po.RobotTask
	if err := db.Where("id = ?", "a1").First(&mid).Error; err != nil {
		t.Fatal(err)
	}
	if mid.LastState != driver.ActionStateExecuting || mid.LastFeedbackJSON != `{"ratio":0.5}` {
		t.Fatalf("中间状态 = %+v", mid)
	}

	fad.setStatus("goal-/pick", driver.ActionStatus{
		Name: "/pick", GoalID: "goal-/pick",
		State: driver.ActionStateSucceeded, ResultJSON: `{"ok":true}`,
	})
	e.pollActions()
	waitStatus(t, db, "a1", po.RobotTaskSucceeded)

	var done po.RobotTask
	if err := db.Where("id = ?", "a1").First(&done).Error; err != nil {
		t.Fatal(err)
	}
	if done.ResultJSON != `{"ok":true}` || done.LastState != driver.ActionStateSucceeded {
		t.Fatalf("终态 = %+v", done)
	}
}

func TestEngineActionRejected(t *testing.T) {
	db := newEngineDB(t)
	e := NewEngine(db)
	fad := &fakeActionDispatcher{handle: driver.ActionHandle{
		Name: "/pick", Accepted: false, Message: "same action is busy",
	}}
	e.BindActionDispatcher(fad)
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	defer e.Stop()

	if err := e.Submit(context.Background(), newActionTask("a1", 5000)); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, db, "a1", po.RobotTaskFailed)

	var task po.RobotTask
	if err := db.Where("id = ?", "a1").First(&task).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(task.Message, "same action is busy") {
		t.Fatalf("失败原因 = %q", task.Message)
	}
}

func TestEngineActionCancel(t *testing.T) {
	db := newEngineDB(t)
	e := NewEngine(db)
	fad := &fakeActionDispatcher{}
	e.BindActionDispatcher(fad)
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	defer e.Stop()

	if err := e.Submit(context.Background(), newActionTask("a1", 10000)); err != nil {
		t.Fatal(err)
	}
	waitGoalID(t, db, "a1", "goal-/pick")

	if err := e.Cancel(context.Background(), "a1", "tester"); err != nil {
		t.Fatal(err)
	}
	if got := dbStatus(t, db, "a1"); got != po.RobotTaskCancelled {
		t.Fatalf("状态 = %s", got)
	}
	cancels := fad.cancelsSnapshot()
	if len(cancels) != 1 || cancels[0].GoalID != "goal-/pick" {
		t.Fatalf("取消请求 = %+v", cancels)
	}
}

func TestEngineActionTimeout(t *testing.T) {
	db := newEngineDB(t)
	e := NewEngine(db)
	fad := &fakeActionDispatcher{}
	e.BindActionDispatcher(fad)
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	defer e.Stop()

	task := newActionTask("a1", 1000)
	if err := e.Submit(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, db, "a1", po.RobotTaskTimeout)
}
