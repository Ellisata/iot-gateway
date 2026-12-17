<!--
// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors
-->

<!--
  流程执行记录（任务调度引擎）。

  每次执行对流程定义做快照，由 flowengine 逐步推进；页面负责跟踪状态、
  查看步骤记录与事件时间线、取消执行中的流程。运行中的记录每 3 秒自动刷新。
-->
<template>
  <div class="iot-page">
    <header class="iot-head iot-enter">
      <div class="iot-head-main">
        <div class="iot-head-top">
          <p class="iot-eyebrow">
            <span class="iot-eyebrow-dot" aria-hidden="true" />
            {{ t('menu.industrial') }}
          </p>
        </div>
        <div class="iot-title-row">
          <h1 class="iot-title">{{ t('flowRun.title') }}</h1>
          <span class="iot-head-sub">{{ t('flowRun.subtitle') }}</span>
        </div>
      </div>
      <div class="iot-head-aside">
        <div class="iot-stat">
          <span class="iot-stat-num">{{ total }}</span>
          <span class="iot-stat-label">{{ t('flowRun.totalUnit') }}</span>
        </div>
      </div>
    </header>

    <section class="iot-panel iot-enter" style="animation-delay: 60ms">
      <div class="iot-toolbar">
        <div class="iot-toolbar-filters">
          <el-input
            v-model="queryForm.flowName"
            class="iot-search"
            :placeholder="t('flowRun.searchFlowName')"
            clearable
            @keyup.enter="handleSearch"
          >
            <template #prefix>
              <el-icon><Search /></el-icon>
            </template>
          </el-input>
          <el-select
            v-model="queryForm.status"
            style="width: 150px"
            clearable
            :placeholder="t('flowRun.statusFilter')"
            @change="handleSearch"
          >
            <el-option
              v-for="item in STATUS_OPTIONS"
              :key="item"
              :label="t(`flowRun.status.${item}`)"
              :value="item"
            />
          </el-select>
          <el-button type="primary" @click="handleSearch">{{ t('common.search') }}</el-button>
          <el-button @click="handleReset">{{ t('common.reset') }}</el-button>
        </div>
        <div class="iot-toolbar-actions">
          <el-button :icon="Refresh" :loading="loading" @click="fetchList()">
            {{ t('common.refresh') }}
          </el-button>
        </div>
      </div>

      <el-table class="iot-table" :data="tableData" v-loading="loading" row-key="id" style="width: 100%">
        <el-table-column :label="t('flowRun.flowName')" min-width="180">
          <template #default="{ row }">
            <div class="iot-name-cell">
              <span class="iot-name-mark" aria-hidden="true">
                <el-icon><TopologyStar /></el-icon>
              </span>
              <span class="iot-name-text" :title="row.flowName">{{ row.flowName || '—' }}</span>
            </div>
          </template>
        </el-table-column>

        <el-table-column :label="t('flowRun.statusColumn')" width="160">
          <template #default="{ row }">
            <div class="status-cell">
              <span class="iot-pill" :class="statusClass(row.status)">
                <span class="iot-pill-dot" aria-hidden="true" />
                {{ statusLabel(row.status) }}
              </span>
              <span v-if="row.currentStepId" class="state-detail">{{ row.currentStepId }}</span>
            </div>
          </template>
        </el-table-column>

        <el-table-column :label="t('flowRun.source')" width="130">
          <template #default="{ row }">
            <div class="source-cell">
              <span class="source-name">{{ row.source || '—' }}</span>
              <span v-if="row.operator" class="source-operator">{{ row.operator }}</span>
            </div>
          </template>
        </el-table-column>

        <el-table-column :label="t('flowRun.duration')" width="100" align="right">
          <template #default="{ row }">{{ durationText(row) }}</template>
        </el-table-column>

        <el-table-column prop="createdAt" :label="t('flowRun.createdAt')" width="170"
          class-name="iot-col-time" />

        <el-table-column prop="message" :label="t('flowRun.message')" min-width="200"
          show-overflow-tooltip class-name="iot-col-muted" />

        <el-table-column :label="t('common.action')" width="110" align="center" fixed="right">
          <template #default="{ row }">
            <div class="iot-row-actions">
              <el-tooltip :content="t('common.view')" placement="top">
                <el-button class="iot-row-btn" type="primary" link size="small" :icon="Eye"
                  :aria-label="t('common.view')" @click="openDetail(row)" />
              </el-tooltip>
              <el-tooltip v-if="canCancel(row)" :content="t('flowRun.cancel')" placement="top">
                <el-button class="iot-row-btn" type="warning" link size="small" :icon="CircleX"
                  :aria-label="t('flowRun.cancel')" @click="handleCancel(row)" />
              </el-tooltip>
            </div>
          </template>
        </el-table-column>

        <template #empty>
          <div class="iot-empty">
            <span class="iot-empty-mark" aria-hidden="true">
              <el-icon><TopologyStar /></el-icon>
            </span>
            <p class="iot-empty-title">{{ t('flowRun.emptyTitle') }}</p>
            <p class="iot-empty-hint">{{ t('flowRun.emptyHint') }}</p>
          </div>
        </template>
      </el-table>

      <div class="iot-pager">
        <el-pagination
          v-model:current-page="currentPage"
          v-model:page-size="pageSize"
          :page-sizes="PAGE_SIZES"
          :total="total"
          layout="total, sizes, prev, pager, next, jumper"
          background
          @size-change="handleSizeChange"
          @current-change="handlePageChange"
        />
      </div>
    </section>

    <el-drawer
      v-model="detailVisible"
      :title="t('flowRun.detailTitle')"
      size="min(960px, 96vw)"
      append-to-body
      class="flow-run-detail"
    >
      <div v-loading="detailLoading" class="detail-body">
        <template v-if="detailRun">
          <el-descriptions :column="2" border size="small" class="detail-desc">
            <el-descriptions-item :label="t('flowRun.flowName')">{{ detailRun.flowName || '—' }}</el-descriptions-item>
            <el-descriptions-item :label="t('common.status')">
              <span class="iot-pill" :class="statusClass(detailRun.status)">
                <span class="iot-pill-dot" aria-hidden="true" />
                {{ statusLabel(detailRun.status) }}
              </span>
            </el-descriptions-item>
            <el-descriptions-item :label="t('flowRun.currentStep')">{{ detailRun.currentStepId || '—' }}</el-descriptions-item>
            <el-descriptions-item :label="t('flowRun.source')">
              {{ detailRun.source || '—' }}<template v-if="detailRun.operator"> · {{ detailRun.operator }}</template>
            </el-descriptions-item>
            <el-descriptions-item :label="t('flowRun.startedAt')">{{ formatMS(detailRun.startedAtMs) }}</el-descriptions-item>
            <el-descriptions-item :label="t('flowRun.finishedAt')">{{ formatMS(detailRun.finishedAtMs) }}</el-descriptions-item>
            <el-descriptions-item :label="t('flowRun.createdAt')">{{ detailRun.createdAt || '—' }}</el-descriptions-item>
            <el-descriptions-item :label="t('flowRun.duration')">{{ durationText(detailRun) }}</el-descriptions-item>
            <el-descriptions-item v-if="detailRun.failureReason" :label="t('flowRun.failureReason')" :span="2">
              {{ detailRun.failureReason }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('flowRun.message')" :span="2">
              {{ detailRun.message || '—' }}
            </el-descriptions-item>
          </el-descriptions>

          <h4 class="detail-section-title">{{ t('flowRun.graphTitle') }}</h4>
          <FlowGraphCanvas
            canvas-id="flowRunCanvas"
            :graph-nodes="runGraphNodes"
            :status-map="runStatusMap"
            :selected-id="selectedStepId || detailRun.currentStepId || ''"
            height="340px"
            @select="selectStep"
          />
          <div class="graph-legend">
            <span v-for="s in LEGEND_STATUSES" :key="s" class="legend-item">
              <i class="legend-dot" :class="`is-${s.toLowerCase()}`" aria-hidden="true" />
              {{ t(`flowRun.status.${s}`) }}
            </span>
          </div>

          <h4 class="detail-section-title">{{ t('flowRun.stepsTitle') }}</h4>
          <el-table :data="detailRun.steps || []" size="small" class="iot-table" style="width: 100%">
            <el-table-column type="expand">
              <template #default="{ row }">
                <div class="step-detail">
                  <div class="step-detail-label">{{ t('flowRun.stepConfig') }}</div>
                  <pre class="json-block">{{ prettyJson(JSON.stringify(row.config || {})) }}</pre>
                  <template v-if="row.outputJson">
                    <div class="step-detail-label">{{ t('flowRun.stepOutput') }}</div>
                    <pre class="json-block">{{ prettyJson(row.outputJson) }}</pre>
                  </template>
                </div>
              </template>
            </el-table-column>
            <el-table-column :label="t('flowRun.stepId')" min-width="150">
              <template #default="{ row }">
                <div class="step-name-cell">
                  <span class="step-name">{{ row.stepName || row.stepId }}</span>
                  <span v-if="row.stepName && row.stepName !== row.stepId" class="step-id">{{ row.stepId }}</span>
                </div>
              </template>
            </el-table-column>
            <el-table-column :label="t('flowRun.stepType')" width="120">
              <template #default="{ row }">{{ t(`flowDef.stepType.${row.stepType}`) }}</template>
            </el-table-column>
            <el-table-column :label="t('common.status')" width="120" align="center">
              <template #default="{ row }">
                <span class="iot-pill" :class="statusClass(row.status)">
                  <span class="iot-pill-dot" aria-hidden="true" />
                  {{ statusLabel(row.status) }}
                </span>
              </template>
            </el-table-column>
            <el-table-column :label="t('flowRun.stepDuration')" width="90" align="right">
              <template #default="{ row }">{{ stepDurationText(row) }}</template>
            </el-table-column>
            <el-table-column prop="message" :label="t('flowRun.message')" min-width="170"
              show-overflow-tooltip class-name="iot-col-muted" />
            <el-table-column prop="externalRef" :label="t('flowRun.externalRef')" min-width="140"
              class-name="iot-code-text" show-overflow-tooltip />
          </el-table>
          <p v-if="!(detailRun.steps || []).length" class="detail-empty">{{ t('flowRun.noSteps') }}</p>

          <h4 class="detail-section-title">{{ t('flowRun.eventsTitle') }}</h4>
          <el-table :data="detailEvents" size="small" class="iot-table" style="width: 100%">
            <el-table-column prop="createdAt" :label="t('flowRun.eventTime')" width="170"
              class-name="iot-col-time" />
            <el-table-column :label="t('flowRun.stepId')" width="130">
              <template #default="{ row }">{{ row.stepId || '—' }}</template>
            </el-table-column>
            <el-table-column :label="t('flowRun.eventTransition')" width="210">
              <template #default="{ row }">
                <span class="transition">{{ row.fromStatus || '∅' }} → {{ row.toStatus }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="message" :label="t('flowRun.message')" min-width="200"
              class-name="iot-col-muted" />
          </el-table>
          <p v-if="!detailEvents.length" class="detail-empty">{{ t('flowRun.noEvents') }}</p>
        </template>

        <div v-if="detailRun && canCancel(detailRun)" class="detail-footer">
          <el-button type="warning" :icon="CircleX" :loading="cancelLoading" @click="handleCancel(detailRun)">
            {{ t('flowRun.cancel') }}
          </el-button>
        </div>
      </div>
    </el-drawer>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  IconCircleX as CircleX,
  IconEye as Eye,
  IconRefresh as Refresh,
  IconSearch as Search,
  IconTopologyStar as TopologyStar,
} from '@tabler/icons-vue'
import { useI18n } from 'vue-i18n'
import {
  cancelFlowRun,
  getFlowRun,
  getFlowRunEvents,
  pageFlowRuns,
} from '@/api/modules/flow'
import FlowGraphCanvas from '@/components/flow/FlowGraphCanvas.vue'

const { t } = useI18n()

const PAGE_SIZES = [10, 20, 50, 100]
const DEFAULT_PAGE_SIZE = 20
const STATUS_OPTIONS = ['PENDING', 'RUNNING', 'SUCCEEDED', 'FAILED', 'CANCELLED']
const STATUS_CLASS = {
  PENDING: 'is-blue',
  RUNNING: 'is-amber',
  SUCCEEDED: 'is-green',
  FAILED: 'is-rose',
  CANCELLED: 'is-gray',
}
const ACTIVE_STATUSES = new Set(['PENDING', 'RUNNING'])
const STATUS_LABEL_KEYS = {
  PENDING: 'flowRun.status.PENDING',
  RUNNING: 'flowRun.status.RUNNING',
  SUCCEEDED: 'flowRun.status.SUCCEEDED',
  FAILED: 'flowRun.status.FAILED',
  CANCELLED: 'flowRun.status.CANCELLED',
  // 步骤终态复用同一组文案
}
const LEGEND_STATUSES = ['RUNNING', 'SUCCEEDED', 'FAILED', 'CANCELLED']
// 同一步骤多次执行记录时的聚合优先级（异常优先展示）。
const STATUS_PRIORITY = { RUNNING: 4, FAILED: 3, CANCELLED: 2, SUCCEEDED: 1 }
const STEP_STATUS_LABELS = {
  RUNNING: 'flowRun.status.RUNNING',
  SUCCEEDED: 'flowRun.status.SUCCEEDED',
  FAILED: 'flowRun.status.FAILED',
  CANCELLED: 'flowRun.status.CANCELLED',
}

const loading = ref(false)
const tableData = ref([])
const total = ref(0)
const currentPage = ref(1)
const pageSize = ref(DEFAULT_PAGE_SIZE)
const queryForm = reactive({ flowName: '', status: '' })
const appliedQuery = reactive({ flowName: '', status: '' })

const detailVisible = ref(false)
const detailLoading = ref(false)
const detailRun = ref(null)
const detailEvents = ref([])
const cancelLoading = ref(false)
const selectedStepId = ref('')

// 执行视图画布：节点来自执行快照 definitionSteps，状态按步骤记录聚合。
const runGraphNodes = computed(() => (detailRun.value?.definitionSteps || []).map((st) => {
  const cfg = st.config || {}
  return {
    id: st.id,
    name: st.name || '',
    type: st.type,
    next: st.type === 'fork' ? '' : (st.next || ''),
    elseNext: st.elseNext || '',
    onFailure: st.onFailure || '',
    branches: st.type === 'fork' ? (cfg.branches || []) : [],
    join: st.type === 'fork' ? (cfg.join || '') : '',
  }
}))

const runStatusMap = computed(() => {
  const map = {}
  for (const sr of detailRun.value?.steps || []) {
    if (!sr?.stepId || !sr.status) continue
    const prev = map[sr.stepId]
    if (!prev || (STATUS_PRIORITY[sr.status] || 0) > (STATUS_PRIORITY[prev] || 0)) {
      map[sr.stepId] = sr.status
    }
  }
  return map
})

function selectStep(id) {
  selectedStepId.value = selectedStepId.value === id ? '' : id
}

let refreshTimer = null

function statusLabel(status) {
  const key = STATUS_LABEL_KEYS[status] || STEP_STATUS_LABELS[status]
  return key ? t(key) : status
}

function statusClass(status) {
  return STATUS_CLASS[status] || 'is-gray'
}

function isActive(row) {
  return row && ACTIVE_STATUSES.has(row.status)
}

function canCancel(row) {
  return isActive(row)
}

function formatMS(ms) {
  if (!ms) return '—'
  const d = new Date(ms)
  return Number.isNaN(d.getTime()) ? '—' : d.toLocaleString()
}

function durationBetween(start, end) {
  if (!start) return '—'
  const endMs = end || Date.now()
  const seconds = Math.max(0, Math.round((endMs - start) / 1000))
  if (seconds < 60) return `${seconds}s`
  const minutes = Math.floor(seconds / 60)
  return `${minutes}m ${seconds % 60}s`
}

function durationText(row) {
  return durationBetween(row?.startedAtMs, row?.finishedAtMs)
}

function stepDurationText(row) {
  return durationBetween(row?.startedAtMs, row?.finishedAtMs)
}

function prettyJson(raw) {
  if (!raw) return ''
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}

function ensureRefreshTimer() {
  const need = tableData.value.some(isActive) || (detailVisible.value && isActive(detailRun.value))
  if (need && !refreshTimer) {
    refreshTimer = setInterval(() => {
      fetchList(true)
      if (detailVisible.value && isActive(detailRun.value)) {
        fetchDetail(detailRun.value.id, true)
      }
    }, 3000)
  } else if (!need && refreshTimer) {
    clearInterval(refreshTimer)
    refreshTimer = null
  }
}

onBeforeUnmount(() => {
  if (refreshTimer) clearInterval(refreshTimer)
  refreshTimer = null
})

async function fetchList(silent = false) {
  if (!silent) loading.value = true
  try {
    const res = await pageFlowRuns({
      page: currentPage.value,
      size: pageSize.value,
      status: appliedQuery.status || undefined,
      flowName: appliedQuery.flowName || undefined,
    })
    tableData.value = res?.records ?? []
    total.value = res?.total ?? 0
  } catch {
    // 错误提示由响应拦截器统一给出；保留上一帧
  } finally {
    if (!silent) loading.value = false
    ensureRefreshTimer()
  }
}

function handleSearch() {
  appliedQuery.flowName = queryForm.flowName.trim()
  appliedQuery.status = queryForm.status || ''
  currentPage.value = 1
  fetchList()
}

function handleReset() {
  queryForm.flowName = ''
  queryForm.status = ''
  appliedQuery.flowName = ''
  appliedQuery.status = ''
  currentPage.value = 1
  fetchList()
}

function handlePageChange() {
  fetchList()
}

function handleSizeChange() {
  currentPage.value = 1
  fetchList()
}

async function fetchDetail(id, silent = false) {
  if (!silent) detailLoading.value = true
  try {
    const [run, events] = await Promise.all([
      getFlowRun(id),
      getFlowRunEvents(id, 200),
    ])
    if (detailRun.value?.id && detailRun.value.id !== id) return
    detailRun.value = run
    detailEvents.value = Array.isArray(events) ? events : []
  } catch {
    // 错误提示由响应拦截器统一给出
  } finally {
    if (!silent) detailLoading.value = false
    ensureRefreshTimer()
  }
}

function openDetail(row) {
  detailRun.value = row
  detailEvents.value = []
  selectedStepId.value = ''
  detailVisible.value = true
  fetchDetail(row.id)
}

async function handleCancel(row) {
  if (!row) return
  try {
    await ElMessageBox.confirm(
      t('flowRun.cancelConfirm', { name: row.flowName || row.id }),
      t('flowRun.cancel'),
      {
        type: 'warning',
        confirmButtonText: t('common.confirm'),
        cancelButtonText: t('common.cancel'),
      },
    )
  } catch {
    return
  }
  cancelLoading.value = true
  try {
    await cancelFlowRun(row.id)
    ElMessage.success(t('flowRun.cancelSuccess'))
    fetchList(true)
    if (detailVisible.value && detailRun.value?.id === row.id) {
      fetchDetail(row.id, true)
    }
  } catch {
    // 错误提示由响应拦截器统一给出
  } finally {
    cancelLoading.value = false
  }
}

fetchList()
</script>

<style scoped>
.status-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.state-detail {
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--ink-3);
}
.source-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.source-name {
  color: var(--ink);
}
.source-operator {
  font-size: 11px;
  color: var(--ink-3);
}
.detail-body {
  min-height: 200px;
}
.detail-desc {
  margin-bottom: 16px;
}
.detail-section-title {
  margin: 16px 0 8px;
  font-size: 13px;
  font-weight: 600;
  color: var(--ink-2);
}
.step-name-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.step-name {
  color: var(--ink);
}
.step-id {
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--ink-3);
}
.step-detail {
  padding: 8px 16px 12px;
}
.step-detail-label {
  margin: 6px 0 4px;
  font-size: 12px;
  font-weight: 600;
  color: var(--ink-3);
}
.json-block {
  margin: 0 0 8px;
  padding: 10px 12px;
  max-height: 240px;
  overflow: auto;
  background: var(--canvas, #fafafa);
  border-radius: 8px;
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.5;
  white-space: pre-wrap;
  word-break: break-all;
}
.transition {
  font-family: var(--font-mono);
  font-size: 12px;
  color: var(--ink-2);
}
.detail-empty {
  margin: 8px 0;
  font-size: 12px;
  color: var(--ink-3);
}
.graph-legend {
  display: flex;
  align-items: center;
  gap: 14px;
  margin-top: 8px;
  font-size: 11px;
  color: var(--ink-3);
}
.legend-item {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.legend-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #94a3b8;
}
.legend-dot.is-running {
  background: #f59e0b;
}
.legend-dot.is-succeeded {
  background: #22c55e;
}
.legend-dot.is-failed {
  background: #f43f5e;
}
.legend-dot.is-cancelled {
  background: #cbd5e1;
}
.detail-footer {
  margin-top: 16px;
  display: flex;
  justify-content: flex-end;
}
</style>
