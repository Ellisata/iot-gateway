// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package flowengine

import (
	"strings"

	"iot-gateway/logger"
	"iot-gateway/model/po"
)

// 资源占用（flowengine P2）：
//
// 流程级互斥资源以数据库租约表 flow_run_resource 仲裁：一行表示某条 RUNNING
// 执行持有某个资源，资源释放即删行。resource 唯一索引保证同一资源同时只有
// 一个持有者，也兜底并发争抢——取消接口（HTTP 协程）与调度协程并发增删租约时
// 由 SQLite 串行化，不再依赖进程内 map。
//
// 申请是"全有或全无"的：一次把流程声明的全部资源作为多行单语句 INSERT 写入，
// 避免两条流程各占一半、互相等待的死锁。PENDING 执行只有在资源全部可用时才被
// 提升为 RUNNING；资源不可用时按 ResourcePolicy 排队（默认，保持 PENDING 并写
// message）或直接失败（reject）。流程进入终态（成功/失败/取消）时释放它的
// 全部租约。
//
// 资源名是自由命名字符串（如 robot-a / cnc-1），不需要单独注册表：谁先声明
// 谁就参与互斥。网关重启后清理不属于 RUNNING 执行的孤儿租约，再按 RUNNING
// 执行的定义快照补齐租约；残留执行若互相冲突（正常不会发生），按
// started_at_ms 先到先得，后到的以失败结束。

// acquireRunResources 为一条 PENDING 执行申请流程级资源。
// 返回 true 表示资源已全部占用（可以进入 RUNNING）。
func (e *Engine) acquireRunResources(run *po.FlowRun, def *Definition) bool {
	if len(def.Resources) == 0 {
		return true
	}
	busy, err := e.holdRunResources(run.ID, def.Resources)
	if err != nil {
		// 数据库错误不判失败：保持 PENDING，下一轮 tick 重试。
		logger.Warn("flowengine: acquire resources for run %s failed: %v", run.ID, err)
		return false
	}
	if len(busy) == 0 {
		return true
	}

	if def.ResourcePolicy == ResourcePolicyReject {
		e.finishRun(run, po.FlowFailed, "资源被占用: "+strings.Join(busy, ", "), run.ContextJSON)
		return false
	}

	msg := "等待资源: " + strings.Join(busy, ", ")
	if strings.TrimSpace(run.Message) != msg {
		now := e.now()
		if err := e.db.Model(&po.FlowRun{}).
			Where("id = ? AND status = ?", run.ID, po.FlowPending).
			Updates(map[string]any{
				"message":    msg,
				"updated_at": now.Format(dbTimeLayout),
			}).Error; err != nil {
			logger.Warn("flowengine: update waiting message for run %s failed: %v", run.ID, err)
		} else {
			run.Message = msg
		}
	}
	return false
}

// holdRunResources 全有或全无地为一条执行写入一组资源租约。
// 返回被其他执行占用的资源名（按 resources 顺序）；为空表示已全部持有。
//
// 先查再批量插入（GORM 把多行合成一条 INSERT，天然原子）；唯一索引
// idx_flow_run_resource_active 兜底并发争抢，插入失败时重新查询占用者给出提示。
func (e *Engine) holdRunResources(runID string, resources []string) ([]string, error) {
	var held []po.FlowRunResource
	if err := e.db.Where("resource IN ?", resources).Find(&held).Error; err != nil {
		return nil, err
	}
	if busy := busyResources(resources, held, runID); len(busy) > 0 {
		return busy, nil
	}
	now := e.now().Format(dbTimeLayout)
	rows := make([]po.FlowRunResource, 0, len(resources))
	for _, res := range resources {
		rows = append(rows, po.FlowRunResource{RunID: runID, Resource: res, AcquiredAt: now})
	}
	if err := e.db.Create(&rows).Error; err != nil {
		if !isUniqueConstraintErr(err) {
			return nil, err
		}
		var again []po.FlowRunResource
		if qerr := e.db.Where("resource IN ?", resources).Find(&again).Error; qerr == nil {
			if busy := busyResources(resources, again, runID); len(busy) > 0 {
				return busy, nil
			}
		}
		// 争抢冲突但查询不到具体占用者时仍按整体被占用处理。
		return append([]string(nil), resources...), nil
	}
	return nil, nil
}

// busyResources 按 resources 的顺序列出被其他执行占用的资源名。
func busyResources(resources []string, held []po.FlowRunResource, runID string) []string {
	ownerBy := make(map[string]string, len(held))
	for _, h := range held {
		ownerBy[h.Resource] = h.RunID
	}
	var busy []string
	for _, res := range resources {
		if owner, ok := ownerBy[res]; ok && owner != runID {
			busy = append(busy, res)
		}
	}
	return busy
}

func isUniqueConstraintErr(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unique")
}

// releaseRunResources 释放一条执行持有的全部资源（未持有任何资源时无操作）。
func (e *Engine) releaseRunResources(runID string) {
	if err := e.db.Where("run_id = ?", runID).Delete(&po.FlowRunResource{}).Error; err != nil {
		logger.Warn("flowengine: release resources for run %s failed: %v", runID, err)
	}
}

// rebuildResources 在启动对账之后对账资源租约：
//
//  1. 删除不属于 RUNNING 执行的孤儿租约（PENDING 不持有租约；上一进程异常退出
//     遗留的终态/已取消执行应当被清掉）；
//  2. 按 started_at_ms 先到先得为缺少租约的 RUNNING 执行补齐租约（兼容租约表
//     上线前的旧执行：它们只有定义快照没有租约行）；与更早执行冲突时，后到的
//     以失败结束并标记其执行中步骤。
func (e *Engine) rebuildResources() {
	activeIDs := e.db.Model(&po.FlowRun{}).Select("id").Where("status = ?", po.FlowRunning)
	if err := e.db.Where("run_id NOT IN (?)", activeIDs).Delete(&po.FlowRunResource{}).Error; err != nil {
		logger.Warn("flowengine: clean orphan resource leases failed: %v", err)
		return
	}
	var runs []po.FlowRun
	if err := e.db.Where("status = ?", po.FlowRunning).
		Order("started_at_ms ASC, created_at ASC, id ASC").Find(&runs).Error; err != nil {
		logger.Warn("flowengine: rebuild resources failed: %v", err)
		return
	}
	for i := range runs {
		run := &runs[i]
		def, err := ParseDefinition([]byte(run.DefinitionJSON))
		if err != nil || len(def.Resources) == 0 {
			continue
		}
		var owned []po.FlowRunResource
		if err := e.db.Where("run_id = ?", run.ID).Find(&owned).Error; err != nil {
			logger.Warn("flowengine: load leases for run %s failed: %v", run.ID, err)
			continue
		}
		ownedSet := make(map[string]struct{}, len(owned))
		for _, h := range owned {
			ownedSet[h.Resource] = struct{}{}
		}
		var missing []string
		for _, res := range def.Resources {
			if _, ok := ownedSet[res]; !ok {
				missing = append(missing, res)
			}
		}
		if len(missing) == 0 {
			continue
		}
		busy, err := e.holdRunResources(run.ID, missing)
		if err != nil {
			logger.Warn("flowengine: rebuild leases for run %s failed: %v", run.ID, err)
			continue
		}
		if len(busy) > 0 {
			e.failRunResourceConflict(run, busy[0])
			continue
		}
	}
}

// failRunResourceConflict 重启对账发现资源被更早的执行占用：把当前执行中的
// 步骤标失败并以 FAILED 结束流程。
func (e *Engine) failRunResourceConflict(run *po.FlowRun, resource string) {
	now := e.now()
	msg := "资源「" + resource + "」被其他执行占用"
	e.db.Model(&po.FlowStepRun{}).
		Where("run_id = ? AND status = ?", run.ID, po.FlowStepRunning).
		Updates(map[string]any{
			"status":         po.FlowStepFailed,
			"message":        msg,
			"finished_at_ms": now.UnixMilli(),
			"updated_at":     now.Format(dbTimeLayout),
		})
	e.finishRun(run, po.FlowFailed, msg, run.ContextJSON)
}
