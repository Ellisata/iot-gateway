// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

// Package taskengine 机器人任务编排引擎。
//
// 它只做一件事：把一个"下发任务"变成可跟踪的生命周期，支持两种执行模式：
//   - 点位模式：异步经 control 服务下发命令点位（复用设备锁/审计/限流/幂等），
//     作为 collector.RecordSink 从状态点位（ROS 2 为 action:/名称#_state）
//     读出 ACCEPTED/EXECUTING/SUCCEEDED 等状态；
//   - 动作模式：任务带 actionName，经 control 服务直接调用 driver.Actioner
//     提交 goal，按 goalId 周期查询状态/反馈/结果，取消也按 goalId 下发。
//
// 两种模式共用同一张任务表、状态机与事件轨迹；终态写回任务表，超时由独立
// 巡检兜底。
//
// 引擎不直接调用 collector / control 服务：下发能力由 main 通过
// BindDispatcher / BindActionDispatcher 延迟绑定，避免 collector → RecordSink
// → taskengine → ControlService → collector 的构造环（与 triggerrule 的
// BindCollector 同构）。
package taskengine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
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

// ActionDispatcher 原生动作入口。生产实现是 *service.ControlService。
//
// 动作任务不经过点位：SendAction 直接提交 driver.Actioner，之后按 GoalID
// 轮询状态。它与 Dispatcher 由同一个 ControlService 实现，但分开绑定：
// 任务引擎可以在只有点位能力的环境里运行（动作任务会明确失败）。
type ActionDispatcher interface {
	SendAction(ctx context.Context, deviceID string, req driver.ActionRequest, source, operator string) (driver.ActionHandle, error)
	CancelAction(ctx context.Context, deviceID string, ref driver.ActionRef, source, operator string) error
	ActionStatus(ctx context.Context, deviceID string, refs []driver.ActionRef) ([]driver.ActionStatus, error)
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
	// actionOpTimeout 提交/取消动作的时限。比点位写长：send_goal 可能排在
	// 一次在途采集之后，插件侧还有自己的 5s 调用超时。
	actionOpTimeout = 20 * time.Second
	// actionPollTimeout 单轮状态查询的时限。查询是热路径，等不到会话锁就跳过
	// 这一轮；宁可晚两秒看到终态，也不要让停机等在一次查询上。
	actionPollTimeout = 3 * time.Second
)

// activeTask 一条 RUNNING 任务的内存索引。
//
// 点位模式靠 deviceID+statusAddressID 从采集记录里找到它；动作模式靠
// deviceID+actionName+goalID 从状态轮询里找到它。两种模式不会同时设置。
type activeTask struct {
	taskID      string
	deviceID    string
	startedAtMS int64

	// 动作模式字段。
	actionName string
	goalID     string

	mu        sync.Mutex
	lastState string
	// cancelRequested 网关已经发过取消请求。终态到达时据此把设备侧
	// CANCELED 映射成任务 CANCELLED；机器人自己取消或执行失败仍按 FAILED。
	cancelRequested bool
}

// terminal 动作任务的终态映射。
func actionTerminalState(state string) (status, message string) {
	switch state {
	case driver.ActionStateSucceeded:
		return po.RobotTaskSucceeded, ""
	case driver.ActionStateAborted:
		return po.RobotTaskFailed, "机器人执行失败（ABORTED）"
	case driver.ActionStateCanceled:
		return po.RobotTaskFailed, "机器人已取消执行（CANCELED）"
	case driver.ActionStateTimeout:
		return po.RobotTaskTimeout, "机器人报告执行超时"
	default:
		return "", ""
	}
}

type evalEvent struct {
	taskID      string
	value       string
	collectedAt string
}

// Engine 机器人任务引擎。
type Engine struct {
	db *gorm.DB

	mu               sync.RWMutex
	dispatcher       Dispatcher
	actionDispatcher ActionDispatcher
	byKey            map[string]*activeTask // deviceID\x00statusAddressID → task
	byGoal           map[string]*activeTask // deviceID\x00actionName\x00goalID → task
	byTask           map[string]*activeTask // taskID → task

	// polling 保证同一时刻只有一轮动作状态轮询在飞：插件慢/离线时
	// sweepLoop 不能被一次状态查询拖住。
	polling atomic.Bool

	queued sync.Map // taskID → struct{}

	dispatchCh chan string
	evalCh     chan evalEvent

	done    chan struct{}
	wg      sync.WaitGroup
	pollWG  sync.WaitGroup
	startMu sync.Mutex
	running bool
}

// NewEngine 创建任务引擎（Wire provider）。
func NewEngine(db *gorm.DB) *Engine {
	return &Engine{
		db:         db,
		byKey:      make(map[string]*activeTask),
		byGoal:     make(map[string]*activeTask),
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

// BindActionDispatcher 绑定原生动作下发器。与 Dispatcher 一样必须在下发前绑定。
func (e *Engine) BindActionDispatcher(d ActionDispatcher) {
	e.mu.Lock()
	e.actionDispatcher = d
	e.mu.Unlock()
}

func (e *Engine) getActionDispatcher() ActionDispatcher {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.actionDispatcher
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
	// sweepLoop 已退出，不会再有新的 pollWG.Add；等待在飞的那一轮查询收尾。
	e.pollWG.Wait()
}

// reconcileOnStart 处理上一进程遗留的 RUNNING 任务。
//
// 动作任务已经拿到 goalId 时**继续跟踪**而不是直接判失败：插件进程可能
// 没重启，设备侧作业仍在执行。恢复后的任务由正常轮询/超时巡检接管；设备
// 侧已经结束的会在下一轮查询里落终态，查不到的最终由 deadline 兜底。
// 点位任务没有可查询的远端句柄，仍按原策略判失败。
func (e *Engine) reconcileOnStart() {
	var rows []po.RobotTaskRun
	if err := e.db.Where("status = ?", po.RobotTaskRunning).Find(&rows).Error; err != nil {
		logger.Error("taskengine: 读取遗留 RUNNING 任务失败: %v", err)
		return
	}
	for i := range rows {
		task := &rows[i]
		if strings.TrimSpace(task.ActionName) != "" && strings.TrimSpace(task.GoalID) != "" {
			e.restoreActionTask(task)
			continue
		}
		e.finish(task, po.RobotTaskFailed, "网关重启，执行中的任务状态丢失", "")
	}
}

// restoreActionTask 把遗留的动作任务重新挂回状态轮询。
func (e *Engine) restoreActionTask(task *po.RobotTaskRun) {
	last := strings.ToUpper(strings.TrimSpace(task.LastState))
	if last == "" {
		last = driver.ActionStateAccepted
	}
	at := &activeTask{
		taskID:          task.ID,
		deviceID:        task.TargetDeviceID,
		startedAtMS:     task.StartedAtMS,
		actionName:      task.ActionName,
		goalID:          task.GoalID,
		lastState:       last,
		cancelRequested: last == driver.ActionStateCanceling || strings.Contains(task.Message, "取消请求"),
	}
	key := goalKey(task.TargetDeviceID, task.ActionName, task.GoalID)
	e.mu.Lock()
	e.byGoal[key] = at
	e.byTask[task.ID] = at
	e.mu.Unlock()

	e.addEvent(task.ID, po.RobotTaskRunning, po.RobotTaskRunning, last,
		"网关重启，按遗留 goalId 恢复跟踪")
}

// Submit 落库并排队下发。返回前任务已持久化。
func (e *Engine) Submit(ctx context.Context, task *po.RobotTaskRun) error {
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

	var task po.RobotTaskRun
	if err := e.db.WithContext(ctx).Where("id = ?", taskID).First(&task).Error; err != nil {
		return
	}
	if task.Status != po.RobotTaskPending {
		return
	}

	actionMode := strings.TrimSpace(task.ActionName) != ""
	var items []po.RobotTaskItem
	if !actionMode {
		if err := json.Unmarshal([]byte(task.CommandItemsJSON), &items); err != nil || len(items) == 0 {
			e.finish(&task, po.RobotTaskFailed, "任务下发项为空或格式错误", "")
			return
		}
		if e.getDispatcher() == nil {
			e.finish(&task, po.RobotTaskFailed, "任务引擎未绑定下发器", "")
			return
		}
	} else if e.getActionDispatcher() == nil {
		e.finish(&task, po.RobotTaskFailed, "任务引擎未绑定动作下发器", "")
		return
	}

	nowMS := time.Now().UnixMilli()
	deadline := int64(0)
	if task.TimeoutMS > 0 {
		deadline = nowMS + int64(task.TimeoutMS)
	}
	// 条件更新：并发取消/重复投递时只有一个 worker 能把 PENDING 推进到 RUNNING。
	res := e.db.WithContext(ctx).Model(&po.RobotTaskRun{}).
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
	if actionMode {
		e.dispatchActionGoal(&task, nowMS)
		return
	}
	e.activate(&task, nowMS)

	disp := e.getDispatcher()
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

// dispatchActionGoal 提交原生动作并按 goalId 跟踪。
//
// 与点位下发共用"先把任务推进到 RUNNING，再调用设备"的顺序：这样超时巡检
// 从下发时刻开始计时，且并发取消只有一个调用方能生效。区别是动作被接受后
// 还要把 goalId 写回任务行；若写回时任务已经被取消/超时，立刻取消刚接受的
// goal，避免机器人继续执行一个网关已认定结束的作业。
func (e *Engine) dispatchActionGoal(task *po.RobotTaskRun, startedAtMS int64) {
	disp := e.getActionDispatcher()
	if disp == nil {
		e.finish(task, po.RobotTaskFailed, "任务引擎未绑定动作下发器", "")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), actionOpTimeout)
	defer cancel()

	handle, err := disp.SendAction(ctx, task.TargetDeviceID, driver.ActionRequest{
		Name:      task.ActionName,
		GoalJSON:  task.GoalJSON,
		RequestID: "robotTask:" + task.ID,
	}, "robot_task", task.Operator)
	if err != nil {
		if strings.TrimSpace(handle.GoalID) == "" {
			e.finish(task, po.RobotTaskFailed, "动作下发失败: "+err.Error(), "")
			return
		}
		// 链路失败但驱动已拿到 goalId：提交是否到达设备未知。不能判失败
		// （机器人可能已经在执行），转为按 goalId 跟踪；若一直查不到确定
		// 状态，由超时巡检兜底。
		e.trackUncertainAction(disp, task, startedAtMS, handle.GoalID, err)
		return
	}
	if !handle.Accepted {
		msg := strings.TrimSpace(handle.Message)
		if msg == "" {
			msg = "设备拒绝了动作"
		}
		e.finish(task, po.RobotTaskFailed, "动作被拒绝: "+msg, "")
		return
	}
	if handle.GoalID == "" {
		e.finish(task, po.RobotTaskFailed, "驱动接受了动作但未返回 goalId", "")
		return
	}

	res := e.db.Model(&po.RobotTaskRun{}).
		Where("id = ? AND status = ?", task.ID, po.RobotTaskRunning).
		Updates(map[string]any{
			"goal_id":    handle.GoalID,
			"last_state": driver.ActionStateAccepted,
			"updated_at": time.Now().Format(dbTimeLayout),
		})
	if res.Error != nil {
		logger.Error("taskengine: 记录任务 %s 的 goalId 失败: %v", task.ID, res.Error)
		e.cancelOrphanGoal(disp, task, handle.GoalID)
		return
	}
	if res.RowsAffected == 0 {
		// 提交期间任务被取消或超时。goal 已经被设备接受，必须尽力收回。
		e.cancelOrphanGoal(disp, task, handle.GoalID)
		return
	}

	task.GoalID = handle.GoalID
	e.activateAction(task, startedAtMS, handle.GoalID)
}

// trackUncertainAction 在 SendAction 返回链路错误、但驱动已生成 goalId 时
// 继续按 goalId 跟踪。
//
// 此时"提交是否到达设备"未知：直接判 FAILED 会让一个可能正在执行的作业
// 脱离跟踪。任务保持 RUNNING，状态查询/超时/取消都按正常路径走。
func (e *Engine) trackUncertainAction(disp ActionDispatcher, task *po.RobotTaskRun, startedAtMS int64, goalID string, cause error) {
	msg := "动作下发结果未知: " + cause.Error()
	res := e.db.Model(&po.RobotTaskRun{}).
		Where("id = ? AND status = ?", task.ID, po.RobotTaskRunning).
		Updates(map[string]any{
			"goal_id":    goalID,
			"last_state": driver.ActionStateUnknown,
			"message":    msg,
			"updated_at": time.Now().Format(dbTimeLayout),
		})
	if res.Error != nil {
		logger.Error("taskengine: 记录任务 %s 的未知 goalId 失败: %v", task.ID, res.Error)
		// 内存里仍然跟踪，至少本次进程内还能查到状态。
		task.GoalID = goalID
		e.activateAction(task, startedAtMS, goalID)
		return
	}
	if res.RowsAffected == 0 {
		// 提交期间任务被取消或超时：goal 可能已经在设备上，必须尽力收回。
		e.cancelOrphanGoal(disp, task, goalID)
		return
	}
	task.GoalID = goalID
	e.activateAction(task, startedAtMS, goalID)
	e.addEvent(task.ID, po.RobotTaskRunning, po.RobotTaskRunning, driver.ActionStateUnknown, msg)
}

// cancelOrphanGoal 取消一个"已被设备接受、但网关不再跟踪"的 goal。
func (e *Engine) cancelOrphanGoal(disp ActionDispatcher, task *po.RobotTaskRun, goalID string) {
	ctx, cancel := context.WithTimeout(context.Background(), actionOpTimeout)
	defer cancel()
	if err := disp.CancelAction(ctx, task.TargetDeviceID, driver.ActionRef{
		Name: task.ActionName, GoalID: goalID,
	}, "robot_task", task.Operator); err != nil {
		logger.Warn("taskengine: 取消孤儿 goal %s（任务 %s）失败: %v", goalID, task.ID, err)
	}
}

func (e *Engine) activate(task *po.RobotTaskRun, startedAtMS int64) {
	at := &activeTask{taskID: task.ID, deviceID: task.TargetDeviceID, startedAtMS: startedAtMS}
	key := activeKey(task.TargetDeviceID, task.StatusAddressID)
	e.mu.Lock()
	e.byKey[key] = at
	e.byTask[task.ID] = at
	e.mu.Unlock()
}

// activateAction 登记一条动作任务，供状态轮询定位。
func (e *Engine) activateAction(task *po.RobotTaskRun, startedAtMS int64, goalID string) {
	at := &activeTask{
		taskID:      task.ID,
		deviceID:    task.TargetDeviceID,
		startedAtMS: startedAtMS,
		actionName:  task.ActionName,
		goalID:      goalID,
		lastState:   driver.ActionStateAccepted,
	}
	key := goalKey(task.TargetDeviceID, task.ActionName, goalID)
	e.mu.Lock()
	e.byGoal[key] = at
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
		for k, v := range e.byGoal {
			if v == at {
				delete(e.byGoal, k)
			}
		}
	}
	e.mu.Unlock()
}

func activeKey(deviceID, addressID string) string {
	return deviceID + "\x00" + addressID
}

func goalKey(deviceID, actionName, goalID string) string {
	return deviceID + "\x00" + actionName + "\x00" + goalID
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
		e.db.Model(&po.RobotTaskRun{}).
			Where("id = ? AND status = ?", ev.taskID, po.RobotTaskRunning).
			Updates(map[string]any{
				"last_state": state,
				"updated_at": time.Now().Format(dbTimeLayout),
			})
	}
}

// pollActions 查询所有动作任务的最新状态。
//
// 按设备聚合成一次 RPC；polling 保证上一轮未结束时跳过本轮，插件慢或离线
// 不会把 sweepLoop 拖住，超时巡检照常运行。
func (e *Engine) pollActions() {
	if !e.polling.CompareAndSwap(false, true) {
		return
	}
	defer e.polling.Store(false)

	disp := e.getActionDispatcher()
	if disp == nil {
		return
	}

	e.mu.RLock()
	groups := make(map[string][]*activeTask)
	for _, at := range e.byTask {
		if at.goalID != "" {
			groups[at.deviceID] = append(groups[at.deviceID], at)
		}
	}
	e.mu.RUnlock()
	if len(groups) == 0 {
		return
	}

	for deviceID, ats := range groups {
		refs := make([]driver.ActionRef, len(ats))
		for i, at := range ats {
			refs[i] = driver.ActionRef{Name: at.actionName, GoalID: at.goalID}
		}
		ctx, cancel := context.WithTimeout(context.Background(), actionPollTimeout)
		statuses, err := disp.ActionStatus(ctx, deviceID, refs)
		cancel()
		if err != nil {
			// 链路失败/设备离线：任务状态保持不变，由超时巡检兜底。
			continue
		}
		for i := range statuses {
			if i >= len(ats) {
				break
			}
			e.applyActionStatus(ats[i], statuses[i])
		}
	}
}

// applyActionStatus 把一次状态查询结果写回任务。
func (e *Engine) applyActionStatus(at *activeTask, st driver.ActionStatus) {
	state := strings.ToUpper(strings.TrimSpace(st.State))
	if state == "" || state == driver.ActionStateUnknown {
		// 驱动不认识该 goal（插件重启丢注册表）或还没有状态。
		// 不在这里判失败：超时巡检会给出确定结论。
		return
	}
	if st.GoalID != "" && st.GoalID != at.goalID {
		return
	}

	at.mu.Lock()
	changed := state != at.lastState
	cancelRequested := at.cancelRequested
	at.lastState = state
	at.mu.Unlock()

	status, msg := actionTerminalState(state)
	if status == po.RobotTaskFailed && state == driver.ActionStateCanceled && cancelRequested {
		// 取消请求是我们发的，机器人回 CANCELED 是预期结果，不是执行失败。
		status = po.RobotTaskCancelled
	}
	if status != "" && st.Message != "" {
		msg = st.Message
	}
	// 终态已到但驱动还在异步取结果：先记录状态，任务保持 RUNNING，
	// 下一轮拿到 ResultJSON（或驱动报告取结果失败）后再落终态。
	if !changed && st.FeedbackJSON == "" && st.ResultJSON == "" && (status == "" || st.ResultPending) {
		return
	}

	updates := map[string]any{
		"last_state": state,
		"updated_at": time.Now().Format(dbTimeLayout),
	}
	if st.FeedbackJSON != "" {
		updates["last_feedback_json"] = st.FeedbackJSON
	}
	if st.ResultJSON != "" {
		updates["result_json"] = st.ResultJSON
	}
	e.db.Model(&po.RobotTaskRun{}).
		Where("id = ? AND status = ?", at.taskID, po.RobotTaskRunning).
		Updates(updates)

	if status == "" || st.ResultPending {
		return
	}
	e.finishByID(at.taskID, status, msg, state)
}

func (e *Engine) finishByID(taskID, status, message, state string) {
	var task po.RobotTaskRun
	if err := e.db.Where("id = ?", taskID).First(&task).Error; err != nil {
		return
	}
	e.deactivate(taskID)
	e.finish(&task, status, message, state)
}

// finish 把任务从 RUNNING 推进到终态。条件更新保证只有一个调用方生效。
func (e *Engine) finish(task *po.RobotTaskRun, status, message, stateValue string) {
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
	res := e.db.Model(&po.RobotTaskRun{}).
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
	var task po.RobotTaskRun
	if err := e.db.WithContext(ctx).Where("id = ?", taskID).First(&task).Error; err != nil {
		return ErrTaskNotActive
	}
	switch task.Status {
	case po.RobotTaskPending:
		e.deactivate(task.ID)
		e.finish(&task, po.RobotTaskCancelled, "任务在排队阶段被取消", "")
		return nil
	case po.RobotTaskRunning:
		if task.ActionName != "" {
			return e.cancelActionTask(ctx, &task, operator)
		}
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
	case po.RobotTaskTimeout:
		// 网关超时不代表设备侧作业已结束（超时巡检刻意不自动取消）。
		// 允许操作员对动作任务补发取消，否则机器人可能一直执行一个
		// 网关已认定结束的作业。
		if task.ActionName != "" {
			return e.cancelTimedOutActionTask(ctx, &task, operator)
		}
		return ErrTaskNotActive
	default:
		return ErrTaskNotActive
	}
}

// cancelActionTask 取消一条动作任务。
//
// goalId 已写回时向设备发取消请求；还在提交窗口内（goalId 为空）直接本地
// 结束，dispatchActionGoal 发现任务行已不是 RUNNING 后会取消刚接受的 goal。
func (e *Engine) cancelActionTask(ctx context.Context, task *po.RobotTaskRun, operator string) error {
	disp := e.getActionDispatcher()
	if disp == nil {
		return errors.New("任务引擎未绑定动作下发器")
	}
	if task.GoalID == "" {
		e.deactivate(task.ID)
		e.finish(task, po.RobotTaskCancelled, "任务在提交阶段被取消", "")
		return nil
	}

	callCtx, cancel := context.WithTimeout(ctx, actionOpTimeout)
	defer cancel()
	if err := disp.CancelAction(callCtx, task.TargetDeviceID, driver.ActionRef{
		Name: task.ActionName, GoalID: task.GoalID,
	}, "robot_task", operator); err != nil {
		return err
	}

	// 取消是请求而不是保证：保持 RUNNING 并继续轮询，等设备给出终态。
	// 机器人可能忽略取消并最终 SUCCEEDED，也可能回 CANCELED/ABORTED。
	if at := e.lookupActiveTask(task.ID); at != nil {
		at.mu.Lock()
		at.cancelRequested = true
		at.lastState = driver.ActionStateCanceling
		at.mu.Unlock()
	}
	msg := "已向机器人下发取消请求，等待设备确认"
	res := e.db.Model(&po.RobotTaskRun{}).
		Where("id = ? AND status = ?", task.ID, po.RobotTaskRunning).
		Updates(map[string]any{
			"last_state": driver.ActionStateCanceling,
			"message":    msg,
			"updated_at": time.Now().Format(dbTimeLayout),
		})
	if res.Error != nil {
		// 取消请求已经发到设备，不能谎报失败；内存里仍在跟踪，下一轮
		// 状态查询会继续推进。
		logger.Error("taskengine: 记录任务 %s 的取消请求失败: %v", task.ID, res.Error)
		return nil
	}
	if res.RowsAffected > 0 {
		e.addEvent(task.ID, po.RobotTaskRunning, po.RobotTaskRunning, driver.ActionStateCanceling, msg)
	}
	return nil
}

// lookupActiveTask 取一条任务的内存跟踪项。
func (e *Engine) lookupActiveTask(taskID string) *activeTask {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.byTask[taskID]
}

// cancelTimedOutActionTask 对已经超时的动作任务补发取消。
//
// 任务状态保持 TIMEOUT（历史事实不改写），只记录"已请求取消"；设备是否
// 真正停下由操作员通过设备侧状态确认。没有 goalId 的任务无从取消。
func (e *Engine) cancelTimedOutActionTask(ctx context.Context, task *po.RobotTaskRun, operator string) error {
	goalID := strings.TrimSpace(task.GoalID)
	if goalID == "" {
		return errors.New("该任务没有可取消的 goalId")
	}
	disp := e.getActionDispatcher()
	if disp == nil {
		return errors.New("任务引擎未绑定动作下发器")
	}

	callCtx, cancel := context.WithTimeout(ctx, actionOpTimeout)
	defer cancel()
	if err := disp.CancelAction(callCtx, task.TargetDeviceID, driver.ActionRef{
		Name: task.ActionName, GoalID: goalID,
	}, "robot_task", operator); err != nil {
		return err
	}

	msg := "超时后已向机器人补发取消请求，以设备后续反馈为准"
	res := e.db.Model(&po.RobotTaskRun{}).
		Where("id = ? AND status = ?", task.ID, po.RobotTaskTimeout).
		Updates(map[string]any{
			"last_state": driver.ActionStateCanceling,
			"message":    msg,
			"updated_at": time.Now().Format(dbTimeLayout),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		e.addEvent(task.ID, po.RobotTaskTimeout, po.RobotTaskTimeout, driver.ActionStateCanceling, msg)
	}
	return nil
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
			e.pollWG.Add(1)
			go func() {
				defer e.pollWG.Done()
				e.pollActions()
			}()
			e.sweepTimeouts(now)
		}
	}
}

func (e *Engine) scanPending() {
	var rows []po.RobotTaskRun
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
	var rows []po.RobotTaskRun
	if err := e.db.Where("status = ? AND deadline_at_ms > 0 AND deadline_at_ms <= ?",
		po.RobotTaskRunning, now.UnixMilli()).Limit(100).Find(&rows).Error; err != nil {
		logger.Error("taskengine: 扫描超时任务失败: %v", err)
		return
	}
	for i := range rows {
		e.deactivate(rows[i].ID)
		msg := "等待机器人执行结果超时"
		if rows[i].ActionName != "" {
			msg = "等待机器人动作结果超时（网关不会自动取消设备侧动作，需要时请显式取消）"
		}
		e.finish(&rows[i], po.RobotTaskTimeout, msg, "")
	}
}

// addEvent 记录一次状态迁移。事件写入失败不影响任务状态。
func (e *Engine) addEvent(taskID, from, to, stateValue, message string) {
	ev := &po.RobotTaskEvent{
		RunID:      taskID,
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
