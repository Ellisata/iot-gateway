// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

/**
 * 动态表单“快捷选择 → 文本字段”联动。
 *
 * 插件可以在 form_json 的 rule 上用 syncTarget / syncTargets 声明辅助下拉：
 * 选项 label 只放说明，value 是要写入目标字段的内容。辅助字段不提交给驱动
 * （collectProtocolConfig 按 syncTarget / syncTargets 剔除），目标字段仍是
 * 唯一配置。
 *
 * 四种同步模式（通过 `syncMode` 区分）：
 *   - 默认（按行追加）：value 是目标文本的一整行（例如 ROS2 的
 *     "topic|type|qos"），按行首字段（第一个 "|" 之前）匹配：
 *       上方选中/取消：向目标文本追加/移除对应行；
 *       手动编辑文本：按是否包含该行回显上方已选项。
 *   - `syncMode: "replace"`（整段替换）：单值下拉，value 是完整的目标值
 *     （例如 ROS2 的控制帧 JSON 模板，或数值字段的预设数值）。选中即整体
 *     替换目标字段；文本类预设清空写空串，数值类预设清空不改原值。
 *   - `syncMode: "jsonArray"`（JSON 数组项增删）：多选下拉，value 是数组元素的
 *     JSON 对象字符串（例如 ROS2 的 actions 条目），按 `syncKey`（默认 name）
 *     匹配数组项：选中追加、取消移除，用户手工改过的同名项保留原样。
 *   - `syncMode: "multi"`（多字段一键写入）：单值下拉，`syncTargets` 列出受控
 *     字段，value 是 `{ 字段名: 值 }` 的 JSON 对象，选中后一次写入多个字段
 *     （例如 ROS2 的控制场景快选同时写 controlTopic/controlType/controlQoS/
 *     controlTemplate 等）。清空只取消选中，不改动字段。
 */

function lineKeyOf(line) {
  return String(line).split('|')[0].trim()
}

function parseLines(text) {
  if (typeof text !== 'string' || !text) return []
  return text
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean)
}

function optionKeyOf(option) {
  return lineKeyOf(option?.value)
}

/** 可用选项列表（过滤掉没有值、或值为空字符串的占位项）。 */
function optionEntries(rule) {
  return (rule?.options || []).filter((option) => option && option.value !== undefined && option.value !== null)
}

/** 把目标字段的当前值归一成用于与选项比对的字符串（对象值按 JSON 序列化）。 */
function replaceTextOf(value) {
  if (typeof value === 'string') return value
  if (value == null) return ''
  if (typeof value === 'object') {
    try {
      return JSON.stringify(value)
    } catch {
      return ''
    }
  }
  return String(value)
}

function parseJsonObject(raw) {
  if (raw && typeof raw === 'object' && !Array.isArray(raw)) return raw
  if (typeof raw !== 'string') return null
  try {
    const parsed = JSON.parse(raw)
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed : null
  } catch {
    return null
  }
}

function parseJsonArray(value) {
  if (Array.isArray(value)) return value
  if (typeof value !== 'string' || !value.trim()) return []
  try {
    const parsed = JSON.parse(value)
    return Array.isArray(parsed) ? parsed : []
  } catch {
    return []
  }
}

function jsonItemKeyOf(item, keyField) {
  if (!item || typeof item !== 'object') return ''
  const value = item[keyField]
  return value == null ? '' : String(value).trim()
}

/** 选项里的 JSON 对象字符串 → 数组项条目（带解析结果）。 */
function jsonArrayOptionEntries(rule, keyField) {
  return optionEntries(rule)
    .map((option) => ({ option, item: parseJsonObject(option.value) }))
    .filter((entry) => entry.item && jsonItemKeyOf(entry.item, keyField))
}

/** jsonArray 模式：从目标 JSON 数组推导辅助下拉的选中值。 */
function selectedJsonOptionsForText(rule, text, keyField) {
  const present = new Set(
    parseJsonArray(text)
      .map((item) => jsonItemKeyOf(item, keyField))
      .filter(Boolean),
  )
  if (!present.size) return []
  return jsonArrayOptionEntries(rule, keyField)
    .filter((entry) => present.has(jsonItemKeyOf(entry.item, keyField)))
    .map((entry) => entry.option.value)
}

/** jsonArray 模式：把选中值合并进目标 JSON 数组，保留自定义项与用户改过的同名项。 */
export function syncJsonArrayWithSelection(rule, selectedValues, text, keyField = 'name') {
  const entries = jsonArrayOptionEntries(rule, keyField)
  const optionKeys = new Set(entries.map((entry) => jsonItemKeyOf(entry.item, keyField)))
  const selected = Array.isArray(selectedValues) ? selectedValues : []
  const selectedEntries = selected
    .map((value) => entries.find((entry) => entry.option.value === value))
    .filter(Boolean)
  const selectedKeys = new Set(selectedEntries.map((entry) => jsonItemKeyOf(entry.item, keyField)))

  const kept = []
  const seenKeys = new Set()
  for (const item of parseJsonArray(text)) {
    if (!item || typeof item !== 'object' || Array.isArray(item)) continue
    const key = jsonItemKeyOf(item, keyField)
    if (optionKeys.has(key)) {
      // 该数组项由快捷选项管理：仍选中则保留用户当前这一项（可能手工改过超时/模板），
      // 取消则删除
      if (selectedKeys.has(key)) {
        kept.push(item)
        seenKeys.add(key)
      }
      continue
    }
    kept.push(item)
  }
  for (const entry of selectedEntries) {
    const key = jsonItemKeyOf(entry.item, keyField)
    if (key && !seenKeys.has(key)) {
      kept.push(JSON.parse(JSON.stringify(entry.item)))
      seenKeys.add(key)
    }
  }
  return kept.length ? JSON.stringify(kept) : ''
}

/** multi 模式：选项 value 解析为 { 字段名: 值 } 映射。 */
function multiOptionEntries(rule) {
  return optionEntries(rule)
    .map((option) => ({ option, mapping: parseJsonObject(option.value) }))
    .filter((entry) => entry.mapping && Object.keys(entry.mapping).length > 0)
}

/** 写入表单的值：原始值保持类型，对象（如 JSON 模板）序列化为文本。 */
function fieldValueText(value) {
  if (typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean') return value
  if (value == null) return ''
  try {
    return JSON.stringify(value)
  } catch {
    return ''
  }
}

/** 比较两个字段值：文本按去首尾空白比较，JSON 文本按规范化后的结构比较。 */
function normalizeFieldValue(value) {
  if (typeof value === 'string') {
    const text = value.trim()
    if (!text) return ''
    if (text[0] === '{' || text[0] === '[') {
      try {
        return JSON.stringify(JSON.parse(text))
      } catch {
        return text
      }
    }
    return text
  }
  if (value == null) return ''
  if (typeof value === 'object') {
    try {
      return JSON.stringify(value)
    } catch {
      return ''
    }
  }
  return String(value)
}

/** multi 模式：按受控字段的当前值查找完全匹配的预设选项。 */
function matchingMultiOption(rule, getFieldValue) {
  for (const entry of multiOptionEntries(rule)) {
    const matched = Object.keys(entry.mapping).every(
      (field) =>
        normalizeFieldValue(getFieldValue(field)) ===
        normalizeFieldValue(fieldValueText(entry.mapping[field])),
    )
    if (matched) return entry.option.value
  }
  return ''
}

/** 从目标文本推导 replace 模式单值下拉的选中项（支持字符串与数值选项）。 */
function selectedReplaceOption(rule, targetValue) {
  const text = replaceTextOf(targetValue)
  return optionEntries(rule).find((option) => replaceTextOf(option.value) === text)
}

/** 从目标文本内容推导辅助下拉的选中值（只包含该辅助下拉声明过的选项）。 */
export function selectedOptionsForText(rule, text) {
  const present = new Set(parseLines(text).map(lineKeyOf))
  if (!present.size) return []
  return (rule?.options || [])
    .filter((option) => option?.value && present.has(optionKeyOf(option)))
    .map((option) => option.value)
}

/** 把辅助下拉的选中值与目标文本同步：保留自定义行，只增删辅助选项对应的行。 */
export function syncTextWithSelection(rule, selectedValues, text) {
  const options = (rule?.options || []).filter((option) => option?.value)
  const optionKeys = new Set(options.map(optionKeyOf))
  const selected = Array.isArray(selectedValues) ? selectedValues : []
  const selectedKeys = new Set(selected.map(lineKeyOf))

  const kept = []
  const seenKeys = new Set()
  for (const line of parseLines(text)) {
    const key = lineKeyOf(line)
    if (optionKeys.has(key)) {
      // 该 topic 由快捷选项管理：仍选中则保留用户当前这一行（可能手工改过 QoS/节流），
      // 取消则删除
      if (selectedKeys.has(key)) {
        kept.push(line)
        seenKeys.add(key)
      }
      continue
    }
    kept.push(line)
  }
  for (const value of selected) {
    const key = lineKeyOf(value)
    const option = options.find((opt) => optionKeyOf(opt) === key)
    if (option && !seenKeys.has(key)) {
      kept.push(option.value)
      seenKeys.add(key)
    }
  }
  return kept.join('\n')
}

function sameSelection(a, b) {
  const na = Array.isArray(a) ? [...a].sort() : []
  const nb = Array.isArray(b) ? [...b].sort() : []
  return na.length === nb.length && na.every((value, index) => value === nb[index])
}

function isSyncHelper(rule) {
  return (
    !!rule?.field &&
    (!!rule?.syncTarget || (Array.isArray(rule?.syncTargets) && rule.syncTargets.length > 0))
  )
}

/**
 * 给表单规则绑定联动事件，并初始化辅助下拉的选中值。
 * 规则需已带好回填后的 value（编辑模式回填要在调用前完成）。
 *
 * @param {Array} rules - 原始 form_json.rule（或其副本）
 * @param {() => Object|null} getApi - 返回 form-create API 实例（$f）
 * @returns {Array} 新规则数组
 */
export function bindDynamicFormSync(rules, getApi) {
  if (!Array.isArray(rules)) return rules
  const helpers = rules.filter(isSyncHelper)
  if (helpers.length === 0) return rules

  const ruleByField = new Map(rules.filter((rule) => rule?.field).map((rule) => [rule.field, rule]))

  return rules.map((rule) => {
    if (isSyncHelper(rule)) {
      // 多字段一键写入：syncTargets 列出所有受控字段，清空只取消选中。
      if (rule.syncMode === 'multi') {
        const initialSelected = matchingMultiOption(rule, (field) => ruleByField.get(field)?.value)
        const handleHelperChange = (selected) => {
          const api = getApi()
          if (!api?.setValue || !api?.getValue) return
          const entry = multiOptionEntries(rule).find((item) => item.option.value === selected)
          if (!entry) return
          for (const [field, rawValue] of Object.entries(entry.mapping)) {
            const next = fieldValueText(rawValue)
            if (normalizeFieldValue(api.getValue(field)) !== normalizeFieldValue(next)) {
              api.setValue(field, next)
            }
          }
        }
        return {
          ...rule,
          value: initialSelected,
          on: { ...(rule.on || {}), change: handleHelperChange },
        }
      }
      if (rule.syncTarget) {
        const targetField = rule.syncTarget
        const targetRule = ruleByField.get(targetField)
        const initialText = replaceTextOf(targetRule?.value)
        if (rule.syncMode === 'replace') {
          const options = optionEntries(rule)
          const numeric = options.length > 0 && options.every((option) => typeof option.value === 'number')
          const selectedOption = selectedReplaceOption(rule, targetRule?.value)
          const handleHelperChange = (selected) => {
            const api = getApi()
            if (!api?.setValue || !api?.getValue) return
            let next
            if (typeof selected === 'string' || typeof selected === 'number') {
              // 写回选项原始值，保留数值类型（inputNumber 提交必须是数字）
              const hit = optionEntries(rule).find(
                (option) => replaceTextOf(option.value) === replaceTextOf(selected),
              )
              next = hit ? hit.value : selected
            } else {
              // 清空：数值预设不改动原值（避免把 inputNumber 写成空串），文本预设写空串
              if (numeric) return
              next = ''
            }
            const current = api.getValue(targetField)
            if (replaceTextOf(next) !== replaceTextOf(current)) api.setValue(targetField, next)
          }
          return {
            ...rule,
            value: selectedOption ? selectedOption.value : '',
            on: { ...(rule.on || {}), change: handleHelperChange },
          }
        }
        if (rule.syncMode === 'jsonArray') {
          const keyField = rule.syncKey || 'name'
          const handleHelperChange = (selected) => {
            const api = getApi()
            if (!api?.setValue || !api?.getValue) return
            const current = replaceTextOf(api.getValue(targetField))
            const next = syncJsonArrayWithSelection(rule, selected, current, keyField)
            if (next !== current) api.setValue(targetField, next)
          }
          return {
            ...rule,
            value: selectedJsonOptionsForText(rule, initialText, keyField),
            on: { ...(rule.on || {}), change: handleHelperChange },
          }
        }
        const handleHelperChange = (selected) => {
          const api = getApi()
          if (!api?.setValue || !api?.getValue) return
          const current = api.getValue(targetField) ?? ''
          const next = syncTextWithSelection(rule, selected, current)
          if (next !== current) api.setValue(targetField, next)
        }
        return {
          ...rule,
          value: selectedOptionsForText(rule, initialText),
          on: { ...(rule.on || {}), change: handleHelperChange },
        }
      }
      return rule
    }
    if (!rule?.field) return rule
    const linkedHelpers = helpers.filter(
      (helper) =>
        helper.syncTarget === rule.field ||
        (Array.isArray(helper.syncTargets) && helper.syncTargets.includes(rule.field)),
    )
    if (linkedHelpers.length === 0) return rule
    const handleTargetChange = (text) => {
      const api = getApi()
      if (!api?.setValue || !api?.getValue) return
      for (const helper of linkedHelpers) {
        if (helper.syncMode === 'multi') {
          const selected = matchingMultiOption(helper, (field) =>
            field === rule.field && text !== undefined ? text : api.getValue(field),
          )
          const current = api.getValue(helper.field)
          if (replaceTextOf(current) !== replaceTextOf(selected)) {
            api.setValue(helper.field, selected)
          }
          continue
        }
        if (helper.syncMode === 'replace') {
          const currentText = text == null ? replaceTextOf(api.getValue(helper.syncTarget)) : replaceTextOf(text)
          const selectedOption = optionEntries(helper).find(
            (option) => replaceTextOf(option.value) === currentText,
          )
          const selected = selectedOption ? selectedOption.value : ''
          const current = api.getValue(helper.field)
          if (replaceTextOf(current) !== replaceTextOf(selected)) {
            api.setValue(helper.field, selected)
          }
          continue
        }
        if (helper.syncMode === 'jsonArray') {
          const keyField = helper.syncKey || 'name'
          const payload = text == null ? replaceTextOf(api.getValue(helper.syncTarget)) : replaceTextOf(text)
          const selected = selectedJsonOptionsForText(helper, payload, keyField)
          if (!sameSelection(api.getValue(helper.field), selected)) {
            api.setValue(helper.field, selected)
          }
          continue
        }
        const selected = selectedOptionsForText(helper, typeof text === 'string' ? text : '')
        if (!sameSelection(api.getValue(helper.field), selected)) {
          api.setValue(helper.field, selected)
        }
      }
    }
    return {
      ...rule,
      on: { ...(rule.on || {}), change: handleTargetChange },
    }
  })
}
