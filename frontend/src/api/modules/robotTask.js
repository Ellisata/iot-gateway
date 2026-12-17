// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

import request from '@/api'

/**
 * 任务定义分页
 * @param {{page:number,size:number,taskName?:string,targetDeviceId?:string}} params
 */
export function pageRobotTaskDefs(params = {}) {
  return request({
    url: '/robotTaskDef/page',
    method: 'get',
    params,
  })
}

/** 任务定义详情 */
export function getRobotTaskDef(id) {
  return request({
    url: '/robotTaskDef/get',
    method: 'get',
    params: { id },
  })
}

/** 创建任务定义 */
export function createRobotTaskDef(data) {
  return request({
    url: '/robotTaskDef/create',
    method: 'post',
    data,
  })
}

/** 更新任务定义（整对象覆盖，data 含 id） */
export function updateRobotTaskDef(data) {
  return request({
    url: '/robotTaskDef/update',
    method: 'post',
    data,
  })
}

/** 删除任务定义（历史执行记录保留） */
export function deleteRobotTaskDef(id) {
  return request({
    url: '/robotTaskDef/delete',
    method: 'post',
    data: { id },
  })
}

/**
 * 执行记录分页
 * @param {{page:number,size:number,status?:string,taskName?:string,taskDefId?:string,targetDeviceId?:string,targetDeviceCode?:string}} params
 */
export function pageRobotTaskRuns(params = {}) {
  return request({
    url: '/robotTaskRun/page',
    method: 'get',
    params,
  })
}

/** 执行记录详情 */
export function getRobotTaskRun(id) {
  return request({
    url: '/robotTaskRun/get',
    method: 'get',
    params: { id },
  })
}

/** 执行状态迁移事件（按时间正序，limit 默认 100、最大 500） */
export function getRobotTaskRunEvents(runId, limit = 100) {
  return request({
    url: '/robotTaskRun/events',
    method: 'get',
    params: { runId, limit },
  })
}

/** 执行任务：按任务定义 ID 创建并异步下发一次执行 */
export function executeRobotTaskRun(taskDefId) {
  return request({
    url: '/robotTaskRun/execute',
    method: 'post',
    data: { taskDefId },
  })
}

/** 按执行记录快照重新执行 */
export function reExecuteRobotTaskRun(id) {
  return request({
    url: '/robotTaskRun/reExecute',
    method: 'post',
    data: { id },
  })
}

/**
 * 取消执行。
 *
 * 动作模式下成功返回只代表取消请求已送达驱动：执行可能仍是 RUNNING，
 * 以后续状态查询的终态为准。
 */
export function cancelRobotTaskRun(id) {
  return request({
    url: '/robotTaskRun/cancel',
    method: 'post',
    data: { id },
  })
}
