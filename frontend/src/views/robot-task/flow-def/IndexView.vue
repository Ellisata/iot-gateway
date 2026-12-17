<!--
// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors
-->

<!--
  流程定义管理（任务调度引擎）。

  维护可复用的流程编排：步骤序列 + 失败分支。保存后不会立即执行，
  点击「执行」生成一条流程执行记录；也可以被事件触发规则（动作类型 flow）拉起。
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
          <h1 class="iot-title">{{ t('flowDef.title') }}</h1>
          <span class="iot-head-sub">{{ t('flowDef.subtitle') }}</span>
        </div>
      </div>
      <div class="iot-head-aside">
        <div class="iot-stat">
          <span class="iot-stat-num">{{ total }}</span>
          <span class="iot-stat-label">{{ t('flowDef.totalUnit') }}</span>
        </div>
      </div>
    </header>

    <section class="iot-panel iot-enter" style="animation-delay: 60ms">
      <div class="iot-toolbar">
        <div class="iot-toolbar-filters">
          <el-input
            v-model="queryForm.name"
            class="iot-search"
            :placeholder="t('flowDef.searchName')"
            clearable
            @keyup.enter="handleSearch"
          >
            <template #prefix>
              <el-icon><Search /></el-icon>
            </template>
          </el-input>
          <el-select v-model="queryForm.status" style="width: 140px" clearable
            :placeholder="t('flowDef.statusFilter')" @change="handleSearch">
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
            {{ t('flowDef.add') }}
          </el-button>
        </div>
      </div>

      <el-table class="iot-table" :data="tableData" v-loading="loading" row-key="id" style="width: 100%">
        <el-table-column :label="t('flowDef.name')" min-width="190">
          <template #default="{ row }">
            <div class="iot-name-cell">
              <span class="iot-name-mark" aria-hidden="true">
                <el-icon><TopologyStar /></el-icon>
              </span>
              <span class="iot-name-text" :title="row.name">{{ row.name }}</span>
            </div>
          </template>
        </el-table-column>

        <el-table-column :label="t('flowDef.steps')" min-width="230">
          <template #default="{ row }">
            <span class="step-count">{{ row.steps?.length ?? 0 }} {{ t('flowDef.stepsUnit') }}</span>
            <span class="step-types">{{ stepsSummary(row.steps) }}</span>
          </template>
        </el-table-column>

        <el-table-column :label="t('common.description')" min-width="200"
          show-overflow-tooltip class-name="iot-col-muted">
          <template #default="{ row }">{{ row.description || '—' }}</template>
        </el-table-column>

        <el-table-column :label="t('flowDef.version')" width="90" align="center">
          <template #default="{ row }">v{{ row.version ?? 1 }}</template>
        </el-table-column>

        <el-table-column :label="t('common.status')" width="110" align="center">
          <template #default="{ row }">
            <span class="iot-pill" :class="row.status === 1 ? 'is-green' : 'is-rose'">
              <span class="iot-pill-dot" aria-hidden="true" />
              {{ row.status === 1 ? t('common.enabled') : t('common.enableDisable.off') }}
            </span>
          </template>
        </el-table-column>

        <el-table-column prop="updatedAt" :label="t('flowDef.updatedAt')" width="170"
          class-name="iot-col-time" />

        <el-table-column :label="t('common.action')" width="150" align="center" fixed="right">
          <template #default="{ row }">
            <div class="iot-row-actions">
              <el-tooltip :content="t('flowDef.execute')" placement="top">
                <el-button class="iot-row-btn" type="primary" link size="small" :icon="Play"
                  :loading="executingId === row.id" :disabled="row.status !== 1"
                  :aria-label="t('flowDef.execute')" @click="handleExecute(row)" />
              </el-tooltip>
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
              <el-icon><TopologyStar /></el-icon>
            </span>
            <p class="iot-empty-title">{{ t('flowDef.emptyTitle') }}</p>
            <p class="iot-empty-hint">{{ t('flowDef.emptyHint') }}</p>
            <el-button type="primary" :icon="Plus" @click="openCreate">
              {{ t('flowDef.add') }}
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
  </div>
</template>

<script setup>
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  IconPencil as EditPen,
  IconPlayerPlay as Play,
  IconPlus as Plus,
  IconRefresh as Refresh,
  IconSearch as Search,
  IconTopologyStar as TopologyStar,
  IconTrash as Trash,
} from '@tabler/icons-vue'
import { useI18n } from 'vue-i18n'
import {
  deleteFlowDef,
  executeFlowRun,
  pageFlowDefs,
} from '@/api/modules/flow'

const { t } = useI18n()
const router = useRouter()

const PAGE_SIZES = [10, 20, 50, 100]
const DEFAULT_PAGE_SIZE = 20

const loading = ref(false)
const tableData = ref([])
const total = ref(0)
const currentPage = ref(1)
const pageSize = ref(DEFAULT_PAGE_SIZE)
const queryForm = reactive({ name: '', status: '' })
const appliedQuery = reactive({ name: '', status: '' })

const executingId = ref('')

function stepsSummary(steps) {
  if (!steps?.length) return ''
  const counts = {}
  for (const s of steps) counts[s.type] = (counts[s.type] || 0) + 1
  return Object.entries(counts)
    .map(([type, n]) => `${t(`flowDef.stepType.${type}`)}×${n}`)
    .join(' · ')
}

let fetchSeq = 0

async function fetchList() {
  const seq = ++fetchSeq
  loading.value = true
  try {
    const res = await pageFlowDefs({
      page: currentPage.value,
      size: pageSize.value,
      name: appliedQuery.name || undefined,
      status: appliedQuery.status === '' ? undefined : appliedQuery.status,
    })
    if (seq !== fetchSeq) return
    tableData.value = res?.records ?? []
    total.value = res?.total ?? 0
  } catch {
    // 错误提示由响应拦截器统一给出；保留上一帧
  } finally {
    if (seq === fetchSeq) loading.value = false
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

// 新建 / 编辑都在独立页面进行（编排画布需要完整页面空间，见 FlowEditorView.vue）。
function openCreate() {
  router.push({ name: 'GatewayFlowDefCreate' })
}

function openEdit(row) {
  router.push({ name: 'GatewayFlowDefEdit', params: { id: row.id } })
}

async function handleExecute(row) {
  if (!row) return
  try {
    await ElMessageBox.confirm(
      t('flowDef.executeConfirm', { name: row.name }),
      t('flowDef.execute'),
      {
        type: 'warning',
        confirmButtonText: t('common.confirm'),
        cancelButtonText: t('common.cancel'),
      },
    )
  } catch {
    return
  }
  executingId.value = row.id
  try {
    await executeFlowRun(row.id)
    ElMessage.success(t('flowDef.executeSuccess'))
    router.push({ name: 'GatewayFlowRun' })
  } catch {
    // 错误提示由响应拦截器统一给出
  } finally {
    executingId.value = ''
  }
}

async function handleDelete(row) {
  if (!row) return
  try {
    await ElMessageBox.confirm(
      t('flowDef.deleteConfirm', { name: row.name }),
      t('flowDef.deleteTitle'),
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
    await deleteFlowDef(row.id)
    ElMessage.success(t('flowDef.deleteSuccess'))
    // 删除当前页最后一条时回退一页，避免停在空页。
    if (tableData.value.length === 1 && currentPage.value > 1) {
      currentPage.value -= 1
    }
    fetchList()
  } catch {
    // 错误提示由响应拦截器统一给出（如被触发规则引用）
  }
}

fetchList()
</script>

<style scoped>
.step-count {
  margin-right: 8px;
  color: var(--ink);
  font-size: 13px;
}
.step-types {
  font-size: 12px;
  color: var(--ink-3);
}
</style>
