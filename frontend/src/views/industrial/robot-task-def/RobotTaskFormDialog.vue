<!--
// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors
-->

<!--
  新建 / 编辑机器人任务定义。

  两种模式对应后端 RobotTaskDefDTO 的两条分支：
  - 动作模式：提交 driver.Actioner 的 goal，不需要点位；
  - 点位模式：下发命令点位，再从状态点位判定完成。

  设备与点位都来自既有设备页，不在这里创建。
-->
<template>
  <el-dialog
    v-model="visible"
    :title="t(isEdit ? 'robotTaskDef.editTitle' : 'robotTaskDef.addTitle')"
    width="min(820px, 94vw)"
    append-to-body
    :close-on-click-modal="false"
    destroy-on-close
    class="iot-dialog robot-task-dialog"
    @closed="handleClosed"
  >
    <!-- 页头：eyebrow → 标题 → 一句说明，先交代"这一步在做什么" -->
    <template #header>
      <div class="rt-dialog-head">
        <p class="rt-dialog-eyebrow">
          <span class="rt-dialog-eyebrow-dot" aria-hidden="true" />
          {{ t('robotTaskDef.form.eyebrow') }}
        </p>
        <h2 class="rt-dialog-title">{{ t(isEdit ? 'robotTaskDef.editTitle' : 'robotTaskDef.addTitle') }}</h2>
        <p class="rt-dialog-sub">{{ t('robotTaskDef.form.lead') }}</p>
      </div>
    </template>

    <el-form label-position="top" class="rt-form">
      <!-- 执行模式：两张可点选的卡片，图标 + 名称 + 一句模式说明 -->
      <section class="rt-card">
        <header class="rt-card-head">
          <span class="rt-card-icon" aria-hidden="true">
            <el-icon><Robot /></el-icon>
          </span>
          <div class="rt-card-copy">
            <h3 class="rt-card-title">{{ t('robotTaskDef.form.sectionMode') }}</h3>
            <p class="rt-card-desc">{{ t('robotTaskDef.form.sectionModeDesc') }}</p>
          </div>
        </header>
        <div class="rt-card-body">
          <div class="mode-switch" role="radiogroup" :aria-label="t('robotTaskDef.form.mode')">
            <button
              v-for="opt in MODE_OPTIONS"
              :key="opt.value"
              type="button"
              role="radio"
              :aria-checked="form.mode === opt.value"
              class="mode-tile"
              :class="{ 'is-active': form.mode === opt.value }"
              @click="form.mode = opt.value"
            >
              <span class="mode-tile-icon" aria-hidden="true">
                <el-icon><component :is="opt.icon" /></el-icon>
              </span>
              <span class="mode-tile-copy">
                <span class="mode-tile-title">
                  {{ t(opt.labelKey) }}
                  <el-icon class="mode-tile-check" aria-hidden="true"><Check /></el-icon>
                </span>
                <span class="mode-tile-desc">{{ t(opt.descKey) }}</span>
              </span>
            </button>
          </div>
        </div>
      </section>

      <!-- 基础信息：所有模式共用 -->
      <section class="rt-card">
        <header class="rt-card-head">
          <span class="rt-card-icon" aria-hidden="true">
            <el-icon><InfoCircle /></el-icon>
          </span>
          <div class="rt-card-copy">
            <h3 class="rt-card-title">{{ t('robotTaskDef.form.sectionBasic') }}</h3>
            <p class="rt-card-desc">{{ t('robotTaskDef.form.sectionBasicDesc') }}</p>
          </div>
        </header>
        <div class="rt-card-body">
          <div class="rt-grid">
            <el-form-item :label="t('robotTaskDef.form.taskName')" required>
              <el-input
                v-model="form.taskName"
                maxlength="64"
                :placeholder="t('robotTaskDef.form.taskNamePlaceholder')"
              />
            </el-form-item>
            <el-form-item :label="t('robotTaskDef.form.timeout')" required>
              <el-input-number
                v-model="form.timeoutMs"
                :min="1000"
                :max="86400000"
                :step="1000"
                controls-position="right"
                style="width: 100%"
              />
              <p class="rt-hint">{{ t('robotTaskDef.form.timeoutHint') }}</p>
            </el-form-item>
            <el-form-item :label="t('robotTaskDef.form.targetDevice')" required>
              <el-select
                v-model="form.targetDeviceId"
                filterable
                remote
                remote-show-suffix
                :remote-method="searchTargetDevices"
                :loading="targetDeviceLoading"
                :placeholder="t('robotTaskDef.form.targetDevicePlaceholder')"
                style="width: 100%"
                @change="handleTargetChange"
              >
                <el-option
                  v-for="dev in targetDeviceOptions"
                  :key="dev.id"
                  :label="deviceLabel(dev)"
                  :value="dev.id"
                >
                  <span class="rt-device-opt">
                    <span class="rt-device-name">{{ dev.name }}</span>
                    <span v-if="dev.code" class="rt-device-code">{{ dev.code }}</span>
                  </span>
                </el-option>
              </el-select>
            </el-form-item>
            <el-form-item>
              <template #label>
                <span class="rt-label">
                  {{ t('robotTaskDef.form.sourceDevice') }}
                  <span class="rt-label-opt">{{ t('robotTaskDef.form.optional') }}</span>
                </span>
              </template>
              <el-select
                v-model="form.sourceDeviceId"
                filterable
                remote
                remote-show-suffix
                clearable
                :remote-method="searchSourceDevices"
                :loading="sourceDeviceLoading"
                :placeholder="t('robotTaskDef.form.sourceDevicePlaceholder')"
                style="width: 100%"
              >
                <el-option
                  v-for="dev in sourceDeviceOptions"
                  :key="dev.id"
                  :label="deviceLabel(dev)"
                  :value="dev.id"
                >
                  <span class="rt-device-opt">
                    <span class="rt-device-name">{{ dev.name }}</span>
                    <span v-if="dev.code" class="rt-device-code">{{ dev.code }}</span>
                  </span>
                </el-option>
              </el-select>
            </el-form-item>
          </div>
        </div>
      </section>

      <!-- 动作模式 -->
      <section v-if="form.mode === 'action'" class="rt-card">
        <header class="rt-card-head">
          <span class="rt-card-icon" aria-hidden="true">
            <el-icon><Bolt /></el-icon>
          </span>
          <div class="rt-card-copy">
            <h3 class="rt-card-title">{{ t('robotTaskDef.form.sectionAction') }}</h3>
            <p class="rt-card-desc">{{ t('robotTaskDef.form.sectionActionDesc') }}</p>
          </div>
        </header>
        <div class="rt-card-body">
          <div class="rt-stack">
            <el-form-item :label="t('robotTaskDef.form.actionName')" required>
              <el-input
                v-model="form.actionName"
                maxlength="128"
                :placeholder="t('robotTaskDef.form.actionNamePlaceholder')"
              />
              <p class="rt-hint">{{ t('robotTaskDef.form.actionNameHint') }}</p>
            </el-form-item>
            <el-form-item>
              <template #label>
                <span class="rt-label">
                  {{ t('robotTaskDef.form.goal') }}
                  <span class="rt-label-opt">{{ t('robotTaskDef.form.optional') }}</span>
                </span>
              </template>
              <el-input
                v-model="form.goal"
                type="textarea"
                :rows="6"
                :placeholder="GOAL_PLACEHOLDER"
                class="rt-json"
              />
              <p class="rt-hint">{{ t('robotTaskDef.form.goalHint') }}</p>
            </el-form-item>
          </div>
        </div>
      </section>

      <!-- 点位模式 -->
      <section v-else class="rt-card">
        <header class="rt-card-head">
          <span class="rt-card-icon" aria-hidden="true">
            <el-icon><PlugConnected /></el-icon>
          </span>
          <div class="rt-card-copy">
            <h3 class="rt-card-title">{{ t('robotTaskDef.form.sectionPoint') }}</h3>
            <p class="rt-card-desc">{{ t('robotTaskDef.form.sectionPointDesc') }}</p>
          </div>
        </header>
        <div class="rt-card-body">
          <div class="rt-grid">
            <el-form-item :label="t('robotTaskDef.form.statusAddress')" required>
              <el-select
                v-model="form.statusAddressId"
                filterable
                allow-create
                default-first-option
                :placeholder="t('robotTaskDef.form.statusAddressPlaceholder')"
                :loading="loadingAddresses"
                style="width: 100%"
              >
                <el-option
                  v-for="addr in readableAddresses"
                  :key="addr.id"
                  :label="addressLabel(addr)"
                  :value="addr.id"
                />
              </el-select>
              <p class="rt-hint">{{ t('robotTaskDef.form.statusAddressHint') }}</p>
            </el-form-item>
            <el-form-item>
              <template #label>
                <span class="rt-label">
                  {{ t('robotTaskDef.form.cancelAddress') }}
                  <span class="rt-label-opt">{{ t('robotTaskDef.form.optional') }}</span>
                </span>
              </template>
              <el-select
                v-model="form.cancelAddressId"
                filterable
                allow-create
                default-first-option
                clearable
                :placeholder="t('robotTaskDef.form.cancelAddressPlaceholder')"
                :loading="loadingAddresses"
                style="width: 100%"
              >
                <el-option
                  v-for="addr in writableAddresses"
                  :key="addr.id"
                  :label="addressLabel(addr)"
                  :value="addr.id"
                />
              </el-select>
              <p class="rt-hint">{{ t('robotTaskDef.form.cancelAddressHint') }}</p>
            </el-form-item>
          </div>

          <el-form-item :label="t('robotTaskDef.form.items')" required class="rt-items-field">
            <div class="rt-items">
              <div v-for="(item, idx) in form.items" :key="idx" class="rt-item-row">
                <span class="rt-item-index" aria-hidden="true">{{ idx + 1 }}</span>
                <el-select
                  v-model="item.deviceAddressId"
                  filterable
                  allow-create
                  default-first-option
                  :placeholder="t('robotTaskDef.form.itemAddressPlaceholder')"
                  :loading="loadingAddresses"
                  class="rt-item-address"
                >
                  <el-option
                    v-for="addr in writableAddresses"
                    :key="addr.id"
                    :label="addressLabel(addr)"
                    :value="addr.id"
                  />
                </el-select>
                <el-input
                  v-model="item.value"
                  class="rt-item-value"
                  :placeholder="t('robotTaskDef.form.itemValuePlaceholder')"
                />
                <el-button
                  class="rt-item-remove"
                  type="danger"
                  text
                  :icon="Trash"
                  :disabled="form.items.length === 1"
                  :aria-label="t('robotTaskDef.form.removeItem')"
                  @click="removeItem(idx)"
                />
              </div>
              <button type="button" class="rt-item-add" @click="addItem">
                <el-icon aria-hidden="true"><Plus /></el-icon>
                {{ t('robotTaskDef.form.addItem') }}
              </button>
              <p class="rt-hint">{{ t('robotTaskDef.form.itemsHint') }}</p>
            </div>
          </el-form-item>
        </div>
      </section>
    </el-form>

    <template #footer>
      <div class="rt-dialog-footer">
        <p class="rt-footer-hint">{{ t('robotTaskDef.form.footerHint') }}</p>
        <div class="rt-footer-actions">
          <el-button @click="visible = false">{{ t('common.cancel') }}</el-button>
          <el-button type="primary" :loading="submitting" @click="submit">
            {{ t('robotTaskDef.form.submit') }}
          </el-button>
        </div>
      </div>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import {
  IconBolt as Bolt,
  IconCheck as Check,
  IconInfoCircle as InfoCircle,
  IconPlugConnected as PlugConnected,
  IconPlus as Plus,
  IconRobot as Robot,
  IconTrash as Trash,
} from '@tabler/icons-vue'
import { useI18n } from 'vue-i18n'
import { getDeviceObjectById, getDeviceObjectList } from '@/api/modules/deviceObject'
import { getDeviceAddressList } from '@/api/modules/deviceAddress'
import { createRobotTaskDef, updateRobotTaskDef } from '@/api/modules/robotTask'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  // 编辑来源：传入任务定义对象即为编辑模式，null 为新建。
  editing: { type: Object, default: null },
})
const emit = defineEmits(['update:modelValue', 'saved'])

const { t } = useI18n()

// JSON 里的花括号不能写进 vue-i18n 消息（会被当成占位符语法），
// 而这段占位符与语言无关，直接用常量。
const GOAL_PLACEHOLDER = '{\n  "target": {"x": 1.2, "y": 0.3}\n}'

const MODE_OPTIONS = [
  {
    value: 'action',
    icon: Bolt,
    labelKey: 'robotTaskDef.form.actionMode',
    descKey: 'robotTaskDef.form.actionHint',
  },
  {
    value: 'point',
    icon: PlugConnected,
    labelKey: 'robotTaskDef.form.pointMode',
    descKey: 'robotTaskDef.form.pointHint',
  },
]

const visible = computed({
  get: () => props.modelValue,
  set: (value) => emit('update:modelValue', value),
})

const isEdit = computed(() => !!props.editing?.id)

const targetDeviceOptions = ref([])
const sourceDeviceOptions = ref([])
const targetDeviceLoading = ref(false)
const sourceDeviceLoading = ref(false)
// 见过的设备按 id 缓存：已选项即使不在当前搜索结果里，也要留在选项里才能回显名称。
const deviceCache = reactive({})
let targetSearchSeq = 0
let sourceSearchSeq = 0
let targetSearchTimer = null
let sourceSearchTimer = null
const addressCache = reactive({})
// 每个设备最近一次点位列表请求的序号：慢响应回来时不能覆盖更新的列表，
// 也不能把 loading 提前清掉。
const addressReqSeq = reactive({})
const loadingAddresses = ref(false)
const submitting = ref(false)

function emptyItem() {
  return { deviceAddressId: '', value: '' }
}

const form = reactive({
  mode: 'action',
  taskName: '',
  targetDeviceId: '',
  sourceDeviceId: '',
  actionName: '',
  goal: '',
  statusAddressId: '',
  cancelAddressId: '',
  timeoutMs: 60000,
  items: [emptyItem()],
})

const addresses = computed(() => addressCache[form.targetDeviceId] || [])
const readableAddresses = computed(() =>
  addresses.value.filter((a) => a.status === 1 && /R/i.test(a.rwPermission || '')),
)
const writableAddresses = computed(() =>
  addresses.value.filter((a) => a.status === 1 && /W/i.test(a.rwPermission || '')),
)

function deviceLabel(dev) {
  if (!dev) return ''
  return dev.code ? `${dev.name} (${dev.code})` : dev.name
}

function addressLabel(addr) {
  if (!addr) return ''
  return addr.label ? `${addr.label} (${addr.name})` : addr.name
}

// 设备下拉走后端远程搜索：name 参数按设备名称 / 编码 / 扫描身份模糊匹配。
function buildDeviceOptions(records, selectedId) {
  const list = (records ?? []).filter((d) => d.status === 1)
  for (const d of list) deviceCache[d.id] = d
  if (selectedId && !list.some((d) => d.id === selectedId) && deviceCache[selectedId]) {
    return [deviceCache[selectedId], ...list]
  }
  return list
}

async function ensureSelectedDevice(deviceId) {
  if (!deviceId || deviceCache[deviceId]) return
  try {
    const dev = await getDeviceObjectById(deviceId)
    if (dev?.id) deviceCache[dev.id] = dev
  } catch {
    // 回填设备不存在或已删除时保持原样，提交时由服务层校验
  }
}

async function fetchTargetDevices(keyword) {
  const seq = ++targetSearchSeq
  targetDeviceLoading.value = true
  try {
    const res = await getDeviceObjectList({
      page: 1,
      size: 100,
      name: (keyword || '').trim() || undefined,
    })
    if (seq !== targetSearchSeq) return
    targetDeviceOptions.value = buildDeviceOptions(res?.records, form.targetDeviceId)
  } catch {
    // 错误提示由响应拦截器统一给出
  } finally {
    if (seq === targetSearchSeq) targetDeviceLoading.value = false
  }
}

async function fetchSourceDevices(keyword) {
  const seq = ++sourceSearchSeq
  sourceDeviceLoading.value = true
  try {
    const res = await getDeviceObjectList({
      page: 1,
      size: 100,
      name: (keyword || '').trim() || undefined,
    })
    if (seq !== sourceSearchSeq) return
    sourceDeviceOptions.value = buildDeviceOptions(res?.records, form.sourceDeviceId)
  } catch {
    // 错误提示由响应拦截器统一给出
  } finally {
    if (seq === sourceSearchSeq) sourceDeviceLoading.value = false
  }
}

function searchTargetDevices(keyword) {
  clearTimeout(targetSearchTimer)
  targetSearchTimer = setTimeout(() => fetchTargetDevices(keyword), 250)
}

function searchSourceDevices(keyword) {
  clearTimeout(sourceSearchTimer)
  sourceSearchTimer = setTimeout(() => fetchSourceDevices(keyword), 250)
}

// 打开弹窗时先取当前已选设备（编辑回显），再拉一次默认列表。
async function loadDeviceOptions() {
  const selectedIds = [form.targetDeviceId, form.sourceDeviceId].filter(Boolean)
  await Promise.all(selectedIds.map(ensureSelectedDevice))
  await Promise.all([fetchTargetDevices(''), fetchSourceDevices('')])
}

function resetForm() {
  form.mode = 'action'
  form.taskName = ''
  form.targetDeviceId = ''
  form.sourceDeviceId = ''
  form.actionName = ''
  form.goal = ''
  form.statusAddressId = ''
  form.cancelAddressId = ''
  form.timeoutMs = 60000
  form.items.splice(0, form.items.length, emptyItem())
}

// ensureAddresses 拉取并缓存设备的点位列表。
//
// force=true 时强制重拉：点位可能是在弹窗关闭期间新建/启停/改权限的，
// 只按首次结果缓存会让新建点位在新任务里永远选不到。打开弹窗、切换目标
// 设备、切到点位模式时都传 force。
async function ensureAddresses(deviceId, { force = false } = {}) {
  if (!deviceId || (!force && addressCache[deviceId])) return
  const seq = (addressReqSeq[deviceId] || 0) + 1
  addressReqSeq[deviceId] = seq
  loadingAddresses.value = true
  try {
    const res = await getDeviceAddressList({ deviceObjectId: deviceId, page: 1, size: 100 })
    if (addressReqSeq[deviceId] !== seq) return
    addressCache[deviceId] = res?.records ?? []
  } catch {
    if (addressReqSeq[deviceId] !== seq) return
    if (!addressCache[deviceId]) addressCache[deviceId] = []
  } finally {
    if (addressReqSeq[deviceId] === seq) loadingAddresses.value = false
  }
}

function handleTargetChange(deviceId) {
  form.statusAddressId = ''
  form.cancelAddressId = ''
  form.items.splice(0, form.items.length, emptyItem())
  if (form.mode === 'point') ensureAddresses(deviceId, { force: true })
}

watch(
  () => form.mode,
  (mode) => {
    if (mode === 'point' && form.targetDeviceId) {
      ensureAddresses(form.targetDeviceId, { force: true })
    }
  },
)

// applyEditing 把任务定义回填到表单。
//
// 点位模式下点位列表还要异步加载到下拉里（ensureAddresses），这里先写好 id，
// 选项晚到不影响回填。已删除/停用的点位不会在这里拦，提交时由服务层给出
// 明确的校验错误。
function applyEditing(def) {
  if (!def) return
  form.taskName = def.taskName || ''
  form.targetDeviceId = def.targetDeviceId || ''
  form.sourceDeviceId = def.sourceDeviceId || ''
  form.timeoutMs = def.timeoutMs || 60000
  if (def.actionName) {
    form.mode = 'action'
    form.actionName = def.actionName
    form.goal = def.goalJson || ''
    return
  }
  form.mode = 'point'
  form.statusAddressId = def.statusAddressId || ''
  form.cancelAddressId = def.cancelAddressId || ''
  const items = (def.items || []).map((it) => ({
    deviceAddressId: it.deviceAddressId,
    value: it.value ?? '',
  }))
  form.items.splice(0, form.items.length, ...(items.length ? items : [emptyItem()]))
  // 点位列表由 form.mode 的 watcher 强制重拉（resetForm 先把 mode 置回
  // action，这里置为 point 必然触发）。
}

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    resetForm()
    applyEditing(props.editing)
    loadDeviceOptions()
  },
)

function addItem() {
  form.items.push(emptyItem())
}

function removeItem(idx) {
  if (form.items.length > 1) form.items.splice(idx, 1)
}

function parseGoal() {
  const raw = form.goal.trim()
  if (!raw) return undefined
  let parsed
  try {
    parsed = JSON.parse(raw)
  } catch {
    throw new Error(t('robotTaskDef.form.goalInvalid'))
  }
  if (parsed === null || Array.isArray(parsed) || typeof parsed !== 'object') {
    throw new Error(t('robotTaskDef.form.goalInvalid'))
  }
  return parsed
}

function validatePayload() {
  if (!form.taskName.trim()) throw new Error(t('robotTaskDef.form.taskNameRequired'))
  if (!form.targetDeviceId) throw new Error(t('robotTaskDef.form.targetDeviceRequired'))
  if (!form.timeoutMs) throw new Error(t('robotTaskDef.form.timeoutRequired'))

  if (form.mode === 'action') {
    if (!form.actionName.trim()) throw new Error(t('robotTaskDef.form.actionNameRequired'))
    return { goal: parseGoal() }
  }

  if (!pointRef(form.statusAddressId)) throw new Error(t('robotTaskDef.form.statusAddressRequired'))
  if (form.items.length === 0) throw new Error(t('robotTaskDef.form.itemsRequired'))
  if (form.items.some((it) => !pointRef(it.deviceAddressId))) {
    throw new Error(t('robotTaskDef.form.itemAddressRequired'))
  }
  return {}
}

// 点位字段支持下拉选择（值为点位 ID）与直接填写（点位名称或 ID），统一去空白。
function pointRef(value) {
  return String(value ?? '').trim()
}

async function submit() {
  let parsed
  try {
    parsed = validatePayload()
  } catch (err) {
    ElMessage.warning(err.message)
    return
  }

  const payload = {
    taskName: form.taskName.trim(),
    targetDeviceId: form.targetDeviceId,
    timeoutMs: form.timeoutMs,
  }
  if (form.sourceDeviceId) payload.sourceDeviceId = form.sourceDeviceId

  if (form.mode === 'action') {
    payload.actionName = form.actionName.trim()
    if (parsed.goal !== undefined) payload.goal = parsed.goal
  } else {
    payload.statusAddressId = pointRef(form.statusAddressId)
    if (pointRef(form.cancelAddressId)) payload.cancelAddressId = pointRef(form.cancelAddressId)
    payload.items = form.items.map((it) => ({
      deviceAddressId: pointRef(it.deviceAddressId),
      value: it.value,
    }))
  }

  submitting.value = true
  try {
    if (isEdit.value) {
      await updateRobotTaskDef({ id: props.editing.id, ...payload })
      ElMessage.success(t('robotTaskDef.editSuccess'))
    } else {
      await createRobotTaskDef(payload)
      ElMessage.success(t('robotTaskDef.addSuccess'))
    }
    visible.value = false
    emit('saved')
  } catch {
    // 错误提示由响应拦截器统一给出
  } finally {
    submitting.value = false
  }
}

function handleClosed() {
  clearTimeout(targetSearchTimer)
  clearTimeout(sourceSearchTimer)
  resetForm()
}
</script>

<style scoped>
/* ---------- 弹窗头：eyebrow → 标题 → 说明，三级递进 ---------- */
.rt-dialog-head {
  padding-right: 28px;
}

.rt-dialog-eyebrow {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0 0 8px;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.16em;
  text-transform: uppercase;
  color: var(--ink-3);
}

.rt-dialog-eyebrow-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--brand);
  box-shadow: 0 0 0 4px rgba(37, 99, 235, 0.1);
}

.rt-dialog-title {
  margin: 0;
  font-size: 20px;
  font-weight: 650;
  letter-spacing: -0.01em;
  color: var(--ink);
}

.rt-dialog-sub {
  margin: 8px 0 0;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--ink-3);
}

/* ---------- 分区卡片：白面用发丝线收边，分区靠卡距表达 ---------- */
.rt-card {
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 16px;
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.04);
}

.rt-card + .rt-card {
  margin-top: 14px;
}

.rt-card-head {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 16px 20px 12px;
  border-bottom: 1px solid var(--line-soft);
}

.rt-card-icon {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  font-size: 16px;
  color: var(--brand);
  background: linear-gradient(180deg, var(--brand-tint) 0%, var(--brand-soft) 100%);
  border: 1px solid var(--brand-line);
  border-radius: 10px;
}

.rt-card-copy {
  flex: 1;
  min-width: 0;
  padding-top: 1px;
}

.rt-card-title {
  margin: 0;
  font-size: 14px;
  font-weight: 650;
  letter-spacing: -0.01em;
  color: var(--ink);
}

.rt-card-desc {
  margin: 4px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--ink-4);
}

.rt-card-body {
  padding: 18px 20px 20px;
}

/* ---------- 模式选择：两张可点选卡片 ---------- */
.mode-switch {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.mode-tile {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 14px 16px;
  font-family: inherit;
  text-align: left;
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 12px;
  cursor: pointer;
  transition: border-color 0.18s ease, box-shadow 0.18s ease, background-color 0.18s ease;
}

.mode-tile:hover {
  border-color: #cbd8e6;
  background: #fbfcfe;
}

.mode-tile:focus-visible {
  outline: 2px solid rgba(37, 99, 235, 0.45);
  outline-offset: 2px;
}

.mode-tile.is-active {
  background: linear-gradient(180deg, var(--brand-tint) 0%, #fff 100%);
  border-color: var(--brand);
  box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.08), 0 1px 2px rgba(15, 23, 42, 0.05);
}

.mode-tile-icon {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  font-size: 17px;
  color: var(--ink-3);
  background: #f4f6fa;
  border-radius: 10px;
  transition: color 0.18s ease, background-color 0.18s ease;
}

.mode-tile.is-active .mode-tile-icon {
  color: var(--brand);
  background: linear-gradient(180deg, var(--brand-tint) 0%, var(--brand-soft) 100%);
  box-shadow: inset 0 0 0 1px var(--brand-line);
}

.mode-tile-copy {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.mode-tile-title {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13.5px;
  font-weight: 650;
  color: var(--ink);
}

.mode-tile-check {
  margin-left: auto;
  font-size: 15px;
  color: var(--brand);
  opacity: 0;
  transform: scale(0.6);
  transition: opacity 0.18s ease, transform 0.18s ease;
}

.mode-tile.is-active .mode-tile-check {
  opacity: 1;
  transform: none;
}

.mode-tile-desc {
  font-size: 12px;
  line-height: 1.55;
  color: var(--ink-4);
}

/* ---------- 表单排布 ---------- */
.rt-form :deep(.el-form-item) {
  margin-bottom: 0;
}

.rt-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px 20px;
}

/* 一侧字段带说明文字时内容区会被拉高；两侧都钉到顶部才能齐平 */
.rt-grid :deep(.el-form-item__content) {
  align-items: flex-start;
  align-content: flex-start;
}

.rt-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.rt-hint {
  flex: 0 0 100%;
  margin: 6px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--ink-4);
}

/* 可选字段：required 星号之外，用一个安静的 chip 标明"可留空" */
.rt-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.rt-label-opt {
  padding: 0 5px;
  font-size: 10px;
  font-weight: 500;
  line-height: 16px;
  color: var(--ink-4);
  background: #f1f5f9;
  border-radius: 4px;
}

.rt-json :deep(textarea) {
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.6;
}

/* 设备下拉：名称与编码一左一右，编码用等宽字体压低存在感 */
.rt-device-opt {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
}

.rt-device-name {
  overflow: hidden;
  text-overflow: ellipsis;
}

.rt-device-code {
  flex: none;
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--ink-4);
}

/* ---------- 下发点位编辑器 ---------- */
.rt-items-field {
  margin-top: 16px;
}

.rt-items {
  width: 100%;
}

.rt-item-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.rt-item-row + .rt-item-row {
  margin-top: 8px;
}

.rt-item-index {
  display: grid;
  flex: none;
  place-items: center;
  width: 22px;
  height: 22px;
  font-size: 11px;
  font-weight: 600;
  color: var(--ink-3);
  background: #f1f5f9;
  border-radius: 6px;
  font-variant-numeric: tabular-nums;
}

.rt-item-address {
  flex: 1;
  min-width: 0;
}

.rt-item-value {
  width: 160px;
  flex: none;
}

.rt-item-remove {
  flex: none;
  color: var(--ink-4);
}

.rt-item-remove:hover {
  color: var(--danger);
  background: var(--danger-soft);
}

.rt-item-add {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  width: 100%;
  margin-top: 10px;
  padding: 8px 12px;
  font-family: inherit;
  font-size: 12.5px;
  font-weight: 500;
  color: var(--ink-3);
  background: transparent;
  border: 1px dashed var(--line);
  border-radius: 10px;
  cursor: pointer;
  transition: color 0.15s ease, border-color 0.15s ease, background-color 0.15s ease;
}

.rt-item-add:hover {
  color: var(--brand);
  background: var(--brand-tint);
  border-color: var(--brand-line);
}

.rt-item-add .el-icon {
  font-size: 15px;
}

/* ---------- 页脚 ---------- */
.rt-dialog-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

.rt-footer-hint {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--ink-4);
}

.rt-footer-actions {
  display: flex;
  flex: none;
  align-items: center;
  gap: 10px;
}

@media (max-width: 640px) {
  .mode-switch,
  .rt-grid {
    grid-template-columns: 1fr;
  }

  .rt-item-row {
    flex-wrap: wrap;
  }

  .rt-item-value {
    width: 100%;
  }

  .rt-dialog-footer {
    flex-direction: column;
    align-items: flex-start;
  }
}
</style>
