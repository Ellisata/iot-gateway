<!--
// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors
-->

<!--
  机器人任务管理（任务定义）。

  维护可复用的任务定义：动作模式按 goalId 跟踪，点位模式按状态点判定。
  保存后不会立即下发，点击「执行」生成一条执行记录。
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
          <h1 class="iot-title">{{ t('robotTaskDef.title') }}</h1>
          <span class="iot-head-sub">{{ t('robotTaskDef.subtitle') }}</span>
        </div>
      </div>
      <div class="iot-head-aside">
        <div class="iot-stat">
          <span class="iot-stat-num">{{ total }}</span>
          <span class="iot-stat-label">{{ t('robotTaskDef.totalUnit') }}</span>
        </div>
      </div>
    </header>

    <section class="iot-panel iot-enter" style="animation-delay: 60ms">
      <div class="iot-toolbar">
        <div class="iot-toolbar-filters">
          <el-input
            v-model="queryForm.taskName"
            class="iot-search"
            :placeholder="t('robotTaskDef.searchTaskName')"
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
            :placeholder="t('robotTaskDef.allDevices')"
            @change="handleSearch"
          >
            <el-option
              v-for="dev in devices"
              :key="dev.id"
              :label="deviceLabel(dev)"
              :value="dev.id"
            />
          </el-select>
          <el-button type="primary" @click="handleSearch">{{ t('common.search') }}</el-button>
          <el-button @click="handleReset">{{ t('common.reset') }}</el-button>
        </div>
        <div class="iot-toolbar-actions">
          <el-button :icon="Refresh" :loading="loading" @click="fetchList()">
            {{ t('common.refresh') }}
          </el-button>
          <el-button type="primary" :icon="Plus" @click="openCreate">
            {{ t('robotTaskDef.add') }}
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
        <el-table-column :label="t('robotTaskDef.taskName')" min-width="190">
          <template #default="{ row }">
            <div class="iot-name-cell">
              <span class="iot-name-mark" aria-hidden="true">
                <el-icon><Robot /></el-icon>
              </span>
              <span class="iot-name-text" :title="row.taskName">{{ row.taskName }}</span>
            </div>
          </template>
        </el-table-column>

        <el-table-column :label="t('robotTaskDef.targetDevice')" min-width="170">
          <template #default="{ row }">
            <div class="device-cell">
              <span class="device-name">{{ row.targetDeviceName || '—' }}</span>
              <span v-if="row.targetDeviceCode" class="device-code">{{ row.targetDeviceCode }}</span>
            </div>
          </template>
        </el-table-column>

        <el-table-column :label="t('robotTaskDef.mode')" min-width="170">
          <template #default="{ row }">
            <template v-if="row.actionName">
              <span class="mode-tag">{{ t('robotTaskDef.modeAction') }}</span>
              <span class="mode-detail">{{ row.actionName }}</span>
            </template>
            <template v-else>
              <span class="mode-tag">{{ t('robotTaskDef.modePoint') }}</span>
              <span class="mode-detail">{{ row.items?.length ?? 0 }} {{ t('robotTaskDef.pointsUnit') }}</span>
            </template>
          </template>
        </el-table-column>

        <el-table-column :label="t('robotTaskDef.timeout')" width="110" align="right">
          <template #default="{ row }">{{ row.timeoutMs }} ms</template>
        </el-table-column>

        <el-table-column prop="updatedAt" :label="t('robotTaskDef.updatedAt')" width="170"
          class-name="iot-col-time" />

        <el-table-column :label="t('common.action')" width="150" align="center" fixed="right">
          <template #default="{ row }">
            <div class="iot-row-actions">
              <el-tooltip :content="t('robotTaskDef.execute')" placement="top">
                <el-button
                  class="iot-row-btn"
                  type="primary"
                  link
                  size="small"
                  :icon="Play"
                  :loading="executingId === row.id"
                  :aria-label="t('robotTaskDef.execute')"
                  @click="handleExecute(row)"
                />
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
              <el-icon><Robot /></el-icon>
            </span>
            <p class="iot-empty-title">{{ t('robotTaskDef.emptyTitle') }}</p>
            <p class="iot-empty-hint">{{ t('robotTaskDef.emptyHint') }}</p>
            <el-button type="primary" :icon="Plus" @click="openCreate">
              {{ t('robotTaskDef.add') }}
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

    <RobotTaskFormDialog
      v-model="dialogVisible"
      :editing="editingDef"
      @saved="handleSaved"
    />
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
  IconRobot as Robot,
  IconSearch as Search,
  IconTrash as Trash,
} from '@tabler/icons-vue'
import { useI18n } from 'vue-i18n'
import { getDeviceObjectList } from '@/api/modules/deviceObject'
import {
  deleteRobotTaskDef,
  executeRobotTaskRun,
  pageRobotTaskDefs,
} from '@/api/modules/robotTask'
import RobotTaskFormDialog from './RobotTaskFormDialog.vue'

const { t } = useI18n()
const router = useRouter()

const PAGE_SIZES = [10, 20, 50, 100]
const DEFAULT_PAGE_SIZE = 20

const loading = ref(false)
const tableData = ref([])
const total = ref(0)
const currentPage = ref(1)
const pageSize = ref(DEFAULT_PAGE_SIZE)
const queryForm = reactive({ taskName: '', targetDeviceId: '' })
const appliedQuery = reactive({ taskName: '', targetDeviceId: '' })

const devices = ref([])
const dialogVisible = ref(false)
const editingDef = ref(null)
const executingId = ref('')

function deviceLabel(dev) {
  if (!dev) return ''
  return dev.code ? `${dev.name} (${dev.code})` : dev.name
}

async function loadDevices() {
  try {
    const res = await getDeviceObjectList({ page: 1, size: 100 })
    devices.value = (res?.records ?? []).filter((d) => d.status === 1)
  } catch {
    // 错误提示由响应拦截器统一给出；筛选下拉为空不影响列表
  }
}

async function fetchList() {
  loading.value = true
  try {
    const res = await pageRobotTaskDefs({
      page: currentPage.value,
      size: pageSize.value,
      taskName: appliedQuery.taskName || undefined,
      targetDeviceId: appliedQuery.targetDeviceId || undefined,
    })
    tableData.value = res?.records ?? []
    total.value = res?.total ?? 0
  } catch {
    // 错误提示由响应拦截器统一给出；保留上一帧
  } finally {
    loading.value = false
  }
}

function handleSearch() {
  appliedQuery.taskName = queryForm.taskName.trim()
  appliedQuery.targetDeviceId = queryForm.targetDeviceId || ''
  currentPage.value = 1
  fetchList()
}

function handleReset() {
  queryForm.taskName = ''
  queryForm.targetDeviceId = ''
  appliedQuery.taskName = ''
  appliedQuery.targetDeviceId = ''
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
  editingDef.value = null
  dialogVisible.value = true
}

function openEdit(row) {
  editingDef.value = row
  dialogVisible.value = true
}

function handleSaved() {
  fetchList()
}

async function handleExecute(row) {
  if (!row) return
  try {
    await ElMessageBox.confirm(
      t('robotTaskDef.executeConfirm', {
        task: row.taskName,
        device: row.targetDeviceName || row.targetDeviceCode || row.targetDeviceId,
      }),
      t('robotTaskDef.execute'),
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
    await executeRobotTaskRun(row.id)
    ElMessage.success(t('robotTaskDef.executeSuccess'))
    router.push({ name: 'GatewayRobotTaskRun' })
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
      t('robotTaskDef.deleteConfirm', { task: row.taskName }),
      t('robotTaskDef.deleteTitle'),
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
    await deleteRobotTaskDef(row.id)
    ElMessage.success(t('robotTaskDef.deleteSuccess'))
    fetchList()
  } catch {
    // 错误提示由响应拦截器统一给出
  }
}

loadDevices()
fetchList()
</script>

<style scoped>
.robot-device-filter {
  width: 220px;
}
.device-cell {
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
.device-code {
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
</style>
