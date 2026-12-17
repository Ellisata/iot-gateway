<!--
// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors
-->

<!--
  流程报警触发（任务调度引擎）。

  报警事件（断联 / 质量 / 超限 / 恢复）发生时按过滤条件拉起指定流程执行；
  列表展示过滤摘要、最近触发与错误，支持启停、编辑与删除。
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
          <h1 class="iot-title">{{ t('flowAlarmTrigger.title') }}</h1>
          <span class="iot-head-sub">{{ t('flowAlarmTrigger.subtitle') }}</span>
        </div>
      </div>
      <div class="iot-head-aside">
        <div class="iot-stat">
          <span class="iot-stat-num">{{ total }}</span>
          <span class="iot-stat-label">{{ t('flowAlarmTrigger.totalUnit') }}</span>
        </div>
      </div>
    </header>

    <section class="iot-panel iot-enter" style="animation-delay: 60ms">
      <div class="iot-toolbar">
        <div class="iot-toolbar-filters">
          <el-input
            v-model="queryForm.name"
            class="iot-search"
            :placeholder="t('flowAlarmTrigger.searchName')"
            clearable
            @keyup.enter="handleSearch"
          >
            <template #prefix>
              <el-icon><Search /></el-icon>
            </template>
          </el-input>
          <el-select v-model="queryForm.status" style="width: 140px" clearable
            :placeholder="t('flowAlarmTrigger.statusFilter')" @change="handleSearch">
            <el-option :label="t('common.enabled')" :value="1" />
            <el-option :label="t('common.enableDisable.off')" :value="0" />
          </el-select>
          <el-button type="primary" @click="handleSearch">{{ t('common.search') }}</el-button>
          <el-button @click="handleReset">{{ t('common.reset') }}</el-button>
        </div>
        <div class="iot-toolbar-actions">
          <el-button :icon="Refresh" :loading="loading" @click="fetchList()">
            {{ t('common.refresh') }}
          </el-button>
          <el-button type="primary" :icon="Plus" @click="openCreate">
            {{ t('flowAlarmTrigger.add') }}
          </el-button>
        </div>
      </div>

      <el-table class="iot-table" :data="tableData" v-loading="loading" row-key="id" style="width: 100%">
        <el-table-column :label="t('flowAlarmTrigger.name')" min-width="170">
          <template #default="{ row }">
            <div class="iot-name-cell">
              <span class="iot-name-mark" aria-hidden="true">
                <el-icon><Bell /></el-icon>
              </span>
              <span class="iot-name-text" :title="row.name">{{ row.name }}</span>
            </div>
          </template>
        </el-table-column>

        <el-table-column :label="t('flowAlarmTrigger.flowName')" min-width="140"
          show-overflow-tooltip>
          <template #default="{ row }">{{ row.flowName || '—' }}</template>
        </el-table-column>

        <el-table-column :label="t('flowAlarmTrigger.onStatus')" width="110" align="center">
          <template #default="{ row }">
            <span class="iot-pill is-blue">
              <span class="iot-pill-dot" aria-hidden="true" />
              {{ onStatusLabel(row.onStatus) }}
            </span>
          </template>
        </el-table-column>

        <el-table-column :label="t('flowAlarmTrigger.filters')" min-width="220"
          show-overflow-tooltip>
          <template #default="{ row }">{{ filterSummary(row) }}</template>
        </el-table-column>

        <el-table-column :label="t('common.status')" width="100" align="center">
          <template #default="{ row }">
            <span class="iot-pill" :class="row.status === 1 ? 'is-green' : 'is-rose'">
              <span class="iot-pill-dot" aria-hidden="true" />
              {{ row.status === 1 ? t('common.enabled') : t('common.enableDisable.off') }}
            </span>
          </template>
        </el-table-column>

        <el-table-column :label="t('flowAlarmTrigger.lastFiredAt')" width="160"
          class-name="iot-col-time">
          <template #default="{ row }">{{ formatMs(row.lastFiredAtMs) }}</template>
        </el-table-column>

        <el-table-column :label="t('flowAlarmTrigger.lastError')" min-width="160"
          show-overflow-tooltip class-name="iot-col-muted">
          <template #default="{ row }">
            <span :class="{ 'last-error': !!row.lastError }">{{ row.lastError || '—' }}</span>
          </template>
        </el-table-column>

        <el-table-column :label="t('common.action')" width="120" align="center" fixed="right">
          <template #default="{ row }">
            <div class="iot-row-actions">
              <el-tooltip :content="t('common.edit')" placement="top">
                <el-button class="iot-row-btn" type="primary" link size="small" :icon="EditPen"
                  :aria-label="t('common.edit')" @click="openEdit(row)" />
              </el-tooltip>
              <el-tooltip :content="t('common.delete')" placement="top">
                <el-button class="iot-row-btn" type="danger" link size="small" :icon="Trash"
                  :aria-label="t('common.delete')" @click="handleDelete(row)" />
              </el-tooltip>
            </div>
          </template>
        </el-table-column>

        <template #empty>
          <div class="iot-empty">
            <span class="iot-empty-mark" aria-hidden="true">
              <el-icon><Bell /></el-icon>
            </span>
            <p class="iot-empty-title">{{ t('flowAlarmTrigger.emptyTitle') }}</p>
            <p class="iot-empty-hint">{{ t('flowAlarmTrigger.emptyHint') }}</p>
            <el-button type="primary" :icon="Plus" @click="openCreate">
              {{ t('flowAlarmTrigger.add') }}
            </el-button>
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

    <FlowAlarmTriggerFormDialog v-model="dialogVisible" :editing="editingRow" @saved="handleSaved" />
  </div>
</template>

<script setup>
import { reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  IconBell as Bell,
  IconPencil as EditPen,
  IconPlus as Plus,
  IconRefresh as Refresh,
  IconSearch as Search,
  IconTrash as Trash,
} from '@tabler/icons-vue'
import { useI18n } from 'vue-i18n'
import {
  deleteFlowAlarmTrigger,
  pageFlowAlarmTriggers,
} from '@/api/modules/flow'
import FlowAlarmTriggerFormDialog from './FlowAlarmTriggerFormDialog.vue'

const { t } = useI18n()

const PAGE_SIZES = [10, 20, 50, 100]
const DEFAULT_PAGE_SIZE = 20

const loading = ref(false)
const tableData = ref([])
const total = ref(0)
const currentPage = ref(1)
const pageSize = ref(DEFAULT_PAGE_SIZE)
const queryForm = reactive({ name: '', status: '' })
const appliedQuery = reactive({ name: '', status: '' })

const dialogVisible = ref(false)
const editingRow = ref(null)

function pad(n) {
  return String(n).padStart(2, '0')
}

function formatMs(ms) {
  if (!ms) return '—'
  const d = new Date(ms)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

function onStatusLabel(v) {
  const key = `flowAlarmTrigger.onStatus_${v || 'active'}`
  return t(key)
}

function filterSummary(row) {
  const parts = []
  if (row.alarmTypes?.length) {
    parts.push(`${t('flowAlarmTrigger.alarmTypes')}: ${row.alarmTypes.join(', ')}`)
  }
  if (row.targetTypes?.length) {
    parts.push(`${t('flowAlarmTrigger.targetTypes')}: ${row.targetTypes.join(', ')}`)
  }
  if (row.levels?.length) {
    parts.push(`${t('flowAlarmTrigger.levels')}: ${row.levels.join(', ')}`)
  }
  return parts.length ? parts.join(' · ') : t('flowAlarmTrigger.anyFilter')
}

async function fetchList() {
  loading.value = true
  try {
    const res = await pageFlowAlarmTriggers({
      page: currentPage.value,
      size: pageSize.value,
      name: appliedQuery.name || undefined,
      status: appliedQuery.status === '' ? undefined : appliedQuery.status,
    })
    tableData.value = res?.records ?? []
    total.value = res?.total ?? 0
  } catch {
    // 错误提示由响应拦截器统一给出
  } finally {
    loading.value = false
  }
}

function handleSearch() {
  appliedQuery.name = queryForm.name.trim()
  appliedQuery.status = queryForm.status === '' || queryForm.status === null ? '' : queryForm.status
  currentPage.value = 1
  fetchList()
}

function handleReset() {
  queryForm.name = ''
  queryForm.status = ''
  appliedQuery.name = ''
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

function openCreate() {
  editingRow.value = null
  dialogVisible.value = true
}

function openEdit(row) {
  editingRow.value = row
  dialogVisible.value = true
}

function handleSaved() {
  fetchList()
}

async function handleDelete(row) {
  if (!row) return
  try {
    await ElMessageBox.confirm(
      t('flowAlarmTrigger.deleteConfirm', { name: row.name }),
      t('flowAlarmTrigger.deleteTitle'),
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
    await deleteFlowAlarmTrigger(row.id)
    ElMessage.success(t('flowAlarmTrigger.deleteSuccess'))
    fetchList()
  } catch {
    // 错误提示由响应拦截器统一给出
  }
}

fetchList()
</script>

<style scoped>
.last-error {
  color: var(--danger, #e5484d);
}
</style>
