<!--
// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors
-->

<!--
  报警触发流程表单：选择启用的流程定义、报警时机与过滤维度，填写可选的触发参数。
  分区卡版式与定时调度弹窗一致：页头 eyebrow → 标题 → 说明，正文三张白卡分组。
-->
<template>
  <el-dialog
    :model-value="modelValue"
    width="min(720px, 94vw)"
    append-to-body
    :close-on-click-modal="false"
    destroy-on-close
    class="iot-dialog flow-alarm-trigger-dialog"
    @update:model-value="(v) => emit('update:modelValue', v)"
  >
    <template #header>
      <div class="fat-dialog-head">
        <p class="fat-dialog-eyebrow">
          <span class="fat-dialog-eyebrow-dot" aria-hidden="true" />
          {{ t('flowAlarmTrigger.form.eyebrow') }}
        </p>
        <h2 class="fat-dialog-title">{{ t(isEdit ? 'flowAlarmTrigger.editTitle' : 'flowAlarmTrigger.addTitle') }}</h2>
        <p class="fat-dialog-sub">{{ t('flowAlarmTrigger.form.lead') }}</p>
      </div>
    </template>

    <el-form ref="formRef" :model="form" :rules="formRules" label-position="top" class="fat-form">
      <!-- 基础信息：名称 / 目标流程 / 说明，启用开关挂在分区头右侧 -->
      <section class="fat-card">
        <header class="fat-card-head">
          <span class="fat-card-icon" aria-hidden="true">
            <el-icon><InfoCircle /></el-icon>
          </span>
          <div class="fat-card-copy">
            <h3 class="fat-card-title">{{ t('flowAlarmTrigger.form.sectionBasic') }}</h3>
            <p class="fat-card-desc">{{ t('flowAlarmTrigger.form.sectionBasicDesc') }}</p>
          </div>
          <div class="fat-enable" :class="{ 'is-on': form.status === 1 }">
            <span class="fat-enable-label">{{ t('common.status') }}</span>
            <span class="fat-enable-value">
              {{ form.status === 1 ? t('common.enabled') : t('common.enableDisable.off') }}
            </span>
            <el-switch v-model="form.status" :active-value="1" :inactive-value="0" />
          </div>
        </header>
        <div class="fat-card-body">
          <div class="fat-grid">
            <el-form-item :label="t('flowAlarmTrigger.name')" prop="name">
              <el-input v-model="form.name" maxlength="64" show-word-limit
                :placeholder="t('flowAlarmTrigger.form.namePlaceholder')" />
            </el-form-item>
            <el-form-item :label="t('flowAlarmTrigger.form.flow')" required>
              <el-select v-model="form.flowId" filterable style="width: 100%"
                :placeholder="t('flowAlarmTrigger.form.flowPlaceholder')">
                <el-option v-for="f in flows" :key="f.id" :label="f.name" :value="f.id" />
              </el-select>
            </el-form-item>
            <el-form-item class="fat-span-2" :label="t('common.description')">
              <el-input v-model="form.description" maxlength="500" show-word-limit
                :placeholder="t('flowAlarmTrigger.form.descriptionPlaceholder')" />
            </el-form-item>
          </div>
        </div>
      </section>

      <!-- 触发时机：三选一选项卡 -->
      <section class="fat-card">
        <header class="fat-card-head">
          <span class="fat-card-icon" aria-hidden="true">
            <el-icon><Bell /></el-icon>
          </span>
          <div class="fat-card-copy">
            <h3 class="fat-card-title">{{ t('flowAlarmTrigger.form.sectionRule') }}</h3>
            <p class="fat-card-desc">{{ t('flowAlarmTrigger.form.sectionRuleDesc') }}</p>
          </div>
        </header>
        <div class="fat-card-body">
          <el-form-item :label="t('flowAlarmTrigger.onStatus')" required>
            <div class="fat-choices" role="radiogroup" :aria-label="t('flowAlarmTrigger.onStatus')">
              <button v-for="o in ON_STATUS_OPTIONS" :key="o.value" type="button"
                role="radio" :aria-checked="form.onStatus === o.value"
                class="fat-choice" :class="{ 'is-active': form.onStatus === o.value }"
                @click="form.onStatus = o.value">
                <span class="fat-choice-radio" aria-hidden="true" />
                <span class="fat-choice-copy">
                  <span class="fat-choice-label">{{ t(o.labelKey) }}</span>
                  <span class="fat-choice-desc">{{ t(o.descKey) }}</span>
                </span>
              </button>
            </div>
            <p class="fat-hint">{{ t('flowAlarmTrigger.form.onStatusHint') }}</p>
          </el-form-item>
        </div>
      </section>

      <!-- 过滤条件：报警类型 / 目标类型用可点选的胶囊，级别支持常用点选 + 自定义；底部实时预览匹配表达式 -->
      <section class="fat-card">
        <header class="fat-card-head">
          <span class="fat-card-icon" aria-hidden="true">
            <el-icon><Filter /></el-icon>
          </span>
          <div class="fat-card-copy">
            <h3 class="fat-card-title">{{ t('flowAlarmTrigger.form.sectionFilter') }}</h3>
            <p class="fat-card-desc">{{ t('flowAlarmTrigger.form.sectionFilterDesc') }}</p>
          </div>
        </header>
        <div class="fat-card-body">
          <div class="fat-field">
            <span class="fat-field-label">
              {{ t('flowAlarmTrigger.alarmTypes') }}
              <span class="fat-label-opt">{{ t('flowAlarmTrigger.form.optional') }}</span>
            </span>
            <div class="fat-chips" role="group" :aria-label="t('flowAlarmTrigger.alarmTypes')">
              <button v-for="o in ALARM_TYPE_OPTIONS" :key="o.value" type="button"
                class="fat-chip" :class="{ 'is-active': form.alarmTypes.includes(o.value) }"
                :aria-pressed="form.alarmTypes.includes(o.value)"
                @click="toggle(form.alarmTypes, o.value)">
                <el-icon v-if="form.alarmTypes.includes(o.value)" aria-hidden="true"><Check /></el-icon>
                {{ t(o.labelKey) }}
              </button>
            </div>
          </div>

          <div class="fat-field">
            <span class="fat-field-label">
              {{ t('flowAlarmTrigger.targetTypes') }}
              <span class="fat-label-opt">{{ t('flowAlarmTrigger.form.optional') }}</span>
            </span>
            <div class="fat-chips" role="group" :aria-label="t('flowAlarmTrigger.targetTypes')">
              <button v-for="o in TARGET_TYPE_OPTIONS" :key="o.value" type="button"
                class="fat-chip" :class="{ 'is-active': form.targetTypes.includes(o.value) }"
                :aria-pressed="form.targetTypes.includes(o.value)"
                @click="toggle(form.targetTypes, o.value)">
                <el-icon v-if="form.targetTypes.includes(o.value)" aria-hidden="true"><Check /></el-icon>
                {{ t(o.labelKey) }}
              </button>
            </div>
          </div>

          <div class="fat-field">
            <span class="fat-field-label">
              {{ t('flowAlarmTrigger.levels') }}
              <span class="fat-label-opt">{{ t('flowAlarmTrigger.form.optional') }}</span>
            </span>
            <el-select v-model="form.levels" multiple filterable allow-create
              default-first-option clearable style="width: 100%"
              :placeholder="t('flowAlarmTrigger.form.levelsPlaceholder')">
              <el-option v-for="lv in LEVEL_SUGGESTIONS" :key="lv" :label="lv" :value="lv" />
            </el-select>
            <p class="fat-hint">{{ t('flowAlarmTrigger.form.levelsHint') }}</p>
          </div>

          <!-- 匹配预览：把当前时机 + 过滤 + 目标流程拼成一行，改任何一项即时反映 -->
          <div class="fat-preview">
            <span class="fat-preview-label">{{ t('flowAlarmTrigger.form.preview') }}</span>
            <div class="fat-preview-expr">
              <span class="fat-preview-token is-primary">
                {{ t(`flowAlarmTrigger.onStatus_${form.onStatus || 'active'}`) }}
              </span>
              <span v-for="f in previewFilters" :key="f.key" class="fat-preview-token">
                <span class="fat-preview-k">{{ f.label }}</span>
                {{ f.value }}
              </span>
            </div>
            <span class="fat-preview-arrow" aria-hidden="true">
              <el-icon><ArrowRight /></el-icon>
            </span>
            <span class="fat-preview-target" :class="{ 'is-empty': !selectedFlowName }">
              {{ selectedFlowName || t('flowAlarmTrigger.form.flowNotSelected') }}
            </span>
          </div>
          <p class="fat-hint">{{ t('flowAlarmTrigger.form.filterHint') }}</p>
        </div>
      </section>

      <!-- 触发参数：等宽 JSON 文本框 + 实时格式校验 -->
      <section class="fat-card">
        <header class="fat-card-head">
          <span class="fat-card-icon" aria-hidden="true">
            <el-icon><Braces /></el-icon>
          </span>
          <div class="fat-card-copy">
            <h3 class="fat-card-title">{{ t('flowAlarmTrigger.form.sectionParams') }}</h3>
            <p class="fat-card-desc">{{ t('flowAlarmTrigger.form.sectionParamsDesc') }}</p>
          </div>
        </header>
        <div class="fat-card-body">
          <el-form-item>
            <template #label>
              <span class="fat-label">
                {{ t('flowAlarmTrigger.form.params') }}
                <span class="fat-label-opt">{{ t('flowAlarmTrigger.form.optional') }}</span>
              </span>
            </template>
            <el-input v-model="form.paramsText" type="textarea" :rows="4"
              class="fat-mono" spellcheck="false"
              :placeholder="t('flowAlarmTrigger.form.paramsPlaceholder')" />
            <div class="fat-params-meta">
              <p class="fat-hint">{{ t('flowAlarmTrigger.form.paramsHint') }}</p>
              <span v-if="paramsState === 'valid'" class="fat-json-state is-valid">
                <el-icon><Check /></el-icon>
                {{ t('flowAlarmTrigger.form.paramsValid') }}
              </span>
              <span v-else-if="paramsState === 'invalid'" class="fat-json-state is-invalid">
                <el-icon><AlertTriangle /></el-icon>
                {{ t('flowAlarmTrigger.form.paramsInvalid') }}
              </span>
            </div>
          </el-form-item>
        </div>
      </section>
    </el-form>

    <template #footer>
      <div class="fat-dialog-footer">
        <p class="fat-footer-hint">{{ t('flowAlarmTrigger.form.footerHint') }}</p>
        <div class="fat-footer-actions">
          <el-button @click="emit('update:modelValue', false)">{{ t('common.cancel') }}</el-button>
          <el-button type="primary" :loading="submitting" @click="handleSubmit">
            {{ t('common.save') }}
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
  IconAlertTriangle as AlertTriangle,
  IconArrowRight as ArrowRight,
  IconBell as Bell,
  IconBraces as Braces,
  IconCheck as Check,
  IconFilter as Filter,
  IconInfoCircle as InfoCircle,
} from '@tabler/icons-vue'
import { useI18n } from 'vue-i18n'
import {
  createFlowAlarmTrigger,
  getFlowAlarmTrigger,
  pageFlowDefs,
  updateFlowAlarmTrigger,
} from '@/api/modules/flow'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  editing: { type: Object, default: null },
})
const emit = defineEmits(['update:modelValue', 'saved'])

const { t } = useI18n()
const isEdit = computed(() => !!props.editing?.id)

const ON_STATUS_OPTIONS = [
  { value: 'active', labelKey: 'flowAlarmTrigger.onStatus_active', descKey: 'flowAlarmTrigger.form.onStatus_activeDesc' },
  { value: 'cleared', labelKey: 'flowAlarmTrigger.onStatus_cleared', descKey: 'flowAlarmTrigger.form.onStatus_clearedDesc' },
  { value: 'any', labelKey: 'flowAlarmTrigger.onStatus_any', descKey: 'flowAlarmTrigger.form.onStatus_anyDesc' },
]
const ALARM_TYPE_OPTIONS = [
  { value: 'offline', labelKey: 'flowAlarmTrigger.alarmType_offline' },
  { value: 'quality', labelKey: 'flowAlarmTrigger.alarmType_quality' },
  { value: 'threshold', labelKey: 'flowAlarmTrigger.alarmType_threshold' },
  { value: 'recover', labelKey: 'flowAlarmTrigger.alarmType_recover' },
]
const TARGET_TYPE_OPTIONS = [
  { value: 'device', labelKey: 'flowAlarmTrigger.targetType_device' },
  { value: 'channel', labelKey: 'flowAlarmTrigger.targetType_channel' },
  { value: 'point', labelKey: 'flowAlarmTrigger.targetType_point' },
  { value: 'point_threshold', labelKey: 'flowAlarmTrigger.targetType_point_threshold' },
]
// 级别允许自由输入，这里给出常用项省去手打
const LEVEL_SUGGESTIONS = ['info', 'warning', 'critical']

const formRef = ref(null)
const submitting = ref(false)
const flows = ref([])

const form = reactive({
  id: '',
  name: '',
  description: '',
  flowId: '',
  onStatus: 'active',
  alarmTypes: [],
  targetTypes: [],
  levels: [],
  paramsText: '',
  status: 1,
})

const formRules = {
  name: [{ required: true, message: () => t('flowAlarmTrigger.form.nameRequired'), trigger: 'blur' }],
}

const selectedFlowName = computed(() => flows.value.find((f) => f.id === form.flowId)?.name || '')

// 预览里的三个过滤维度：未选时显示「不限」
const previewFilters = computed(() => [
  {
    key: 'alarmTypes',
    label: t('flowAlarmTrigger.alarmTypes'),
    value: form.alarmTypes.length
      ? form.alarmTypes.map((v) => t(`flowAlarmTrigger.alarmType_${v}`)).join(' / ')
      : t('flowAlarmTrigger.anyFilter'),
  },
  {
    key: 'targetTypes',
    label: t('flowAlarmTrigger.targetTypes'),
    value: form.targetTypes.length
      ? form.targetTypes.map((v) => t(`flowAlarmTrigger.targetType_${v}`)).join(' / ')
      : t('flowAlarmTrigger.anyFilter'),
  },
  {
    key: 'levels',
    label: t('flowAlarmTrigger.levels'),
    value: form.levels.length ? form.levels.join(' / ') : t('flowAlarmTrigger.anyFilter'),
  },
])

// 触发参数的实时合法性：空串不表态，合法/非法各有独立提示
const paramsState = computed(() => {
  const raw = form.paramsText.trim()
  if (!raw) return ''
  try {
    const parsed = JSON.parse(raw)
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) return 'valid'
  } catch {
    // 落入 invalid
  }
  return 'invalid'
})

function toggle(list, value) {
  const i = list.indexOf(value)
  if (i >= 0) list.splice(i, 1)
  else list.push(value)
}

async function loadFlows() {
  try {
    const res = await pageFlowDefs({ page: 1, size: 100, status: 1 })
    flows.value = res?.records ?? []
  } catch {
    flows.value = []
  }
}

function reset() {
  form.id = ''
  form.name = ''
  form.description = ''
  form.flowId = ''
  form.onStatus = 'active'
  form.alarmTypes = []
  form.targetTypes = []
  form.levels = []
  form.paramsText = ''
  form.status = 1
  formRef.value?.clearValidate()
}

async function loadTrigger(id) {
  const row = await getFlowAlarmTrigger(id)
  form.id = row.id
  form.name = row.name || ''
  form.description = row.description || ''
  form.flowId = row.flowId || ''
  form.onStatus = row.onStatus || 'active'
  form.alarmTypes = [...(row.alarmTypes || [])]
  form.targetTypes = [...(row.targetTypes || [])]
  form.levels = [...(row.levels || [])]
  form.status = row.status ?? 1
  try {
    const parsed = row.paramsJson ? JSON.parse(row.paramsJson) : {}
    form.paramsText = parsed && Object.keys(parsed).length ? JSON.stringify(parsed, null, 2) : ''
  } catch {
    form.paramsText = ''
  }
  // 目标流程未启用/不在启用列表里时，仍保留当前选项供展示与保存校验。
  if (form.flowId && !flows.value.some((f) => f.id === form.flowId)) {
    flows.value.push({ id: form.flowId, name: row.flowName || form.flowId })
  }
  formRef.value?.clearValidate()
}

function validate() {
  if (!form.flowId) {
    ElMessage.warning(t('flowAlarmTrigger.form.flowRequired'))
    return false
  }
  if (form.paramsText.trim()) {
    try {
      const parsed = JSON.parse(form.paramsText)
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
        throw new Error('not object')
      }
    } catch {
      ElMessage.warning(t('flowAlarmTrigger.form.paramsInvalid'))
      return false
    }
  }
  return true
}

function buildPayload() {
  let params
  if (form.paramsText.trim()) {
    try {
      params = JSON.parse(form.paramsText)
    } catch {
      params = {}
    }
  }
  return {
    id: form.id || undefined,
    name: form.name.trim(),
    description: form.description.trim(),
    flowId: form.flowId,
    onStatus: form.onStatus,
    alarmTypes: form.alarmTypes,
    targetTypes: form.targetTypes,
    levels: form.levels,
    params,
    status: form.status,
  }
}

async function handleSubmit() {
  try {
    await formRef.value?.validate()
  } catch {
    return
  }
  if (!validate()) return
  submitting.value = true
  try {
    const payload = buildPayload()
    if (isEdit.value) {
      await updateFlowAlarmTrigger(payload)
      ElMessage.success(t('flowAlarmTrigger.editSuccess'))
    } else {
      delete payload.id
      await createFlowAlarmTrigger(payload)
      ElMessage.success(t('flowAlarmTrigger.addSuccess'))
    }
    emit('update:modelValue', false)
    emit('saved')
  } catch {
    // 错误提示由响应拦截器统一给出；保留弹窗让用户修正
  } finally {
    submitting.value = false
  }
}

watch(
  () => props.modelValue,
  async (open) => {
    if (!open) return
    reset()
    await loadFlows()
    if (isEdit.value) {
      try {
        await loadTrigger(props.editing.id)
      } catch {
        // 错误提示由响应拦截器统一给出
      }
    }
  },
)
</script>

<style scoped>
/* ---------- 弹窗头：eyebrow → 标题 → 说明，三级递进 ---------- */
.fat-dialog-head {
  padding-right: 28px;
}

.fat-dialog-eyebrow {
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

.fat-dialog-eyebrow-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--brand);
  box-shadow: 0 0 0 4px rgba(37, 99, 235, 0.1);
}

.fat-dialog-title {
  margin: 0;
  font-size: 20px;
  font-weight: 650;
  letter-spacing: -0.01em;
  color: var(--ink);
}

.fat-dialog-sub {
  margin: 8px 0 0;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--ink-3);
}

/* ---------- 分区卡片：白面用发丝线收边，分区靠卡距表达 ---------- */
.fat-card {
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 16px;
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.04);
}

.fat-card + .fat-card {
  margin-top: 14px;
}

.fat-card-head {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 16px 20px 12px;
  border-bottom: 1px solid var(--line-soft);
}

.fat-card-icon {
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

.fat-card-copy {
  flex: 1;
  min-width: 0;
  padding-top: 1px;
}

.fat-card-title {
  margin: 0;
  font-size: 14px;
  font-weight: 650;
  letter-spacing: -0.01em;
  color: var(--ink);
}

.fat-card-desc {
  margin: 4px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--ink-4);
}

.fat-card-body {
  padding: 18px 20px 20px;
}

/* ---------- 启用开关：分区头右侧，文字随状态一起变 ---------- */
.fat-enable {
  display: flex;
  flex: none;
  align-items: center;
  gap: 8px;
  margin-top: 2px;
  padding: 5px 10px;
  background: #f8fafc;
  border: 1px solid var(--line-soft);
  border-radius: 999px;
}

.fat-enable-label {
  font-size: 12px;
  color: var(--ink-3);
}

.fat-enable-value {
  font-size: 12px;
  font-weight: 600;
  color: var(--ink-4);
  transition: color 0.18s ease;
}

.fat-enable.is-on .fat-enable-value {
  color: var(--success);
}

/* ---------- 表单排布 ---------- */
.fat-form :deep(.el-form-item) {
  margin-bottom: 0;
}

.fat-form :deep(.el-form-item__label) {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--ink-2);
}

.fat-form :deep(.el-form-item__content) {
  flex-wrap: wrap;
  align-items: flex-start;
  align-content: flex-start;
}

.fat-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px 20px;
}

.fat-span-2 {
  grid-column: 1 / -1;
}

/* 可选字段：用一枚安静的 chip 标明「可留空」 */
.fat-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.fat-label-opt {
  padding: 0 5px;
  font-size: 10px;
  font-weight: 500;
  line-height: 16px;
  color: var(--ink-4);
  background: #f1f5f9;
  border-radius: 4px;
}

.fat-mono :deep(input),
.fat-mono :deep(textarea) {
  font-family: var(--font-mono);
  font-size: 12.5px;
}

.fat-hint {
  flex: 0 0 100%;
  margin: 6px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--ink-4);
}

/* ---------- 触发时机：三张单选卡，选中后染品牌色并点亮圆点 ---------- */
.fat-choices {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
  width: 100%;
}

.fat-choice {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 11px 12px;
  font-family: inherit;
  text-align: left;
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 12px;
  cursor: pointer;
  transition: border-color 0.15s ease, background-color 0.15s ease, box-shadow 0.15s ease;
}

.fat-choice:hover {
  border-color: var(--brand-line);
  background: var(--brand-tint);
}

.fat-choice:focus-visible {
  outline: 2px solid rgba(37, 99, 235, 0.45);
  outline-offset: 1px;
}

.fat-choice.is-active {
  background: var(--brand-soft);
  border-color: var(--brand);
  box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.08);
}

.fat-choice-radio {
  flex: none;
  width: 14px;
  height: 14px;
  margin-top: 2px;
  background: var(--surface);
  border: 1.5px solid #cbd5e1;
  border-radius: 50%;
  transition: border-color 0.15s ease, box-shadow 0.15s ease;
}

.fat-choice.is-active .fat-choice-radio {
  border-color: var(--brand);
  box-shadow: inset 0 0 0 3.5px var(--brand);
}

.fat-choice-copy {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.fat-choice-label {
  font-size: 13px;
  font-weight: 600;
  color: var(--ink);
}

.fat-choice.is-active .fat-choice-label {
  color: var(--brand);
}

.fat-choice-desc {
  font-size: 11.5px;
  line-height: 1.4;
  color: var(--ink-4);
}

/* ---------- 过滤条件：字段块纵向排布 ---------- */
.fat-field {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.fat-field + .fat-field {
  margin-top: 14px;
}

.fat-field-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  font-weight: 500;
  color: var(--ink-2);
}

/* 多选胶囊：点击切换选中，选中后带对勾 */
.fat-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 7px;
}

.fat-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 5px 12px;
  font-family: inherit;
  font-size: 12.5px;
  font-weight: 500;
  line-height: 18px;
  color: var(--ink-2);
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 999px;
  cursor: pointer;
  transition: color 0.15s ease, border-color 0.15s ease, background-color 0.15s ease, box-shadow 0.15s ease;
}

.fat-chip .el-icon {
  font-size: 13px;
}

.fat-chip:hover {
  color: var(--brand);
  border-color: var(--brand-line);
  background: var(--brand-tint);
}

.fat-chip:focus-visible {
  outline: 2px solid rgba(37, 99, 235, 0.45);
  outline-offset: 1px;
}

.fat-chip.is-active {
  color: var(--brand);
  background: var(--brand-soft);
  border-color: var(--brand);
  box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.08);
}

/* ---------- 匹配预览：一行表达式，条件 → 流程 ---------- */
.fat-preview {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-top: 16px;
  padding: 10px 12px;
  background: var(--canvas);
  border: 1px solid var(--line-soft);
  border-radius: 12px;
}

.fat-preview-label {
  flex: none;
  margin-right: 2px;
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  color: var(--ink-4);
}

.fat-preview-expr {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  min-width: 0;
}

.fat-preview-token {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 100%;
  padding: 2px 8px;
  font-size: 12px;
  line-height: 20px;
  color: var(--ink-2);
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 7px;
}

.fat-preview-token.is-primary {
  font-weight: 600;
  color: var(--brand);
  background: var(--brand-soft);
  border-color: var(--brand-line);
}

.fat-preview-k {
  font-size: 11px;
  color: var(--ink-4);
}

.fat-preview-arrow {
  display: inline-flex;
  flex: none;
  align-items: center;
  font-size: 14px;
  color: var(--ink-4);
}

.fat-preview-target {
  padding: 2px 8px;
  font-size: 12px;
  font-weight: 600;
  line-height: 20px;
  color: var(--ink);
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 7px;
}

.fat-preview-target.is-empty {
  font-weight: 500;
  color: var(--ink-4);
  border-style: dashed;
}

/* ---------- 触发参数：提示与 JSON 校验状态左右分列 ---------- */
.fat-params-meta {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
}

.fat-params-meta .fat-hint {
  flex: 1 1 auto;
  min-width: 0;
}

.fat-json-state {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 4px;
  margin-top: 6px;
  font-size: 12px;
  line-height: 1.6;
  white-space: nowrap;
}

.fat-json-state .el-icon {
  font-size: 13px;
}

.fat-json-state.is-valid {
  color: var(--success);
}

.fat-json-state.is-invalid {
  color: var(--danger);
}

/* ---------- 页脚 ---------- */
.fat-dialog-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

.fat-footer-hint {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--ink-4);
}

.fat-footer-actions {
  display: flex;
  flex: none;
  align-items: center;
  gap: 10px;
}

@media (max-width: 640px) {
  .fat-grid,
  .fat-choices {
    grid-template-columns: 1fr;
  }

  .fat-card-head {
    flex-wrap: wrap;
  }

  .fat-params-meta {
    flex-direction: column;
    gap: 0;
  }

  .fat-dialog-footer {
    flex-direction: column;
    align-items: flex-start;
  }
}
</style>
