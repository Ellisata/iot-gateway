// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

import request from '@/api'

/**
 * 流程定义分页
 * @param {{page:number,size:number,name?:string,status?:number}} params
 */
export function pageFlowDefs(params = {}) {
  return request({
    url: '/flowDef/page',
    method: 'get',
    params,
  })
}

/** 流程定义详情 */
export function getFlowDef(id) {
  return request({
    url: '/flowDef/get',
    method: 'get',
    params: { id },
  })
}

/** 汇总现有流程定义中声明过的互斥资源名（去重排序），供表单下拉补全 */
export function getFlowResourceOptions() {
  return request({
    url: '/flowDef/resourceOptions',
    method: 'get',
  })
}

/** 创建流程定义 */
export function createFlowDef(data) {
  return request({
    url: '/flowDef/create',
    method: 'post',
    data,
  })
}

/** 更新流程定义（整对象覆盖，data 含 id） */
export function updateFlowDef(data) {
  return request({
    url: '/flowDef/update',
    method: 'post',
    data,
  })
}

/** 删除流程定义（历史执行记录保留） */
export function deleteFlowDef(id) {
  return request({
    url: '/flowDef/delete',
    method: 'post',
    data: { id },
  })
}

/**
 * 执行流程
 * @param {string} flowId
 * @param {Object} [params]
 */
export function executeFlowRun(flowId, params) {
  return request({
    url: '/flowRun/execute',
    method: 'post',
    data: { flowId, params: params || undefined },
  })
}

/**
 * 流程执行记录分页
 * @param {{page:number,size:number,status?:string,flowId?:string,flowName?:string}} params
 */
export function pageFlowRuns(params = {}) {
  return request({
    url: '/flowRun/page',
    method: 'get',
    params,
  })
}

/** 流程执行记录详情（含步骤执行记录） */
export function getFlowRun(id) {
  return request({
    url: '/flowRun/get',
    method: 'get',
    params: { id },
  })
}

/** 流程执行状态迁移事件（按时间正序，limit 默认 100、最大 500） */
export function getFlowRunEvents(runId, limit = 100) {
  return request({
    url: '/flowRun/events',
    method: 'get',
    params: { runId, limit },
  })
}

/** 取消流程执行 */
export function cancelFlowRun(id) {
  return request({
    url: '/flowRun/cancel',
    method: 'post',
    data: { id },
  })
}

/**
 * 定时调度分页
 * @param {{page:number,size:number,name?:string,flowId?:string,status?:number}} params
 */
export function pageFlowSchedules(params = {}) {
  return request({
    url: '/flowSchedule/page',
    method: 'get',
    params,
  })
}

/** 定时调度详情 */
export function getFlowSchedule(id) {
  return request({
    url: '/flowSchedule/get',
    method: 'get',
    params: { id },
  })
}

/** 创建定时调度 */
export function createFlowSchedule(data) {
  return request({
    url: '/flowSchedule/create',
    method: 'post',
    data,
  })
}

/** 更新定时调度（整对象覆盖，data 含 id） */
export function updateFlowSchedule(data) {
  return request({
    url: '/flowSchedule/update',
    method: 'post',
    data,
  })
}

/** 删除定时调度（历史流程执行记录保留） */
export function deleteFlowSchedule(id) {
  return request({
    url: '/flowSchedule/delete',
    method: 'post',
    data: { id },
  })
}

/**
 * 报警触发流程配置分页
 * @param {{page:number,size:number,name?:string,flowId?:string,status?:number}} params
 */
export function pageFlowAlarmTriggers(params = {}) {
  return request({
    url: '/flowAlarmTrigger/page',
    method: 'get',
    params,
  })
}

/** 报警触发流程配置详情 */
export function getFlowAlarmTrigger(id) {
  return request({
    url: '/flowAlarmTrigger/get',
    method: 'get',
    params: { id },
  })
}

/** 创建报警触发流程配置 */
export function createFlowAlarmTrigger(data) {
  return request({
    url: '/flowAlarmTrigger/create',
    method: 'post',
    data,
  })
}

/** 更新报警触发流程配置（整对象覆盖，data 含 id） */
export function updateFlowAlarmTrigger(data) {
  return request({
    url: '/flowAlarmTrigger/update',
    method: 'post',
    data,
  })
}

/** 删除报警触发流程配置（历史流程执行记录保留） */
export function deleteFlowAlarmTrigger(id) {
  return request({
    url: '/flowAlarmTrigger/delete',
    method: 'post',
    data: { id },
  })
}
