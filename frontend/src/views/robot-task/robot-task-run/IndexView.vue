<!--
// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors
-->

<!--
  机器人任务执行记录。

  每次执行对任务定义参数做快照并跟踪生命周期：动作模式按 goalId 轮询
  driver.Actioner；点位模式下发命令点、再从状态点判定完成。页面负责跟踪、
  查看事件、补发取消与按快照重新执行。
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
          <h1 class="iot-title">{{ t('robotTaskRun.title') }}</h1>
          <span class="iot-head-sub">{{ t('robotTaskRun.subtitle') }}</span>
        </div>
      </div>
      <div class="iot-head-aside">
        <div class="iot-stat">
          <span class="iot-stat-num">{{ total }}</span>
          <span class="iot-stat-label">{{ t('robotTaskRun.totalUnit') }}</span>
        </div>
      </div>
    </header>

    <section class="iot-panel iot-enter" style="animation-delay: 60ms">
      <div class="iot-toolbar">
        <div class="iot-toolbar-filters">
          <el-input
            v-model="queryForm.taskName"
            class="iot-search"
            :placeholder="t('robotTaskRun.searchTaskName')"
            clearable
            @keyup.enter="handleSearch"
          >
            <template #prefix>
              <el-icon><Search /></el-icon>
            </template>
          </el-input>
          <el-select
            v-model="queryForm.targetDeviceId"
            class="robot-device-filter"
            filterable
            clearable
            :placeholder="t('robotTaskRun.allDevices')"
            @change="handleSearch"
          >
            <el-option
              v-for="dev in devices"
              :key="dev.id"
              :label="deviceLabel(dev)"
              :value="dev.id"
            />
          </el-select>
          <el-select
            v-model="queryForm.status"
            style="width: 150px"
            clearable
            :placeholder="t('robotTaskRun.statusFilter')"
            @change="handleSearch"
          >
            <el-option
              v-for="item in STATUS_OPTIONS"
              :key="item.value"
              :label="t(`robotTaskRun.status.${item.value}`)"
              :value="item.value"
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

      <el-table
        class="iot-table"
        :data="tableData"
        v-loading="loading"
        row-key="id"
        style="width: 100%"
      >
        <el-table-column :label="t('robotTaskRun.taskName')" min-width="170">
          <template #default="{ row }">
            <div class="iot-name-cell">
              <span class="iot-name-mark" aria-hidden="true">
                <el-icon><Robot /></el-icon>
              </span>
              <span class="iot-name-text" :title="row.taskName">{{ row.taskName }}</span>
            </div>
          </template>
        </el-table-column>

        <el-table-column :label="t('robotTaskRun.targetDevice')" min-width="170">
          <template #default="{ row }">
            <div class="device-cell">
              <span class="device-name">{{ row.targetDeviceName || '—' }}</span>
              <span v-if="row.targetDeviceCode" class="device-code">{{ row.targetDeviceCode }}</span>
            </div>
          </template>
        </el-table-column>

        <el-table-column :label="t('robotTaskRun.mode')" min-width="170">
          <template #default="{ row }">
            <template v-if="row.actionName">
              <span class="mode-tag">{{ t('robotTaskRun.modeAction') }}</span>
              <span class="mode-detail">{{ row.actionName }}</span>
            </template>
            <template v-else>
              <span class="mode-tag">{{ t('robotTaskRun.modePoint') }}</span>
              <span class="mode-detail">{{ row.items?.length ?? 0 }} {{ t('robotTaskRun.pointsUnit') }}</span>
            </template>
          </template>
        </el-table-column>

        <el-table-column :label="t('robotTaskRun.statusColumn')" width="150">
          <template #default="{ row }">
            <div class="status-cell">
              <span class="iot-pill" :class="statusClass(row.status)">
                <span class="iot-pill-dot" aria-hidden="true" />
                {{ statusLabel(row.status) }}
              </span>
              <span v-if="row.lastState" class="state-detail">{{ row.lastState }}</span>
            </div>
          </template>
        </el-table-column>

        <el-table-column :label="t('robotTaskRun.duration')" width="100" align="right">
          <template #default="{ row }">{{ durationText(row) }}</template>
        </el-table-column>

        <el-table-column prop="createdAt" :label="t('robotTaskRun.createdAt')" width="170"
          class-name="iot-col-time" />

        <el-table-column prop="message" :label="t('robotTaskRun.message')" min-width="190"
          show-overflow-tooltip class-name="iot-col-muted" />

        <el-table-column :label="t('common.action')" width="130" align="center" fixed="right">
          <template #default="{ row }">
            <div class="iot-row-actions">
              <el-tooltip :content="t('common.view')" placement="top">
                <el-button class="iot-row-btn" type="primary" link size="small" :icon="Eye"
                  :aria-label="t('common.view')" @click="openDetail(row)" />
              </el-tooltip>
              <el-tooltip v-if="canCancel(row)" :content="t('robotTaskRun.cancel')" placement="top">
                <el-button class="iot-row-btn" type="warning" link size="small" :icon="CircleX"
                  :aria-label="t('robotTaskRun.cancel')" @click="handleCancel(row)" />
              </el-tooltip>
              <el-tooltip v-if="canReExecute(row)" :content="t('robotTaskRun.reExecute')" placement="top">
                <el-button class="iot-row-btn" type="primary" link size="small" :icon="Play"
                  :aria-label="t('robotTaskRun.reExecute')" @click="handleReExecute(row)" />
              </el-tooltip>
            </div>
          </template>
        </el-table-column>

        <template #empty>
          <div class="iot-empty">
            <span class="iot-empty-mark" aria-hidden="true">
              <el-icon><Robot /></el-icon>
            </span>
            <p class="iot-empty-title">{{ t('robotTaskRun.emptyTitle') }}</p>
            <p class="iot-empty-hint">{{ t('robotTaskRun.emptyHint') }}</p>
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
      :title="t('robotTaskRun.detailTitle')"
      size="min(960px, 96vw)"
      append-to-body
      class="robot-task-detail"
      @closed="detailTask = null"
    >
      <div v-loading="detailLoading" class="detail-body">
        <template v-if="detailTask">
          <el-descriptions :column="2" border size="small" class="detail-desc">
            <el-descriptions-item :label="t('robotTaskRun.taskName')">
              {{ detailTask.taskName }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('robotTaskRun.statusColumn')">
              <span class="iot-pill" :class="statusClass(detailTask.status)">
                <span class="iot-pill-dot" aria-hidden="true" />
                {{ statusLabel(detailTask.status) }}
              </span>
              <span v-if="detailTask.lastState" class="state-detail">{{ detailTask.lastState }}</span>
            </el-descriptions-item>
            <el-descriptions-item :label="t('robotTaskRun.targetDevice')">
              {{ detailTask.targetDeviceName || '—' }}
              <span v-if="detailTask.targetDeviceCode" class="device-code">
                {{ detailTask.targetDeviceCode }}
              </span>
            </el-descriptions-item>
            <el-descriptions-item :label="t('robotTaskRun.mode')">
              {{ detailTask.actionName ? t('robotTaskRun.modeAction') : t('robotTaskRun.modePoint') }}
            </el-descriptions-item>
            <el-descriptions-item v-if="detailTask.actionName" :label="t('robotTaskDef.form.actionName')">
              <span class="mono">{{ detailTask.actionName }}</span>
            </el-descriptions-item>
            <el-descriptions-item v-if="detailTask.goalId" :label="t('robotTaskRun.goalId')">
              <span class="mono break-all">{{ detailTask.goalId }}</span>
            </el-descriptions-item>
            <el-descriptions-item :label="t('robotTaskRun.timeout')">
              {{ detailTask.timeoutMs }} ms
            </el-descriptions-item>
            <el-descriptions-item :label="t('robotTaskRun.operator')">
              {{ detailTask.operator || '—' }}
              <span v-if="detailTask.source" class="state-detail">{{ detailTask.source }}</span>
            </el-descriptions-item>
            <el-descriptions-item :label="t('robotTaskRun.createdAt')">
              {{ detailTask.createdAt || '—' }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('robotTaskRun.startedAt')">
              {{ formatMS(detailTask.startedAtMs) }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('robotTaskRun.finishedAt')">
              {{ formatMS(detailTask.finishedAtMs) }}
            </el-descriptions-item>
            <el-descriptions-item :label="t('robotTaskRun.message')">
              {{ detailTask.message || '—' }}
            </el-descriptions-item>
          </el-descriptions>

          <template v-if="!detailTask.actionName">
            <h3 class="detail-section-title">{{ t('robotTaskRun.items') }}</h3>
            <el-table :data="detailTask.items || []" size="small" class="detail-table">
              <el-table-column prop="deviceAddressId" :label="t('robotTaskRun.addressId')" min-width="220"
                class-name="mono" />
              <el-table-column prop="value" :label="t('robotTaskRun.value')" min-width="140"
                class-name="mono" />
              <template #empty>
                <span class="detail-empty">{{ t('robotTaskRun.noItems') }}</span>
              </template>
            </el-table>
          </template>

          <div class="json-grid">
            <div>
              <h3 class="detail-section-title">{{ t('robotTaskRun.goalJson') }}</h3>
              <pre v-if="detailTask.goalJson" class="json-block">{{ prettyJson(detailTask.goalJson) }}</pre>
              <p v-else class="detail-empty">{{ t('robotTaskRun.noJson') }}</p>
            </div>
            <div>
              <h3 class="detail-section-title">{{ t('robotTaskRun.feedbackJson') }}</h3>
              <pre v-if="detailTask.lastFeedbackJson" class="json-block">{{
                prettyJson(detailTask.lastFeedbackJson)
              }}</pre>
              <p v-else class="detail-empty">{{ t('robotTaskRun.noJson') }}</p>
            </div>
            <div>
              <h3 class="detail-section-title">{{ t('robotTaskRun.resultJson') }}</h3>
              <pre v-if="detailTask.resultJson" class="json-block">{{
                prettyJson(detailTask.resultJson)
              }}</pre>
              <p v-else class="detail-empty">{{ t('robotTaskRun.noJson') }}</p>
            </div>
          </div>

          <h3 class="detail-section-title">{{ t('robotTaskRun.events') }}</h3>
          <el-table :data="detailEvents" size="small" class="detail-table">
            <el-table-column prop="createdAt" :label="t('robotTaskRun.eventTime')" width="170" />
            <el-table-column :label="t('robotTaskRun.eventTransition')" width="190">
              <template #default="{ row }">
                <span class="mono">{{ row.fromStatus || '—' }} → {{ row.toStatus || '—' }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="stateValue" :label="t('robotTaskRun.eventState')" width="120"
              class-name="mono" />
            <el-table-column prop="message" :label="t('robotTaskRun.eventMessage')" min-width="220"
              show-overflow-tooltip />
            <template #empty>
              <span class="detail-empty">{{ t('robotTaskRun.noEvents') }}</span>
            </template>
          </el-table>
        </template>
      </div>

      <template #footer>
        <el-button @click="detailVisible = false">{{ t('common.close') }}</el-button>
        <el-button
          v-if="canCancel(detailTask)"
          type="warning"
          plain
          :icon="CircleX"
          :loading="cancelLoading"
          @click="handleCancel(detailTask)"
        >
          {{ t('robotTaskRun.cancel') }}
        </el-button>
      </template>
    </el-drawer>
  </div>
</template>

<script setup>
import { onBeforeUnmount, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  IconCircleX as CircleX,
  IconEye as Eye,
  IconPlayerPlay as Play,
  IconRefresh as Refresh,
  IconRobot as Robot,
  IconSearch as Search,
} from '@tabler/icons-vue'
import { useI18n } from 'vue-i18n'
import { getDeviceObjectList } from '@/api/modules/deviceObject'
import {
  cancelRobotTaskRun,
  getRobotTaskRun,
  getRobotTaskRunEvents,
  pageRobotTaskRuns,
  reExecuteRobotTaskRun,
} from '@/api/modules/robotTask'

const { t } = useI18n()

const PAGE_SIZES = [10, 20, 50, 100]
const DEFAULT_PAGE_SIZE = 20
const STATUS_OPTIONS = [
  { value: 'PENDING' },
  { value: 'RUNNING' },
  { value: 'SUCCEEDED' },
  { value: 'FAILED' },
  { value: 'TIMEOUT' },
  { value: 'CANCELLED' },
]
const STATUS_CLASS = {
  PENDING: 'is-blue',
  RUNNING: 'is-amber',
  SUCCEEDED: 'is-green',
  FAILED: 'is-rose',
  TIMEOUT: 'is-amber',
  CANCELLED: 'is-gray',
}
const ACTIVE_STATUSES = new Set(['PENDING', 'RUNNING'])
// 已结束但可以再来一次的状态：失败 / 超时 / 已取消。成功任务不提供，避免误重放。
const REDISPATCHABLE_STATUSES = new Set(['FAILED', 'TIMEOUT', 'CANCELLED'])

const loading = ref(false)
const tableData = ref([])
const total = ref(0)
const currentPage = ref(1)
const pageSize = ref(DEFAULT_PAGE_SIZE)
const queryForm = reactive({ taskName: '', targetDeviceId: '', status: '' })
const appliedQuery = reactive({ taskName: '', targetDeviceId: '', status: '' })

const devices = ref([])

const detailVisible = ref(false)
const detailLoading = ref(false)
const detailTask = ref(null)
const detailEvents = ref([])
const cancelLoading = ref(false)

let refreshTimer = null

function deviceLabel(dev) {
  if (!dev) return ''
  return dev.code ? `${dev.name} (${dev.code})` : dev.name
}

function statusLabel(status) {
  return t(`robotTaskRun.status.${status || 'UNKNOWN'}`)
}

function statusClass(status) {
  return STATUS_CLASS[status] || 'is-gray'
}

function isActive(row) {
  return row && ACTIVE_STATUSES.has(row.status)
}

function canCancel(row) {
  if (!row) return false
  if (ACTIVE_STATUSES.has(row.status)) return true
  return row.status === 'TIMEOUT' && !!row.actionName && !!row.goalId
}

function canReExecute(row) {
  return !!row && REDISPATCHABLE_STATUSES.has(row.status)
}

function formatMS(ms) {
  if (!ms) return '—'
  const d = new Date(ms)
  return Number.isNaN(d.getTime()) ? '—' : d.toLocaleString()
}

function durationText(row) {
  if (!row?.startedAtMs) return '—'
  const end = row.finishedAtMs || Date.now()
  const seconds = Math.max(0, Math.round((end - row.startedAtMs) / 1000))
  if (seconds < 60) return `${seconds}s`
  const minutes = Math.floor(seconds / 60)
  const rest = seconds % 60
  return `${minutes}m ${rest}s`
}

function prettyJson(raw) {
  if (!raw) return ''
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}

async function loadDevices() {
  try {
    const res = await getDeviceObjectList({ page: 1, size: 100 })
    devices.value = (res?.records ?? []).filter((d) => d.status === 1)
  } catch {
    // 错误提示由响应拦截器统一给出；筛选下拉为空不影响列表
  }
}

function ensureRefreshTimer() {
  const need = tableData.value.some(isActive) || (detailVisible.value && isActive(detailTask.value))
  if (need && !refreshTimer) {
    refreshTimer = setInterval(() => {
      fetchList(true)
      if (detailVisible.value && isActive(detailTask.value)) {
        fetchDetail(detailTask.value.id, true)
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
    const res = await pageRobotTaskRuns({
      page: currentPage.value,
      size: pageSize.value,
      status: appliedQuery.status || undefined,
      taskName: appliedQuery.taskName || undefined,
      targetDeviceId: appliedQuery.targetDeviceId || undefined,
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
  appliedQuery.taskName = queryForm.taskName.trim()
  appliedQuery.targetDeviceId = queryForm.targetDeviceId || ''
  appliedQuery.status = queryForm.status || ''
  currentPage.value = 1
  fetchList()
}

function handleReset() {
  queryForm.taskName = ''
  queryForm.targetDeviceId = ''
  queryForm.status = ''
  appliedQuery.taskName = ''
  appliedQuery.targetDeviceId = ''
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

// 重新执行：按执行记录里的参数快照重放（定义后续编辑/删除也能重放），
// 不打开表单；服务端会按当前设备/点位/协议配置重新校验。
async function handleReExecute(row) {
  if (!row) return
  try {
    await ElMessageBox.confirm(
      t('robotTaskRun.reExecuteConfirm', {
        task: row.taskName,
        device: row.targetDeviceName || row.targetDeviceCode || row.targetDeviceId,
      }),
      t('robotTaskRun.reExecute'),
      {
        type: 'warning',
        confirmButtonText: t('common.confirm'),
        cancelButtonText: t('common.cancel'),
      },
    )
  } catch {
    return
  }

  try {
    const run = await reExecuteRobotTaskRun(row.id)
    ElMessage.success(t('robotTaskRun.reExecuteSuccess'))
    fetchList(true)
    if (detailVisible.value && run?.id) {
      detailTask.value = run
      fetchDetail(run.id, true)
    }
  } catch {
    // 错误提示由响应拦截器统一给出
  }
}

async function fetchDetail(id, silent = false) {
  if (!silent) detailLoading.value = true
  try {
    const [task, events] = await Promise.all([
      getRobotTaskRun(id),
      getRobotTaskRunEvents(id, 200).catch(() => []),
    ])
    detailTask.value = task
    detailEvents.value = Array.isArray(events) ? events : []
  } catch {
    // 错误提示由响应拦截器统一给出
  } finally {
    if (!silent) detailLoading.value = false
    ensureRefreshTimer()
  }
}

function openDetail(row) {
  detailVisible.value = true
  detailTask.value = row
  detailEvents.value = []
  fetchDetail(row.id)
}

async function handleCancel(row) {
  if (!row) return
  try {
    await ElMessageBox.confirm(
      t('robotTaskRun.cancelConfirm', {
        task: row.taskName,
        device: row.targetDeviceName || row.targetDeviceCode || row.targetDeviceId,
      }),
      t('robotTaskRun.cancelTitle'),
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
    await cancelRobotTaskRun(row.id)
    ElMessage.success(t('robotTaskRun.cancelRequested'))
    fetchList(true)
    if (detailVisible.value && detailTask.value?.id === row.id) {
      fetchDetail(row.id, true)
    }
  } catch {
    // 错误提示由响应拦截器统一给出
  } finally {
    cancelLoading.value = false
  }
}

loadDevices()
fetchList()
</script>

<style scoped>
.robot-device-filter {
  width: 220px;
}
.device-cell,
.status-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.device-name {
  color: var(--ink);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.device-code,
.state-detail {
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--ink-3);
}
.mode-tag {
  display: inline-block;
  margin-right: 6px;
  padding: 1px 6px;
  font-size: 11px;
  color: var(--ink-2);
  background: var(--canvas);
  border-radius: 5px;
}
.mode-detail {
  font-family: var(--font-mono);
  font-size: 12px;
  color: var(--ink-3);
}
.detail-body {
  min-height: 200px;
}
.detail-desc {
  margin-bottom: 18px;
}
.detail-section-title {
  margin: 18px 0 8px;
  font-size: 13px;
  font-weight: 600;
  color: var(--ink-2);
}
.detail-table {
  width: 100%;
}
.detail-empty {
  font-size: 12px;
  color: var(--ink-3);
}
.json-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}
@media (max-width: 900px) {
  .json-grid {
    grid-template-columns: 1fr;
  }
}
.json-block {
  margin: 0;
  padding: 10px 12px;
  max-height: 260px;
  overflow: auto;
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.55;
  color: var(--ink-2);
  background: var(--canvas);
  border: 1px solid var(--line);
  border-radius: 8px;
  white-space: pre-wrap;
  word-break: break-word;
}
.mono {
  font-family: var(--font-mono);
  font-size: 12px;
}
.break-all {
  word-break: break-all;
}
</style>
