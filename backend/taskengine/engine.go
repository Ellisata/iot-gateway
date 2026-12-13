// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

// Package taskengine 机器人任务编排引擎。
//
// 它只做一件事：把一个"下发任务"变成可跟踪的生命周期。
//   - 创建后异步经 control 服务下发命令点位（复用设备锁/审计/限流/幂等）；
//   - 作为 collector.RecordSink 消费采集记录，从状态点位（ROS 2 行为
//     action:/名称#_state）读出 ACCEPTED/EXECUTING/SUCCEEDED 等状态；
//   - 终态写回任务表并记录事件；超时由独立巡检兜底。
//
// 引擎不直接调用 collector / control 服务：下发能力由 main 通过
// BindDispatcher 延迟绑定，避免 collector → RecordSink → taskengine →
// ControlService → collector 的构造环（与 triggerrule 的 BindCollector 同构）。
package taskengine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/Ellisata/iot-gateway-sdk/driver"
	"gorm.io/gorm"

	"iot-gateway/collector"
	"iot-gateway/logger"
	"iot-gateway/model/dto"
	"iot-gateway/model/po"
	"iot-gateway/model/vo"
)

// Dispatcher 下发入口。生产实现是 *service.ControlService。
type Dispatcher interface {
	Write(ctx context.Context, req *dto.ControlDTO, source, operator string) (*vo.ControlResultVO, error)
}

var (
	// ErrTaskNotActive 任务不存在或已结束，不能取消。
	ErrTaskNotActive = errors.New("任务不存在或已结束")
	// ErrCancelUnsupported 执行中的任务没有配置取消点位。
	ErrCancelUnsupported = errors.New("该任务未配置取消点位，无法取消执行中的任务")
)

const (
	// collectedAtLayout 与 collector.record.go 的记录时间格式一致。
	collectedAtLayout = "2006-01-02 15:04:05.000"
	// dbTimeLayout 与迁移里的 datetime('now','localtime') 输出一致。
	dbTimeLayout = "2006-01-02 15:04:05"

	dispatchQueueSize = 128
	evalQueueSize     = 256
	evalWorkerCount   = 2
	sweepInterval     = 2 * time.Second
	pendingScanPeriod = 5 * time.Second
	// startupGrace 启动后先让插件与采集引擎就绪，再补发重启前遗留的 PENDING 任务。
	startupGrace = 10 * time.Second
	opTimeout    = 10 * time.Second
)

// activeTask 一条 RUNNING 任务的内存索引。
type activeTask struct {
	taskID      string
	deviceID    string
	startedAtMS int64

	mu        sync.Mutex
	lastState string
}

type evalEvent struct {
	taskID      string
	value       string
	collectedAt string
}

// Engine 机器人任务引擎。
type Engine struct {
	db *gorm.DB

	mu         sync.RWMutex
	dispatcher Dispatcher
	byKey      map[string]*activeTask // deviceID\x00statusAddressID → task
	byTask     map[string]*activeTask // taskID → task

	queued sync.Map // taskID → struct{}

	dispatchCh chan string
	evalCh     chan evalEvent

	done    chan struct{}
	wg      sync.WaitGroup
	startMu sync.Mutex
	running bool
}

// NewEngine 创建任务引擎（Wire provider）。
func NewEngine(db *gorm.DB) *Engine {
	return &Engine{
		db:         db,
		byKey:      make(map[string]*activeTask),
		byTask:     make(map[string]*activeTask),
		dispatchCh: make(chan string, dispatchQueueSize),
		evalCh:     make(chan evalEvent, evalQueueSize),
		done:       make(chan struct{}),
	}
}

// BindDispatcher 绑定下发器。必须在 Start 之前或任务下发之前调用。
func (e *Engine) BindDispatcher(d Dispatcher) {
	e.mu.Lock()
	e.dispatcher = d
	e.mu.Unlock()
}

func (e *Engine) getDispatcher() Dispatcher {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.dispatcher
}

// Start 启动下发 worker、状态评估 worker 与超时巡检。
//
// 启动时把遗留的 RUNNING 任务判为失败（goal 随上一条链路丢失），并把
// PENDING 任务交给周期扫描补发 —— 不在 Start 里立即下发，避免插件与采集引擎
// 尚未就绪时把任务打成失败。
func (e *Engine) Start() error {
	e.startMu.Lock()
	defer e.startMu.Unlock()
	if e.running {
		return nil
	}
	e.reconcileOnStart()

	e.running = true
	e.wg.Add(1)
	go e.dispatchWorker()
	for i := 0; i < evalWorkerCount; i++ {
		e.wg.Add(1)
		go e.evalWorker()
	}
	e.wg.Add(1)
	go e.sweepLoop()
	return nil
}

// Stop 停止所有 worker。可重复调用。
func (e *Engine) Stop() {
	e.startMu.Lock()
	defer e.startMu.Unlock()
	if !e.running {
		return
	}
	e.running = false
	close(e.done)
	e.wg.Wait()
}

// reconcileOnStart 把上一进程遗留的 RUNNING 任务判为失败。
func (e *Engine) reconcileOnStart() {
	var rows []po.RobotTask
	if err := e.db.Where("status = ?", po.RobotTaskRunning).Find(&rows).Error; err != nil {
		logger.Error("taskengine: 读取遗留 RUNNING 任务失败: %v", err)
		return
	}
	for i := range rows {
		e.finish(&rows[i], po.RobotTaskFailed, "网关重启，执行中的任务状态丢失", "")
	}
}

// Submit 落库并排队下发。返回前任务已持久化。
func (e *Engine) Submit(ctx context.Context, task *po.RobotTask) error {
	now := time.Now().Format(dbTimeLayout)
	task.CreatedAt = now
	task.UpdatedAt = now
	if err := e.db.WithContext(ctx).Create(task).Error; err != nil {
		return err
	}
	e.enqueue(task.ID)
	return nil
}

func (e *Engine) enqueue(taskID string) {
	if _, loaded := e.queued.LoadOrStore(taskID, struct{}{}); loaded {
		return
	}
	select {
	case e.dispatchCh <- taskID:
	case <-e.done:
		e.queued.Delete(taskID)
	default:
		// 队列满：丢掉内存标记，周期扫描会在下一轮重试。
		e.queued.Delete(taskID)
	}
}

func (e *Engine) dispatchWorker() {
	defer e.wg.Done()
	for {
		select {
		case <-e.done:
			return
		case taskID := <-e.dispatchCh:
			e.queued.Delete(taskID)
			e.dispatchOne(taskID)
		}
	}
}

func (e *Engine) dispatchOne(taskID string) {
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()

	var task po.RobotTask
	if err := e.db.WithContext(ctx).Where("id = ?", taskID).First(&task).Error; err != nil {
		return
	}
	if task.Status != po.RobotTaskPending {
		return
	}

	var items []po.RobotTaskItem
	if err := json.Unmarshal([]byte(task.CommandItemsJSON), &items); err != nil || len(items) == 0 {
		e.finish(&task, po.RobotTaskFailed, "任务下发项为空或格式错误", "")
		return
	}
	disp := e.getDispatcher()
	if disp == nil {
		e.finish(&task, po.RobotTaskFailed, "任务引擎未绑定下发器", "")
		return
	}

	nowMS := time.Now().UnixMilli()
	deadline := int64(0)
	if task.TimeoutMS > 0 {
		deadline = nowMS + int64(task.TimeoutMS)
	}
	// 条件更新：并发取消/重复投递时只有一个 worker 能把 PENDING 推进到 RUNNING。
	res := e.db.WithContext(ctx).Model(&po.RobotTask{}).
		Where("id = ? AND status = ?", task.ID, po.RobotTaskPending).
		Updates(map[string]any{
			"status":         po.RobotTaskRunning,
			"started_at_ms":  nowMS,
			"deadline_at_ms": deadline,
			"updated_at":     time.Now().Format(dbTimeLayout),
		})
	if res.Error != nil {
		logger.Error("taskengine: 推进任务 %s 到 RUNNING 失败: %v", task.ID, res.Error)
		return
	}
	if res.RowsAffected == 0 {
		return
	}
	task.Status = po.RobotTaskRunning
	e.addEvent(task.ID, po.RobotTaskPending, po.RobotTaskRunning, "", "")
	e.activate(&task, nowMS)

	req := &dto.ControlDTO{
		DeviceID:  task.TargetDeviceID,
		RequestID: "robotTask:" + task.ID,
		Items:     make([]dto.ControlItemDTO, 0, len(items)),
	}
	for _, it := range items {
		req.Items = append(req.Items, dto.ControlItemDTO{
			DeviceAddressID: it.DeviceAddressID,
			Value:           it.Value,
		})
	}

	result, err := disp.Write(ctx, req, "robot_task", task.Operator)
	if err != nil {
		e.deactivate(task.ID)
		e.finish(&task, po.RobotTaskFailed, "下发失败: "+err.Error(), "")
		return
	}
	if result != nil {
		for _, r := range result.Results {
			if !r.OK {
				e.deactivate(task.ID)
				msg := r.Message
				if msg == "" {
					msg = "设备拒绝了写入"
				}
				e.finish(&task, po.RobotTaskFailed, "下发被拒绝: "+msg, "")
				return
			}
		}
	}
}

func (e *Engine) activate(task *po.RobotTask, startedAtMS int64) {
	at := &activeTask{taskID: task.ID, deviceID: task.TargetDeviceID, startedAtMS: startedAtMS}
	key := activeKey(task.TargetDeviceID, task.StatusAddressID)
	e.mu.Lock()
	e.byKey[key] = at
	e.byTask[task.ID] = at
	e.mu.Unlock()
}

func (e *Engine) deactivate(taskID string) {
	e.mu.Lock()
	if at := e.byTask[taskID]; at != nil {
		delete(e.byTask, taskID)
		for k, v := range e.byKey {
			if v == at {
				delete(e.byKey, k)
			}
		}
	}
	e.mu.Unlock()
}

func activeKey(deviceID, addressID string) string {
	return deviceID + "\x00" + addressID
}

// PushRecords 实现 collector.RecordSink。只做内存查表与非阻塞入队，
// 绝不在这里读写数据库（采集线程不许阻塞）。
func (e *Engine) PushRecords(records []collector.CollectedRecord) {
	for i := range records {
		r := &records[i]
		if r.Quality != driver.QualityGood {
			continue
		}
		key := activeKey(r.DeviceID, r.DeviceAddressID)
		e.mu.RLock()
		at := e.byKey[key]
		e.mu.RUnlock()
		if at == nil {
			continue
		}
		select {
		case e.evalCh <- evalEvent{taskID: at.taskID, value: r.Value, collectedAt: r.CollectedAt}:
		default:
			// 队列满：下一轮采集会重发当前状态，丢弃这一次没有信息损失。
		}
	}
}

func (e *Engine) evalWorker() {
	defer e.wg.Done()
	for {
		select {
		case <-e.done:
			return
		case ev := <-e.evalCh:
			e.evaluate(ev)
		}
	}
}

func (e *Engine) evaluate(ev evalEvent) {
	e.mu.RLock()
	at := e.byTask[ev.taskID]
	e.mu.RUnlock()
	if at == nil {
		return
	}

	// 丢弃下发之前采集到的旧状态：驱动把状态点的时间戳设为该 goal 最近一次
	// 状态迁移时刻，因此上一个任务留下的 SUCCEEDED 不会被当成本次结果。
	if recMS := parseCollectedAt(ev.collectedAt); recMS > 0 && recMS < at.startedAtMS {
		return
	}

	state := strings.ToUpper(strings.TrimSpace(ev.value))
	if state == "" {
		return
	}

	at.mu.Lock()
	if state == at.lastState {
		at.mu.Unlock()
		return
	}
	at.lastState = state
	at.mu.Unlock()

	switch state {
	case "SUCCEEDED":
		e.finishByID(ev.taskID, po.RobotTaskSucceeded, "", state)
	case "ABORTED":
		e.finishByID(ev.taskID, po.RobotTaskFailed, "机器人执行失败（ABORTED）", state)
	case "CANCELED":
		e.finishByID(ev.taskID, po.RobotTaskFailed, "机器人已取消执行（CANCELED）", state)
	case "TIMEOUT":
		e.finishByID(ev.taskID, po.RobotTaskTimeout, "机器人报告执行超时", state)
	default:
		// ACCEPTED / EXECUTING / CANCELING：只更新最近状态，供排障查看。
		e.db.Model(&po.RobotTask{}).
			Where("id = ? AND status = ?", ev.taskID, po.RobotTaskRunning).
			Updates(map[string]any{
				"last_state": state,
				"updated_at": time.Now().Format(dbTimeLayout),
			})
	}
}

func (e *Engine) finishByID(taskID, status, message, state string) {
	var task po.RobotTask
	if err := e.db.Where("id = ?", taskID).First(&task).Error; err != nil {
		return
	}
	e.deactivate(taskID)
	e.finish(&task, status, message, state)
}

// finish 把任务从 RUNNING 推进到终态。条件更新保证只有一个调用方生效。
func (e *Engine) finish(task *po.RobotTask, status, message, stateValue string) {
	nowMS := time.Now().UnixMilli()
	updates := map[string]any{
		"status":         status,
		"message":        message,
		"finished_at_ms": nowMS,
		"deadline_at_ms": 0,
		"updated_at":     time.Now().Format(dbTimeLayout),
	}
	if stateValue != "" {
		updates["last_state"] = stateValue
	}
	res := e.db.Model(&po.RobotTask{}).
		Where("id = ? AND status IN ?", task.ID, []string{po.RobotTaskPending, po.RobotTaskRunning}).
		Updates(updates)
	if res.Error != nil {
		logger.Error("taskengine: 结束任务 %s 失败: %v", task.ID, res.Error)
		return
	}
	if res.RowsAffected == 0 {
		return
	}
	e.addEvent(task.ID, task.Status, status, stateValue, message)
}

// Cancel 取消任务。PENDING 直接本地取消；RUNNING 需要取消点位，先下发取消
// 命令再落终态。终态任务返回 ErrTaskNotActive。
func (e *Engine) Cancel(ctx context.Context, taskID, operator string) error {
	var task po.RobotTask
	if err := e.db.WithContext(ctx).Where("id = ?", taskID).First(&task).Error; err != nil {
		return ErrTaskNotActive
	}
	switch task.Status {
	case po.RobotTaskPending:
		e.deactivate(task.ID)
		e.finish(&task, po.RobotTaskCancelled, "任务在排队阶段被取消", "")
		return nil
	case po.RobotTaskRunning:
		if task.CancelAddressID == "" {
			return ErrCancelUnsupported
		}
		disp := e.getDispatcher()
		if disp == nil {
			return errors.New("任务引擎未绑定下发器")
		}
		req := &dto.ControlDTO{
			DeviceID:  task.TargetDeviceID,
			RequestID: "robotTaskCancel:" + task.ID,
			Items: []dto.ControlItemDTO{{
				DeviceAddressID: task.CancelAddressID,
				Value:           "1",
			}},
		}
		if _, err := disp.Write(ctx, req, "robot_task", operator); err != nil {
			return err
		}
		e.deactivate(task.ID)
		e.finish(&task, po.RobotTaskCancelled, "已向机器人下发取消命令", "CANCELING")
		return nil
	default:
		return ErrTaskNotActive
	}
}

// sweepLoop 周期补发遗留 PENDING 任务，并把超过 deadline 的 RUNNING 任务判超时。
func (e *Engine) sweepLoop() {
	defer e.wg.Done()
	startedAt := time.Now()
	ticker := time.NewTicker(sweepInterval)
	defer ticker.Stop()

	lastPendingScan := time.Time{}
	for {
		select {
		case <-e.done:
			return
		case now := <-ticker.C:
			// 启动宽限期只约束遗留 PENDING 的补发；超时巡检照常运行。
			if now.Sub(lastPendingScan) >= pendingScanPeriod && now.Sub(startedAt) >= startupGrace {
				lastPendingScan = now
				e.scanPending()
			}
			e.sweepTimeouts(now)
		}
	}
}

func (e *Engine) scanPending() {
	var rows []po.RobotTask
	if err := e.db.Select("id").Where("status = ?", po.RobotTaskPending).
		Order("created_at ASC").Limit(100).Find(&rows).Error; err != nil {
		logger.Error("taskengine: 扫描 PENDING 任务失败: %v", err)
		return
	}
	for _, r := range rows {
		e.enqueue(r.ID)
	}
}

func (e *Engine) sweepTimeouts(now time.Time) {
	var rows []po.RobotTask
	if err := e.db.Where("status = ? AND deadline_at_ms > 0 AND deadline_at_ms <= ?",
		po.RobotTaskRunning, now.UnixMilli()).Limit(100).Find(&rows).Error; err != nil {
		logger.Error("taskengine: 扫描超时任务失败: %v", err)
		return
	}
	for i := range rows {
		e.deactivate(rows[i].ID)
		e.finish(&rows[i], po.RobotTaskTimeout, "等待机器人执行结果超时", "")
	}
}

// addEvent 记录一次状态迁移。事件写入失败不影响任务状态。
func (e *Engine) addEvent(taskID, from, to, stateValue, message string) {
	ev := &po.RobotTaskEvent{
		TaskID:     taskID,
		FromStatus: from,
		ToStatus:   to,
		StateValue: stateValue,
		Message:    message,
		CreatedAt:  time.Now().Format(dbTimeLayout),
	}
	if err := e.db.Create(ev).Error; err != nil {
		logger.Error("taskengine: 写任务事件失败: %v", err)
	}
}

// parseCollectedAt 解析采集记录时间。空值或格式不符返回 0（不参与旧值过滤）。
func parseCollectedAt(s string) int64 {
	if s == "" {
		return 0
	}
	t, err := time.ParseInLocation(collectedAtLayout, s, time.Local)
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}
