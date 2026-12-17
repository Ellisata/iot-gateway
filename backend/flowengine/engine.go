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
	"time"

	"gorm.io/gorm"

	"iot-gateway/alarm"
	"iot-gateway/logger"
	"iot-gateway/model/po"
)

const (
	dbTimeLayout = "2006-01-02 15:04:05"

	defaultTickInterval  = 500 * time.Millisecond
	defaultStartupGrace  = 5 * time.Second
	defaultMaxConcurrent = 8
	// defaultOpTimeout 提交机器人任务 / 取消机器人任务的 RPC 时限。
	defaultOpTimeout = 20 * time.Second
	// pollQueryTimeout 单次查询机器人任务状态的时限。
	pollQueryTimeout = 5 * time.Second
	resultQueueSize  = 256
	stopWait         = 5 * time.Second
	scanLimit        = 200
)

// ErrRunNotActive 流程执行不存在或已结束。
var ErrRunNotActive = errors.New("流程执行不存在或已结束")

type stepMode int

const (
	stepModeStart stepMode = iota
	stepModePoll
)

// scriptEnv script 步骤的执行上下文（来自所属流程执行的快照）。
type scriptEnv struct {
	runID       string
	flowID      string
	flowName    string
	source      string
	operator    string
	paramsJSON  string
	contextJSON string
}

// stepJob 一次步骤 I/O 任务（在工作协程里执行）。
type stepJob struct {
	runID       string
	stepRunID   string
	step        StepDef
	externalRef string
	operator    string
	mode        stepMode
	env         scriptEnv
}

// stepResult 步骤 I/O 结果，由调度协程统一落库并推进。
type stepResult struct {
	runID       string
	stepRunID   string
	stepID      string
	status      string // RUNNING（异步步骤尚未结束）/ SUCCEEDED / FAILED
	output      map[string]any
	message     string
	externalRef string
}

// Engine 流程调度引擎。
//
// 调度协程是唯一推进状态的地方：扫描 PENDING/RUNNING 执行、启动步骤 I/O 协程、
// 处理 I/O 结果、检查超时。I/O 协程只调外部能力并把结果写回 resultCh，不碰流程表，
// 这样 SQLite 单写连接上的流程状态迁移天然串行且可条件更新防重。
type Engine struct {
	db *gorm.DB

	mu               sync.RWMutex
	writer           Writer
	robotTasks       RobotTaskRunner
	scheduleLauncher ScheduleLauncher
	now              func() time.Time

	// 可调参数（测试可覆盖，必须在 Start 之前设置）。
	tickInterval  time.Duration
	startupGrace  time.Duration
	maxConcurrent int

	startMu sync.Mutex
	running bool

	done           chan struct{}
	wakeCh         chan struct{}
	resultCh       chan stepResult
	schedRefreshCh chan struct{}
	alarmEvents    chan alarm.Event
	alarmRefreshCh chan struct{}
	sem            chan struct{}
	wg             sync.WaitGroup

	// 以下字段只在调度协程里读写。
	inFlight      map[string]struct{}
	readyAt       time.Time
	schedules     map[string]*scheduleState
	schedLoadedAt time.Time
	alarmTriggers map[string]*alarmTriggerState
	alarmLoadedAt time.Time

	// waitMu 保护 wait_point 等待者映射：PushRecords 由采集协程并发喂样本，
	// 调度协程负责注册/清理与条件判定。
	waitMu        sync.Mutex
	waiters       map[string]*pointWaiter
	waitersByAddr map[string]map[string]*pointWaiter
}

// NewEngine 创建流程调度引擎（Wire provider）。
func NewEngine(db *gorm.DB) *Engine {
	return &Engine{
		db:            db,
		now:           time.Now,
		tickInterval:  defaultTickInterval,
		startupGrace:  defaultStartupGrace,
		maxConcurrent: defaultMaxConcurrent,
	}
}

// BindWriter 绑定控制下发器。必须在下发步骤执行前调用。
func (e *Engine) BindWriter(w Writer) {
	e.mu.Lock()
	e.writer = w
	e.mu.Unlock()
}

// BindRobotTask 绑定机器人任务执行器。必须在 robot_task 步骤执行前调用。
func (e *Engine) BindRobotTask(r RobotTaskRunner) {
	e.mu.Lock()
	e.robotTasks = r
	e.mu.Unlock()
}

// BindScheduleLauncher 绑定定时调度拉起能力（生产实现为 *service.FlowService）。
// 必须在 Start 之前调用，否则到点的调度触发记为失败。
func (e *Engine) BindScheduleLauncher(l ScheduleLauncher) {
	e.mu.Lock()
	e.scheduleLauncher = l
	e.mu.Unlock()
}

func (e *Engine) getWriter() Writer {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.writer
}

func (e *Engine) getRobotTask() RobotTaskRunner {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.robotTasks
}

func (e *Engine) getScheduleLauncher() ScheduleLauncher {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.scheduleLauncher
}

// Start 启动调度协程并做一次启动对账。可重复调用。
func (e *Engine) Start() error {
	e.startMu.Lock()
	defer e.startMu.Unlock()
	if e.running {
		return nil
	}
	e.done = make(chan struct{})
	e.wakeCh = make(chan struct{}, 1)
	e.resultCh = make(chan stepResult, resultQueueSize)
	e.schedRefreshCh = make(chan struct{}, 1)
	e.alarmEvents = make(chan alarm.Event, alarmEventQueueSize)
	e.alarmRefreshCh = make(chan struct{}, 1)
	e.sem = make(chan struct{}, e.maxConcurrent)
	e.inFlight = make(map[string]struct{})
	e.readyAt = e.now().Add(e.startupGrace)
	e.resetWaiters()

	e.reconcileOnStart()
	e.rebuildResources()
	e.reloadSchedules()
	e.reloadAlarmTriggers()

	e.running = true
	e.wg.Add(1)
	go e.loop()
	logger.Info("flow engine started")
	return nil
}

// Stop 停止调度协程并等待在飞 I/O 收尾（最多 stopWait）。
func (e *Engine) Stop() {
	e.startMu.Lock()
	defer e.startMu.Unlock()
	if !e.running {
		return
	}
	e.running = false
	close(e.done)

	waited := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(waited)
	}()
	select {
	case <-waited:
	case <-time.After(stopWait):
		logger.Warn("flow engine stop timed out after %s", stopWait)
	}
	e.resetWaiters()
	logger.Info("flow engine stopped")
}

// Submit 落库并唤醒调度协程。返回前执行记录已持久化。
func (e *Engine) Submit(ctx context.Context, run *po.FlowRun) error {
	if err := e.db.WithContext(ctx).Create(run).Error; err != nil {
		return err
	}
	e.wake()
	return nil
}

func (e *Engine) wake() {
	select {
	case e.wakeCh <- struct{}{}:
	default:
	}
}

// Cancel 取消执行。PENDING 直接终止；RUNNING 把所有进行中的步骤置为 CANCELLED
// （包括并行分支），并尽力取消仍在执行的机器人任务/子流程/for_each 子流程。
// 终态或不存在返回 ErrRunNotActive。
func (e *Engine) Cancel(ctx context.Context, runID, operator string) error {
	var run po.FlowRun
	if err := e.db.WithContext(ctx).Where("id = ?", runID).First(&run).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrRunNotActive
		}
		return err
	}
	if run.Status != po.FlowPending && run.Status != po.FlowRunning {
		return ErrRunNotActive
	}
	if operator == "" {
		operator = run.Operator
	}

	var running []po.FlowStepRun
	if err := e.db.WithContext(ctx).
		Where("run_id = ? AND status = ?", runID, po.FlowStepRunning).
		Find(&running).Error; err != nil {
		return err
	}

	now := e.now()
	nowMS := now.UnixMilli()
	res := e.db.WithContext(ctx).Model(&po.FlowRun{}).
		Where("id = ? AND status IN ?", runID, []string{po.FlowPending, po.FlowRunning}).
		Updates(map[string]any{
			"status":         po.FlowCancelled,
			"message":        "已取消",
			"finished_at_ms": nowMS,
			"updated_at":     now.Format(dbTimeLayout),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrRunNotActive
	}
	e.releaseRunResources(runID)

	for i := range running {
		sr := &running[i]
		u := e.db.WithContext(ctx).Model(&po.FlowStepRun{}).
			Where("id = ? AND status = ?", sr.ID, po.FlowStepRunning).
			Updates(map[string]any{
				"status":         po.FlowStepCancelled,
				"message":        "所属流程已取消",
				"finished_at_ms": nowMS,
				"updated_at":     now.Format(dbTimeLayout),
			})
		if u.Error != nil || u.RowsAffected == 0 {
			continue
		}
		e.addEvent(runID, sr.StepID, po.FlowStepRunning, po.FlowStepCancelled, "所属流程已取消")
		e.removeWaiter(runID, sr.StepID)
		e.cancelStepExternal(sr.StepType, sr.ExternalRef, operator)
	}
	e.addEvent(runID, "", run.Status, po.FlowCancelled, "已取消")
	return nil
}

// cancelStepExternal 按步骤类型尽力取消其外部执行（机器人任务 / 子流程 / for_each）。
func (e *Engine) cancelStepExternal(stepType, ref, operator string) {
	if ref == "" {
		return
	}
	switch stepType {
	case StepTypeRobotTask, StepTypeActionGoal:
		e.cancelRobotTask(ref, operator)
	case StepTypeSubFlow:
		e.cancelSubFlow(ref, operator)
	case StepTypeForEach:
		e.cancelForEach(ref, operator)
	}
}

// cancelRobotTask 尽力取消仍在设备上执行的机器人任务（失败只记日志）。
func (e *Engine) cancelRobotTask(runID, operator string) {
	rt := e.getRobotTask()
	if rt == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), defaultOpTimeout)
	defer cancel()
	if err := rt.Cancel(ctx, runID, operator); err != nil {
		logger.Warn("flowengine: cancel robot task %s failed: %v", runID, err)
	}
}

func (e *Engine) loop() {
	defer e.wg.Done()
	ticker := time.NewTicker(e.tickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-e.done:
			return
		case res := <-e.resultCh:
			e.handleResult(res)
		case <-e.schedRefreshCh:
			e.reloadSchedules()
		case <-e.alarmRefreshCh:
			e.reloadAlarmTriggers()
		case ev := <-e.alarmEvents:
			e.handleAlarmEvent(ev)
		case <-e.wakeCh:
		case <-ticker.C:
			e.maybeReloadSchedules()
			e.maybeReloadAlarmTriggers()
		}
		e.tick()
		e.checkSchedules()
	}
}

// tick 扫描 PENDING/RUNNING 执行并推进。
func (e *Engine) tick() {
	if e.now().Before(e.readyAt) {
		return // 启动宽限期：等插件与采集就绪后再处理历史遗留/新提交的执行
	}
	var runs []po.FlowRun
	if err := e.db.Where("status IN ?", []string{po.FlowPending, po.FlowRunning}).
		Order("created_at ASC, id ASC").Limit(scanLimit).Find(&runs).Error; err != nil {
		logger.Warn("flowengine: scan active runs failed: %v", err)
		return
	}
	for i := range runs {
		e.advanceRun(&runs[i])
	}
}

// jobEnv 构造步骤执行环境快照（脚本与参数模板共用）。
func jobEnv(run *po.FlowRun) scriptEnv {
	return scriptEnv{
		runID:       run.ID,
		flowID:      run.FlowID,
		flowName:    run.FlowName,
		source:      run.Source,
		operator:    run.Operator,
		paramsJSON:  run.ParamsJSON,
		contextJSON: run.ContextJSON,
	}
}

// startStepRun 为步骤创建 RUNNING 记录并按类型启动执行（幂等：记录已存在直接返回）。
//
//   - fork：创建后立即以成功终结并清空主游标，分支由调度循环幂等拉起；
//   - wait_point / join：只创建记录，不占用工作协程；
//   - 其余步骤：投递到工作协程执行 I/O。
func (e *Engine) startStepRun(run *po.FlowRun, def *Definition, st *StepDef, branchID string) {
	if st == nil {
		return
	}
	var existing po.FlowStepRun
	if err := e.db.Where("run_id = ? AND step_id = ?", run.ID, st.ID).Limit(1).Find(&existing).Error; err == nil && existing.ID != "" {
		return
	}
	now := e.now()
	sr := po.FlowStepRun{
		RunID:       run.ID,
		StepID:      st.ID,
		StepName:    stepDisplayName(st),
		StepType:    st.Type,
		Status:      po.FlowStepRunning,
		Attempt:     1,
		BranchID:    branchID,
		ConfigJSON:  string(st.Config),
		StartedAtMS: now.UnixMilli(),
		CreatedAt:   now.Format(dbTimeLayout),
		UpdatedAt:   now.Format(dbTimeLayout),
	}
	if err := e.db.Create(&sr).Error; err != nil {
		// 唯一索引 (run_id, step_id) 兜底：下轮重试读取即可。
		logger.Warn("flowengine: create step run for %s/%s failed: %v", run.ID, st.ID, err)
		return
	}
	msg := ""
	if branchID != "" {
		msg = "分支启动: " + branchID
	}
	e.addEvent(run.ID, st.ID, "", po.FlowStepRunning, msg)
	switch st.Type {
	case StepTypeFork:
		var cfg ForkConfig
		_ = json.Unmarshal(st.Config, &cfg)
		e.terminalizeStep(run, def, st, &sr, po.FlowStepSucceeded,
			map[string]any{"branches": cfg.Branches, "join": cfg.Join}, "")
	case StepTypeWaitPoint:
		// wait_point 不占用工作协程：创建步骤记录后立即注册等待者，
		// 由后续采集记录喂样本、调度循环按节拍判定（不 launch I/O 任务）。
		if _, err := e.ensureWaiter(run, st, &sr); err != nil {
			logger.Warn("flowengine: register wait_point %s/%s failed: %v", run.ID, st.ID, err)
		}
	case StepTypeJoin:
		// join 由 evaluateJoin 判定满足后推进，不占用工作协程。
	default:
		e.launch(stepJob{
			runID:     run.ID,
			stepRunID: sr.ID,
			step:      *st,
			operator:  run.Operator,
			mode:      stepModeStart,
			env:       jobEnv(run),
		})
	}
}

// advanceRun 推进一条 PENDING/RUNNING 执行。
//
// 主路径仍由 flow_run.current_step_id 游标推进（与 P1–P3 语义兼容）；fork
// 分支步骤各自在 flow_step_run 中独立推进并带 branch_id，join 通过汇总各分支
// 步骤记录判定是否满足。
func (e *Engine) advanceRun(run *po.FlowRun) {
	def, err := ParseDefinition([]byte(run.DefinitionJSON))
	if err != nil {
		e.finishRun(run, po.FlowFailed, "流程定义无效: "+err.Error(), run.ContextJSON)
		return
	}

	if run.Status == po.FlowPending {
		// 扫描结果可能已过期（并发取消）：先确认仍是 PENDING 再申请资源，
		// 避免为已取消的执行短暂写入租约。
		var cur po.FlowRun
		if err := e.db.Select("status").Where("id = ?", run.ID).First(&cur).Error; err != nil || cur.Status != po.FlowPending {
			return
		}
		if !e.acquireRunResources(run, def) {
			return // 资源被占用：排队等待或已按 reject 策略失败
		}
		now := e.now()
		first := def.Steps[0].ID
		promoteMsg := ""
		if len(def.Resources) > 0 {
			promoteMsg = "获取资源: " + strings.Join(def.Resources, ", ")
		}
		res := e.db.Model(&po.FlowRun{}).
			Where("id = ? AND status = ?", run.ID, po.FlowPending).
			Updates(map[string]any{
				"status":          po.FlowRunning,
				"current_step_id": first,
				"started_at_ms":   now.UnixMilli(),
				"message":         "",
				"updated_at":      now.Format(dbTimeLayout),
			})
		if res.Error != nil {
			logger.Warn("flowengine: promote run %s failed: %v", run.ID, res.Error)
			e.releaseRunResources(run.ID)
			return
		}
		if res.RowsAffected == 0 {
			e.releaseRunResources(run.ID)
			return // 并发取消/已推进
		}
		run.Status = po.FlowRunning
		run.CurrentStepID = first
		run.StartedAtMS = now.UnixMilli()
		run.Message = ""
		e.addEvent(run.ID, first, po.FlowPending, po.FlowRunning, promoteMsg)
	}

	// 1) 主游标：启动尚未创建记录的第一步，或修复"步骤已终态但游标未推进"的崩溃窗口。
	if run.CurrentStepID != "" {
		st := def.StepByID(run.CurrentStepID)
		if st == nil {
			e.finishRun(run, po.FlowFailed,
				fmt.Sprintf("当前步骤「%s」不存在于流程定义中", run.CurrentStepID), run.ContextJSON)
			return
		}
		var sr po.FlowStepRun
		if err := e.db.Where("run_id = ? AND step_id = ?", run.ID, st.ID).Limit(1).Find(&sr).Error; err != nil {
			logger.Warn("flowengine: load step run for %s/%s failed: %v", run.ID, st.ID, err)
			return
		}
		if sr.ID == "" {
			e.startStepRun(run, def, st, "")
			return
		}
		if sr.Status != po.FlowStepRunning {
			// 崩溃窗口修复：步骤已终态但流程游标尚未推进。
			e.advanceAfterStep(run, def, st, sr.Status, sr.OutputJSON, sr.Message, sr.BranchID)
			return
		}
	}

	// 2) 加载该执行的全部步骤记录（并行分支可能同时有多条 RUNNING）。
	var stepRuns []po.FlowStepRun
	if err := e.db.Where("run_id = ?", run.ID).Order("created_at ASC, id ASC").Find(&stepRuns).Error; err != nil {
		logger.Warn("flowengine: load step runs for run %s failed: %v", run.ID, err)
		return
	}
	byStep := make(map[string]*po.FlowStepRun, len(stepRuns))
	for i := range stepRuns {
		byStep[stepRuns[i].StepID] = &stepRuns[i]
	}

	// 3) fork 分支补齐（幂等：fork 成功后崩溃重启也能拉起未创建的分支起始步骤）。
	for i := range def.Steps {
		st := &def.Steps[i]
		if st.Type != StepTypeFork {
			continue
		}
		if sr := byStep[st.ID]; sr != nil && sr.Status == po.FlowStepSucceeded {
			e.ensureForkBranches(run, def, st)
		}
	}

	// 4) join 评估（启动/失败/完成）。
	for i := range def.Steps {
		st := &def.Steps[i]
		if st.Type == StepTypeJoin {
			e.evaluateJoin(run, def, st, byStep)
		}
	}

	// join 评估可能已取消分支步骤、推进或结束流程：刷新运行状态与 RUNNING 步骤列表。
	if fresh, ok := e.loadRunState(run.ID); !ok || fresh.Status != po.FlowRunning {
		return
	} else {
		run.CurrentStepID = fresh.CurrentStepID
		run.ContextJSON = fresh.ContextJSON
		run.FailureReason = fresh.FailureReason
	}
	var runningNow []po.FlowStepRun
	if err := e.db.Where("run_id = ? AND status = ?", run.ID, po.FlowStepRunning).
		Order("created_at ASC, id ASC").Find(&runningNow).Error; err != nil {
		logger.Warn("flowengine: reload running steps for run %s failed: %v", run.ID, err)
		return
	}

	// 5) 所有 RUNNING 步骤推进。
	for i := range runningNow {
		sr := &runningNow[i]
		// 前一步骤的推进可能已结束流程或取消了本步骤，处理前再确认一次。
		if cur, ok := e.loadRunState(run.ID); !ok || cur.Status != po.FlowRunning {
			return
		} else {
			run.CurrentStepID = cur.CurrentStepID
			run.ContextJSON = cur.ContextJSON
			run.FailureReason = cur.FailureReason
		}
		var check po.FlowStepRun
		if err := e.db.Select("status").Where("id = ?", sr.ID).First(&check).Error; err != nil || check.Status != po.FlowStepRunning {
			continue
		}
		st := def.StepByID(sr.StepID)
		if st == nil {
			e.finishRun(run, po.FlowFailed, fmt.Sprintf("步骤「%s」定义缺失", sr.StepID), run.ContextJSON)
			return
		}
		switch st.Type {
		case StepTypeJoin:
			// 完成/失败/超时由 evaluateJoin 处理。
		case StepTypeFork:
			e.terminalizeStep(run, def, st, sr, po.FlowStepFailed, nil, "并行分支控制步骤执行状态丢失")
		default:
			e.advanceRunningStep(run, def, st, sr)
		}
	}
}

// loadRunState 读取流程执行的最新关键字段；不存在时返回 false。
func (e *Engine) loadRunState(runID string) (po.FlowRun, bool) {
	var r po.FlowRun
	if err := e.db.Select("status", "current_step_id", "context_json", "failure_reason").
		Where("id = ?", runID).First(&r).Error; err != nil {
		return r, false
	}
	return r, true
}

// advanceRunningStep 推进一个 RUNNING 状态的普通步骤（超时 / 等待 / 轮询 / 丢失判定）。
func (e *Engine) advanceRunningStep(run *po.FlowRun, def *Definition, st *StepDef, sr *po.FlowStepRun) {
	key := inFlightKey(run.ID, st.ID)
	if _, busy := e.inFlight[key]; busy {
		return
	}
	if e.stepTimedOut(st, sr) {
		if sr.ExternalRef != "" && (st.Type == StepTypeRobotTask || st.Type == StepTypeActionGoal ||
			st.Type == StepTypeSubFlow || st.Type == StepTypeForEach) {
			ref := sr.ExternalRef
			stepType := st.Type
			operator := run.Operator
			e.wg.Add(1)
			go func() {
				defer e.wg.Done()
				select {
				case <-e.done:
					return
				default:
				}
				e.cancelStepExternal(stepType, ref, operator)
			}()
		}
		e.terminalizeStep(run, def, st, sr, po.FlowStepFailed, nil,
			fmt.Sprintf("步骤执行超时（%d ms）", EffectiveTimeout(st).Milliseconds()))
		return
	}

	switch st.Type {
	case StepTypeWaitPoint:
		e.tryCompleteWaiter(run, def, st, sr)
		return
	case StepTypeRobotTask, StepTypeActionGoal, StepTypeSubFlow, StepTypeForEach:
		if sr.ExternalRef != "" {
			e.launch(stepJob{
				runID:       run.ID,
				stepRunID:   sr.ID,
				step:        *st,
				externalRef: sr.ExternalRef,
				operator:    run.Operator,
				mode:        stepModePoll,
				env:         jobEnv(run),
			})
			return
		}
	}
	// RUNNING 但没有在飞 I/O、也没有可续跟踪的外部句柄：启动状态丢失。
	e.terminalizeStep(run, def, st, sr, po.FlowStepFailed, nil, "步骤执行状态丢失")
}

func (e *Engine) stepTimedOut(st *StepDef, sr *po.FlowStepRun) bool {
	timeout := EffectiveTimeout(st)
	if timeout <= 0 || sr.StartedAtMS <= 0 {
		return false
	}
	return e.now().UnixMilli() >= sr.StartedAtMS+timeout.Milliseconds()
}

func (e *Engine) launch(j stepJob) {
	key := inFlightKey(j.runID, j.step.ID)
	e.inFlight[key] = struct{}{}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		select {
		case e.sem <- struct{}{}:
		case <-e.done:
			return
		}
		defer func() { <-e.sem }()
		res := e.executeJob(j)
		res.runID = j.runID
		res.stepRunID = j.stepRunID
		res.stepID = j.step.ID
		select {
		case e.resultCh <- res:
		case <-e.done:
		}
	}()
}

// executeJob 工作协程里执行的步骤 I/O。
func (e *Engine) executeJob(j stepJob) stepResult {
	timeout := EffectiveTimeout(&j.step)
	if j.mode == stepModePoll {
		timeout = pollQueryTimeout
	} else if j.step.Type == StepTypeRobotTask || j.step.Type == StepTypeActionGoal ||
		((j.step.Type == StepTypeSubFlow || j.step.Type == StepTypeForEach) && timeout <= 0) {
		// 提交机器人任务 / 创建子流程 / for_each 首批启动本身是数据库/入队操作，给固定上限。
		timeout = defaultOpTimeout
	}
	ctx := context.Background()
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	if j.mode == stepModePoll {
		switch j.step.Type {
		case StepTypeSubFlow:
			return e.pollSubFlow(ctx, j)
		case StepTypeForEach:
			return e.pollForEach(ctx, j)
		default: // robot_task / action_goal
			return e.pollRobotTask(ctx, j)
		}
	}
	switch j.step.Type {
	case StepTypeRobotTask:
		return e.startRobotTask(ctx, j)
	case StepTypeWritePoint:
		return e.startWritePoint(ctx, j)
	case StepTypeDelay:
		return e.startDelay(ctx, j)
	case StepTypeScript:
		return e.runScriptStep(ctx, j)
	case StepTypeCondition:
		return e.runConditionStep(ctx, j)
	case StepTypeSubFlow:
		return e.startSubFlow(ctx, j)
	case StepTypeHTTP:
		return e.startHTTP(ctx, j)
	case StepTypeNotify:
		return e.startNotify(ctx, j)
	case StepTypeActionGoal:
		return e.startActionGoal(ctx, j)
	case StepTypeForEach:
		return e.startForEach(ctx, j)
	default:
		return stepFailed("不支持的步骤类型: " + j.step.Type)
	}
}

// asyncCancelStep 在后台协程里尽力取消步骤的外部执行（不阻塞调度协程）。
func (e *Engine) asyncCancelStep(stepType, ref, operator string) {
	if ref == "" {
		return
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		select {
		case <-e.done:
			return
		default:
		}
		e.cancelStepExternal(stepType, ref, operator)
	}()
}

// handleResult 在调度协程里处理一次步骤 I/O 结果。
func (e *Engine) handleResult(res stepResult) {
	delete(e.inFlight, inFlightKey(res.runID, res.stepID))

	var run po.FlowRun
	if err := e.db.Where("id = ?", res.runID).First(&run).Error; err != nil {
		return
	}
	var sr po.FlowStepRun
	if err := e.db.Where("id = ?", res.stepRunID).First(&sr).Error; err != nil {
		return
	}
	if run.Status != po.FlowRunning {
		// 已取消/已结束：忽略迟到结果；但若结果带回外部句柄（提交刚完成），
		// 仍尽力取消它，避免分支/流程结束后设备侧任务悬空。
		e.asyncCancelStep(sr.StepType, res.externalRef, run.Operator)
		return
	}
	if sr.Status != po.FlowStepRunning {
		// 已超时/被取消（例如并行分支提前结束）：迟到的外部句柄同样尽力取消。
		if sr.Status == po.FlowStepCancelled {
			e.asyncCancelStep(sr.StepType, res.externalRef, run.Operator)
		}
		return
	}

	if res.status == po.FlowStepRunning {
		updates := map[string]any{"updated_at": e.now().Format(dbTimeLayout)}
		if res.externalRef != "" {
			updates["external_ref"] = res.externalRef
		}
		if res.message != "" {
			updates["message"] = res.message
		}
		e.db.Model(&po.FlowStepRun{}).
			Where("id = ? AND status = ?", sr.ID, po.FlowStepRunning).
			Updates(updates)
		return
	}

	def, err := ParseDefinition([]byte(run.DefinitionJSON))
	if err != nil {
		e.finishRun(&run, po.FlowFailed, "流程定义无效: "+err.Error(), run.ContextJSON)
		return
	}
	st := def.StepByID(sr.StepID)
	if st == nil {
		e.finishRun(&run, po.FlowFailed, fmt.Sprintf("步骤「%s」定义缺失", sr.StepID), run.ContextJSON)
		return
	}
	e.terminalizeStep(&run, def, st, &sr, res.status, res.output, res.message)
}

// terminalizeStep 把 RUNNING 步骤推进到终态并继续推进流程；条件更新保证只生效一次。
func (e *Engine) terminalizeStep(run *po.FlowRun, def *Definition, st *StepDef, sr *po.FlowStepRun,
	status string, output map[string]any, message string) {
	now := e.now()
	updates := map[string]any{
		"status":         status,
		"message":        message,
		"finished_at_ms": now.UnixMilli(),
		"updated_at":     now.Format(dbTimeLayout),
	}
	outputJSON := ""
	if len(output) > 0 {
		if b, err := json.Marshal(output); err == nil {
			outputJSON = string(b)
			updates["output_json"] = outputJSON
		}
	}
	res := e.db.Model(&po.FlowStepRun{}).
		Where("id = ? AND status = ?", sr.ID, po.FlowStepRunning).
		Updates(updates)
	if res.Error != nil {
		logger.Warn("flowengine: finish step run %s failed: %v", sr.ID, res.Error)
		return
	}
	if res.RowsAffected == 0 {
		return
	}
	e.removeWaiter(run.ID, st.ID)
	e.addEvent(run.ID, st.ID, po.FlowStepRunning, status, message)
	e.advanceAfterStep(run, def, st, status, outputJSON, message, sr.BranchID)
}

// advanceAfterStep 根据已落终态的步骤推进流程：
//   - 主路径步骤成功走 next、失败走 onFailure 或结束；
//   - fork 成功保存上下文并清空主游标（分支由调度循环拉起）；
//   - 分支步骤（branchID 非空）成功时立即启动下一分支步骤或到达 join 等待汇合，
//     失败时只把失败留在步骤记录上，由 join 根据汇合策略判定；
//   - join 成功后按主路径 next 继续。
func (e *Engine) advanceAfterStep(run *po.FlowRun, def *Definition, st *StepDef,
	stepStatus, outputJSON, message, branchID string) {
	now := e.now()
	switch stepStatus {
	case po.FlowStepSucceeded:
		ctxJSON := mergeStepOutput(run.ContextJSON, st.ID, outputJSON)
		if st.Type == StepTypeFork {
			updates := map[string]any{
				"context_json": ctxJSON,
				"updated_at":   now.Format(dbTimeLayout),
			}
			if run.CurrentStepID == st.ID {
				updates["current_step_id"] = ""
			}
			res := e.db.Model(&po.FlowRun{}).
				Where("id = ? AND status = ?", run.ID, po.FlowRunning).
				Updates(updates)
			if res.Error == nil && res.RowsAffected > 0 {
				if run.CurrentStepID == st.ID {
					run.CurrentStepID = ""
				}
				run.ContextJSON = ctxJSON
			}
			return
		}
		if branchID != "" {
			ctxJSON = mergeStepOutput(run.ContextJSON, st.ID, outputJSON)
			if st.Next != "" {
				if nextSt := def.StepByID(st.Next); nextSt != nil && nextSt.Type != StepTypeJoin {
					res := e.db.Model(&po.FlowRun{}).
						Where("id = ? AND status = ?", run.ID, po.FlowRunning).
						Update("context_json", ctxJSON)
					if res.Error == nil && res.RowsAffected > 0 {
						run.ContextJSON = ctxJSON
					}
					e.startStepRun(run, def, nextSt, branchID)
					return
				}
			}
			// 到达 join（或分支终止）：仅保存上下文，由 evaluateJoin 汇总。
			res := e.db.Model(&po.FlowRun{}).
				Where("id = ? AND status = ?", run.ID, po.FlowRunning).
				Update("context_json", ctxJSON)
			if res.Error == nil && res.RowsAffected > 0 {
				run.ContextJSON = ctxJSON
			}
			return
		}
		nextTarget := st.Next
		if st.Type == StepTypeCondition {
			// condition：结果为 true 走 next，否则走 elseNext（为空即结束）。
			nextTarget = st.ElseNext
			var out struct {
				Result bool `json:"result"`
			}
			if json.Unmarshal([]byte(outputJSON), &out) == nil && out.Result {
				nextTarget = st.Next
			}
		}
		if nextTarget == "" {
			if run.FailureReason != "" {
				e.finishRun(run, po.FlowFailed, run.FailureReason, ctxJSON)
				return
			}
			e.finishRun(run, po.FlowSucceeded, "", ctxJSON)
			return
		}
		res := e.db.Model(&po.FlowRun{}).
			Where("id = ? AND status = ?", run.ID, po.FlowRunning).
			Updates(map[string]any{
				"current_step_id": nextTarget,
				"context_json":    ctxJSON,
				"updated_at":      now.Format(dbTimeLayout),
			})
		if res.Error == nil && res.RowsAffected > 0 {
			run.CurrentStepID = nextTarget
			run.ContextJSON = ctxJSON
		}

	case po.FlowStepFailed:
		if branchID != "" {
			// 并行分支步骤失败：结果记录在步骤记录上，由 join 汇合策略统一处理。
			return
		}
		reason := strings.TrimSpace(message)
		if reason == "" {
			reason = "步骤执行失败"
		}
		firstFailure := run.FailureReason
		if firstFailure == "" {
			firstFailure = fmt.Sprintf("步骤「%s」执行失败: %s", stepDisplayName(st), reason)
		}
		if st.OnFailure != "" {
			res := e.db.Model(&po.FlowRun{}).
				Where("id = ? AND status = ?", run.ID, po.FlowRunning).
				Updates(map[string]any{
					"current_step_id": st.OnFailure,
					"failure_reason":  firstFailure,
					"updated_at":      now.Format(dbTimeLayout),
				})
			if res.Error == nil && res.RowsAffected > 0 {
				run.CurrentStepID = st.OnFailure
				run.FailureReason = firstFailure
			}
			return
		}
		finalMsg := firstFailure
		if run.FailureReason != "" {
			finalMsg = fmt.Sprintf("%s; 失败分支步骤「%s」失败: %s", run.FailureReason, stepDisplayName(st), reason)
		}
		e.finishRun(run, po.FlowFailed, finalMsg, run.ContextJSON)

	case po.FlowStepCancelled:
		if branchID != "" {
			return
		}
		e.finishRun(run, po.FlowCancelled, "执行中的步骤已取消", run.ContextJSON)
	}
}

// finishRun 把流程执行推进到终态；条件更新保证并发取消/完成只有一方生效。
func (e *Engine) finishRun(run *po.FlowRun, status, message, ctxJSON string) {
	now := e.now()
	updates := map[string]any{
		"status":         status,
		"message":        message,
		"finished_at_ms": now.UnixMilli(),
		"updated_at":     now.Format(dbTimeLayout),
	}
	if ctxJSON != "" {
		updates["context_json"] = ctxJSON
	}
	res := e.db.Model(&po.FlowRun{}).
		Where("id = ? AND status IN ?", run.ID, []string{po.FlowPending, po.FlowRunning}).
		Updates(updates)
	if res.Error != nil {
		logger.Warn("flowengine: finish run %s failed: %v", run.ID, res.Error)
		return
	}
	if res.RowsAffected == 0 {
		return
	}
	e.releaseRunResources(run.ID)
	e.addEvent(run.ID, "", run.Status, status, message)
}

// reconcileOnStart 处理上一进程遗留的 RUNNING 执行。
//
//   - 主游标步骤已终态但未推进（两步更新之间进程退出）：补做推进；
//   - robot_task / action_goal / sub_flow / for_each 步骤已有 external_ref：
//     保持 RUNNING，调度循环继续按句柄恢复跟踪；
//   - wait_point 步骤继续等待新样本；join 步骤交由 evaluateJoin 重新汇总；
//   - 其余执行中的步骤无法确认是否已触达设备：判失败（并行分支内则交由 join 处理）。
//   - 并行分支步骤已成功但其下一分支步骤尚未创建（崩溃窗口）：补启动下一分支步骤。
func (e *Engine) reconcileOnStart() {
	var runs []po.FlowRun
	if err := e.db.Where("status = ?", po.FlowRunning).Find(&runs).Error; err != nil {
		logger.Warn("flowengine: load leftover runs failed: %v", err)
		return
	}
	for i := range runs {
		run := &runs[i]
		def, err := ParseDefinition([]byte(run.DefinitionJSON))
		if err != nil {
			e.finishRun(run, po.FlowFailed, "流程定义无效: "+err.Error(), run.ContextJSON)
			continue
		}
		var stepRuns []po.FlowStepRun
		if err := e.db.Where("run_id = ?", run.ID).Order("created_at ASC, id ASC").Find(&stepRuns).Error; err != nil {
			logger.Warn("flowengine: load leftover step runs for run %s failed: %v", run.ID, err)
			continue
		}
		byStep := make(map[string]*po.FlowStepRun, len(stepRuns))
		for j := range stepRuns {
			byStep[stepRuns[j].StepID] = &stepRuns[j]
		}

		// 1) 主游标缺失/终态修复。
		if run.CurrentStepID != "" {
			st := def.StepByID(run.CurrentStepID)
			if st == nil {
				e.finishRun(run, po.FlowFailed,
					fmt.Sprintf("当前步骤「%s」不存在于流程定义中", run.CurrentStepID), run.ContextJSON)
				continue
			}
			if sr := byStep[st.ID]; sr == nil {
				continue // 步骤尚未开始，调度循环会启动它
			} else if sr.Status != po.FlowStepRunning {
				e.advanceAfterStep(run, def, st, sr.Status, sr.OutputJSON, sr.Message, sr.BranchID)
				continue
			}
		}

		// 2) 所有 RUNNING 步骤对账。
		for j := range stepRuns {
			sr := &stepRuns[j]
			if sr.Status != po.FlowStepRunning {
				continue
			}
			st := def.StepByID(sr.StepID)
			if st == nil {
				e.finishRun(run, po.FlowFailed, fmt.Sprintf("步骤「%s」定义缺失", sr.StepID), run.ContextJSON)
				break
			}
			switch st.Type {
			case StepTypeRobotTask, StepTypeActionGoal:
				if sr.ExternalRef != "" {
					e.addEvent(run.ID, sr.StepID, po.FlowStepRunning, po.FlowStepRunning,
						"网关重启，按机器人任务执行记录恢复跟踪")
					continue
				}
			case StepTypeSubFlow:
				if sr.ExternalRef != "" {
					e.addEvent(run.ID, sr.StepID, po.FlowStepRunning, po.FlowStepRunning,
						"网关重启，按子流程执行记录恢复跟踪")
					continue
				}
			case StepTypeForEach:
				if sr.ExternalRef != "" {
					e.addEvent(run.ID, sr.StepID, po.FlowStepRunning, po.FlowStepRunning,
						"网关重启，按 for_each 进度恢复跟踪")
					continue
				}
			case StepTypeWaitPoint:
				// wait_point 是水平条件等待：重启后继续等新样本即可（样本时间戳
				// 必然晚于步骤 started_at_ms，不会用过期的旧值）。
				e.addEvent(run.ID, sr.StepID, po.FlowStepRunning, po.FlowStepRunning,
					"网关重启，继续等待点位条件")
				continue
			case StepTypeJoin:
				continue // evaluateJoin 重新汇总分支状态
			}
			e.terminalizeStep(run, def, st, sr, po.FlowStepFailed, nil, "网关重启，执行中的步骤状态丢失")
		}

		// 3) 分支步骤终态但下一分支步骤未创建（崩溃窗口）的补齐。
		for j := range stepRuns {
			sr := &stepRuns[j]
			if sr.BranchID == "" || sr.Status != po.FlowStepSucceeded {
				continue
			}
			st := def.StepByID(sr.StepID)
			if st == nil || st.Next == "" {
				continue
			}
			nextSt := def.StepByID(st.Next)
			if nextSt == nil || nextSt.Type == StepTypeJoin {
				continue
			}
			if _, exists := byStep[nextSt.ID]; exists {
				continue
			}
			e.startStepRun(run, def, nextSt, sr.BranchID)
		}
	}
}

func (e *Engine) addEvent(runID, stepID, from, to, message string) {
	ev := &po.FlowEvent{
		RunID:      runID,
		StepID:     stepID,
		FromStatus: from,
		ToStatus:   to,
		Message:    message,
		CreatedAt:  e.now().Format(dbTimeLayout),
	}
	if err := e.db.Create(ev).Error; err != nil {
		logger.Warn("flowengine: create event for run %s failed: %v", runID, err)
	}
}

func inFlightKey(runID, stepID string) string {
	return runID + "\x00" + stepID
}

func stepDisplayName(st *StepDef) string {
	if st == nil {
		return ""
	}
	if strings.TrimSpace(st.Name) != "" {
		return st.Name
	}
	return st.ID
}

// mergeStepOutput 把步骤输出合并进流程上下文 {"steps":{"<stepId>":<output>}}。
func mergeStepOutput(contextJSON, stepID, outputJSON string) string {
	if strings.TrimSpace(outputJSON) == "" {
		return contextJSON
	}
	ctx := map[string]any{}
	if strings.TrimSpace(contextJSON) != "" {
		if err := json.Unmarshal([]byte(contextJSON), &ctx); err != nil {
			ctx = map[string]any{}
		}
	}
	steps, ok := ctx["steps"].(map[string]any)
	if !ok {
		steps = map[string]any{}
		ctx["steps"] = steps
	}
	var output any
	if err := json.Unmarshal([]byte(outputJSON), &output); err != nil {
		output = outputJSON
	}
	steps[stepID] = output
	b, err := json.Marshal(ctx)
	if err != nil {
		return contextJSON
	}
	return string(b)
}
