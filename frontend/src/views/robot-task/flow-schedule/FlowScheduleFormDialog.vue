<!--
// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors
-->

<!--
  流程定时调度表单：选择启用的流程定义、填写 5 段 cron 表达式与可选的触发参数。
-->
<template>
  <el-dialog
    :model-value="modelValue"
    width="min(720px, 94vw)"
    append-to-body
    :close-on-click-modal="false"
    destroy-on-close
    class="iot-dialog flow-schedule-dialog"
    @update:model-value="(v) => emit('update:modelValue', v)"
  >
    <template #header>
      <div class="fsc-dialog-head">
        <p class="fsc-dialog-eyebrow">
          <span class="fsc-dialog-eyebrow-dot" aria-hidden="true" />
          {{ t('flowSchedule.form.eyebrow') }}
        </p>
        <h2 class="fsc-dialog-title">{{ t(isEdit ? 'flowSchedule.editTitle' : 'flowSchedule.addTitle') }}</h2>
        <p class="fsc-dialog-sub">{{ t('flowSchedule.form.lead') }}</p>
      </div>
    </template>

    <el-form ref="formRef" :model="form" :rules="formRules" label-position="top" class="fsc-form">
      <!-- 基础信息：名称 / 目标流程 / 说明，启用开关挂在分区头右侧 -->
      <section class="fsc-card">
        <header class="fsc-card-head">
          <span class="fsc-card-icon" aria-hidden="true">
            <el-icon><InfoCircle /></el-icon>
          </span>
          <div class="fsc-card-copy">
            <h3 class="fsc-card-title">{{ t('flowSchedule.form.sectionBasic') }}</h3>
            <p class="fsc-card-desc">{{ t('flowSchedule.form.sectionBasicDesc') }}</p>
          </div>
          <div class="fsc-enable" :class="{ 'is-on': form.status === 1 }">
            <span class="fsc-enable-label">{{ t('common.status') }}</span>
            <span class="fsc-enable-value">
              {{ form.status === 1 ? t('common.enabled') : t('common.enableDisable.off') }}
            </span>
            <el-switch v-model="form.status" :active-value="1" :inactive-value="0" />
          </div>
        </header>
        <div class="fsc-card-body">
          <div class="fsc-grid">
            <el-form-item :label="t('flowSchedule.name')" prop="name">
              <el-input v-model="form.name" maxlength="64" show-word-limit
                :placeholder="t('flowSchedule.form.namePlaceholder')" />
            </el-form-item>
            <el-form-item :label="t('flowSchedule.form.flow')" required>
              <el-select v-model="form.flowId" filterable style="width: 100%"
                :placeholder="t('flowSchedule.form.flowPlaceholder')">
                <el-option v-for="f in flows" :key="f.id" :label="f.name" :value="f.id" />
              </el-select>
            </el-form-item>
            <el-form-item class="fsc-span-2" :label="t('common.description')">
              <el-input v-model="form.description" maxlength="500" show-word-limit
                :placeholder="t('flowSchedule.form.descriptionPlaceholder')" />
            </el-form-item>
          </div>
        </div>
      </section>

      <!-- 触发规则：cron 表达式（含模板与分段解析） + 触发参数 -->
      <section class="fsc-card">
        <header class="fsc-card-head">
          <span class="fsc-card-icon" aria-hidden="true">
            <el-icon><Clock /></el-icon>
          </span>
          <div class="fsc-card-copy">
            <h3 class="fsc-card-title">{{ t('flowSchedule.form.sectionRule') }}</h3>
            <p class="fsc-card-desc">{{ t('flowSchedule.form.sectionRuleDesc') }}</p>
          </div>
        </header>
        <div class="fsc-card-body">
          <el-form-item :label="t('flowSchedule.form.cron')" required>
            <el-input v-model="form.cronExpr" maxlength="100" class="fsc-mono"
              :placeholder="t('flowSchedule.form.cronPlaceholder')">
              <template #prefix>
                <el-icon><Clock /></el-icon>
              </template>
            </el-input>
            <!-- 合法 5 段时按「分 时 日 月 周」拆开展示，一眼核对各段取值 -->
            <div v-if="cronParts.length" class="fsc-cron-parts" aria-hidden="true">
              <span v-for="(p, i) in CRON_PARTS" :key="p.key" class="fsc-cron-part">
                <span class="fsc-cron-part-label">{{ t(p.labelKey) }}</span>
                <span class="fsc-cron-part-value">{{ cronParts[i] }}</span>
              </span>
            </div>
            <div class="fsc-presets">
              <span class="fsc-presets-label">{{ t('flowSchedule.form.presets') }}</span>
              <button v-for="p in presets" :key="p.expr" type="button"
                class="fsc-preset" :class="{ 'is-active': form.cronExpr.trim() === p.expr }"
                @click="form.cronExpr = p.expr">
                {{ t(p.labelKey) }}
              </button>
            </div>
            <p class="fsc-hint">{{ t('flowSchedule.form.cronHint') }}</p>
          </el-form-item>

          <el-form-item>
            <template #label>
              <span class="fsc-label">
                {{ t('flowSchedule.form.params') }}
                <span class="fsc-label-opt">{{ t('flowSchedule.form.optional') }}</span>
              </span>
            </template>
            <el-input v-model="form.paramsText" type="textarea" :rows="4"
              class="fsc-mono" spellcheck="false"
              :placeholder="t('flowSchedule.form.paramsPlaceholder')" />
            <div class="fsc-params-meta">
              <p class="fsc-hint">{{ t('flowSchedule.form.paramsHint') }}</p>
              <span v-if="paramsState === 'valid'" class="fsc-json-state is-valid">
                <el-icon><Check /></el-icon>
                {{ t('flowSchedule.form.paramsValid') }}
              </span>
              <span v-else-if="paramsState === 'invalid'" class="fsc-json-state is-invalid">
                <el-icon><AlertTriangle /></el-icon>
                {{ t('flowSchedule.form.paramsInvalid') }}
              </span>
            </div>
          </el-form-item>
        </div>
      </section>
    </el-form>

    <template #footer>
      <div class="fsc-dialog-footer">
        <p class="fsc-footer-hint">{{ t('flowSchedule.form.footerHint') }}</p>
        <div class="fsc-footer-actions">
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
  IconCheck as Check,
  IconClock as Clock,
  IconInfoCircle as InfoCircle,
} from '@tabler/icons-vue'
import { useI18n } from 'vue-i18n'
import {
  createFlowSchedule,
  getFlowSchedule,
  pageFlowDefs,
  updateFlowSchedule,
} from '@/api/modules/flow'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  editing: { type: Object, default: null },
})
const emit = defineEmits(['update:modelValue', 'saved'])

const { t } = useI18n()
const isEdit = computed(() => !!props.editing?.id)

const presets = [
  { expr: '*/5 * * * *', labelKey: 'flowSchedule.form.presetEvery5Min' },
  { expr: '0 * * * *', labelKey: 'flowSchedule.form.presetHourly' },
  { expr: '0 8 * * *', labelKey: 'flowSchedule.form.presetDaily8' },
  { expr: '15 8 * * 1-5', labelKey: 'flowSchedule.form.presetWeekday' },
]

const CRON_PARTS = [
  { key: 'minute', labelKey: 'flowSchedule.form.cronPartMinute' },
  { key: 'hour', labelKey: 'flowSchedule.form.cronPartHour' },
  { key: 'day', labelKey: 'flowSchedule.form.cronPartDay' },
  { key: 'month', labelKey: 'flowSchedule.form.cronPartMonth' },
  { key: 'week', labelKey: 'flowSchedule.form.cronPartWeek' },
]

const formRef = ref(null)
const submitting = ref(false)
const flows = ref([])

const form = reactive({
  id: '',
  name: '',
  description: '',
  flowId: '',
  cronExpr: '*/5 * * * *',
  paramsText: '',
  status: 1,
})

const formRules = {
  name: [{ required: true, message: () => t('flowSchedule.form.nameRequired'), trigger: 'blur' }],
}

// 恰好 5 段才拆开展示；段数不对时保持空数组，由保存校验兜底
const cronParts = computed(() => {
  const parts = form.cronExpr.trim().split(/\s+/).filter(Boolean)
  return parts.length === 5 ? parts : []
})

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
  form.cronExpr = '*/5 * * * *'
  form.paramsText = ''
  form.status = 1
  formRef.value?.clearValidate()
}

async function loadSchedule(id) {
  const row = await getFlowSchedule(id)
  form.id = row.id
  form.name = row.name || ''
  form.description = row.description || ''
  form.flowId = row.flowId || ''
  form.cronExpr = row.cronExpr || ''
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
    ElMessage.warning(t('flowSchedule.form.flowRequired'))
    return false
  }
  if (!form.cronExpr.trim()) {
    ElMessage.warning(t('flowSchedule.form.cronRequired'))
    return false
  }
  if (form.paramsText.trim()) {
    try {
      const parsed = JSON.parse(form.paramsText)
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
        throw new Error('not object')
      }
    } catch {
      ElMessage.warning(t('flowSchedule.form.paramsInvalid'))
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
    cronExpr: form.cronExpr.trim(),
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
      await updateFlowSchedule(payload)
      ElMessage.success(t('flowSchedule.editSuccess'))
    } else {
      delete payload.id
      await createFlowSchedule(payload)
      ElMessage.success(t('flowSchedule.addSuccess'))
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
        await loadSchedule(props.editing.id)
      } catch {
        // 错误提示由响应拦截器统一给出
      }
    }
  },
)
</script>

<style scoped>
/* ---------- 弹窗头：eyebrow → 标题 → 说明，三级递进 ---------- */
.fsc-dialog-head {
  padding-right: 28px;
}

.fsc-dialog-eyebrow {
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

.fsc-dialog-eyebrow-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--brand);
  box-shadow: 0 0 0 4px rgba(37, 99, 235, 0.1);
}

.fsc-dialog-title {
  margin: 0;
  font-size: 20px;
  font-weight: 650;
  letter-spacing: -0.01em;
  color: var(--ink);
}

.fsc-dialog-sub {
  margin: 8px 0 0;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--ink-3);
}

/* ---------- 分区卡片：白面用发丝线收边，分区靠卡距表达 ---------- */
.fsc-card {
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 16px;
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.04);
}

.fsc-card + .fsc-card {
  margin-top: 14px;
}

.fsc-card-head {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 16px 20px 12px;
  border-bottom: 1px solid var(--line-soft);
}

.fsc-card-icon {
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

.fsc-card-copy {
  flex: 1;
  min-width: 0;
  padding-top: 1px;
}

.fsc-card-title {
  margin: 0;
  font-size: 14px;
  font-weight: 650;
  letter-spacing: -0.01em;
  color: var(--ink);
}

.fsc-card-desc {
  margin: 4px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--ink-4);
}

.fsc-card-body {
  padding: 18px 20px 20px;
}

/* ---------- 启用开关：分区头右侧，文字随状态一起变 ---------- */
.fsc-enable {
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

.fsc-enable-label {
  font-size: 12px;
  color: var(--ink-3);
}

.fsc-enable-value {
  font-size: 12px;
  font-weight: 600;
  color: var(--ink-4);
  transition: color 0.18s ease;
}

.fsc-enable.is-on .fsc-enable-value {
  color: var(--success);
}

/* ---------- 表单排布 ---------- */
.fsc-form :deep(.el-form-item) {
  margin-bottom: 0;
}

.fsc-form :deep(.el-form-item__label) {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--ink-2);
}

.fsc-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px 20px;
}

.fsc-grid :deep(.el-form-item__content) {
  align-items: flex-start;
  align-content: flex-start;
}

.fsc-span-2 {
  grid-column: 1 / -1;
}

/* 可选字段：用一枚安静的 chip 标明"可留空" */
.fsc-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.fsc-label-opt {
  padding: 0 5px;
  font-size: 10px;
  font-weight: 500;
  line-height: 16px;
  color: var(--ink-4);
  background: #f1f5f9;
  border-radius: 4px;
}

.fsc-mono :deep(input),
.fsc-mono :deep(textarea) {
  font-family: var(--font-mono);
  font-size: 12.5px;
}

.fsc-hint {
  flex: 0 0 100%;
  margin: 6px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--ink-4);
}

/* ---------- cron 分段解析：五格等宽，标签在上取值在下 ---------- */
.fsc-cron-parts {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 8px;
  width: 100%;
  margin-top: 8px;
}

.fsc-cron-part {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
  min-width: 0;
  padding: 6px 4px;
  background: var(--brand-tint);
  border: 1px solid var(--brand-line);
  border-radius: 10px;
}

.fsc-cron-part-label {
  font-size: 10.5px;
  font-weight: 500;
  letter-spacing: 0.04em;
  color: var(--ink-4);
}

.fsc-cron-part-value {
  max-width: 100%;
  overflow: hidden;
  font-family: var(--font-mono);
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink);
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* ---------- 常用模板：可点选的胶囊，与当前表达式一致时高亮 ---------- */
.fsc-presets {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  width: 100%;
  margin-top: 10px;
}

.fsc-presets-label {
  margin-right: 2px;
  font-size: 12px;
  color: var(--ink-4);
}

.fsc-preset {
  padding: 3px 10px;
  font-family: inherit;
  font-size: 12px;
  font-weight: 500;
  line-height: 18px;
  color: var(--ink-2);
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 999px;
  cursor: pointer;
  transition: color 0.15s ease, border-color 0.15s ease, background-color 0.15s ease, box-shadow 0.15s ease;
}

.fsc-preset:hover {
  color: var(--brand);
  border-color: var(--brand-line);
  background: var(--brand-tint);
}

.fsc-preset:focus-visible {
  outline: 2px solid rgba(37, 99, 235, 0.45);
  outline-offset: 1px;
}

.fsc-preset.is-active {
  color: var(--brand);
  background: var(--brand-soft);
  border-color: var(--brand);
  box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.08);
}

/* ---------- 触发参数：提示与 JSON 校验状态左右分列 ---------- */
.fsc-params-meta {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
}

/* 行内布局下提示让出右侧给校验状态，不再独占一整行 */
.fsc-params-meta .fsc-hint {
  flex: 1 1 auto;
  min-width: 0;
}

.fsc-json-state {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 4px;
  margin-top: 6px;
  font-size: 12px;
  line-height: 1.6;
  white-space: nowrap;
}

.fsc-json-state .el-icon {
  font-size: 13px;
}

.fsc-json-state.is-valid {
  color: var(--success);
}

.fsc-json-state.is-invalid {
  color: var(--danger);
}

/* ---------- 页脚 ---------- */
.fsc-dialog-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

.fsc-footer-hint {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--ink-4);
}

.fsc-footer-actions {
  display: flex;
  flex: none;
  align-items: center;
  gap: 10px;
}

@media (max-width: 640px) {
  .fsc-grid {
    grid-template-columns: 1fr;
  }

  .fsc-card-head {
    flex-wrap: wrap;
  }

  .fsc-cron-parts {
    grid-template-columns: repeat(5, minmax(0, 1fr));
    gap: 4px;
  }

  .fsc-params-meta {
    flex-direction: column;
    gap: 0;
  }

  .fsc-dialog-footer {
    flex-direction: column;
    align-items: flex-start;
  }
}
</style>
