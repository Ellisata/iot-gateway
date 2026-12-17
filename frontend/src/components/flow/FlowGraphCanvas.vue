<!--
// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors
-->

<!--
  流程 DAG 画布（基于 @vue-flow/core）。

  输入与 flowengine.Definition 的步骤字段一致的精简节点：
    { id, name, type, next, elseNext, onFailure, branches, join, forkId, mode }
  画布内部自动生成边：next / elseNext(条件假) / onFailure(失败) / fork 分支 /
  fork→join(装饰边)。布局采用最长路径分层（fork→join 边不参与分层，避免 join
  与分支起点同层），节点可拖动；新增节点自动补位，右上角可重新布局。

  editable=true 时：拖动连接点建立连线（emit connect）、选中边/节点显示删除按钮
  （emit delete-edge / delete-node）。状态着色由 statusMap（步骤 ID → 状态）驱动，
  用于流程执行详情页叠加运行进度。
-->
<template>
  <div class="fg-wrap" :style="{ height }">
    <VueFlow
      :id="canvasId"
      :nodes="canvasNodes"
      :edges="canvasEdges"
      :nodes-draggable="true"
      :nodes-connectable="editable"
      :elements-selectable="true"
      :fit-view-on-init="true"
      :min-zoom="0.25"
      :max-zoom="1.75"
      :zoom-on-double-click="false"
      :delete-key-code="null"
      @connect="handleConnect"
      @node-click="handleNodeClick"
      @node-drag-stop="handleNodeDragStop"
    >
      <template #node-flowStep="{ id, data, selected }">
        <div
          class="fg-node"
          :class="[
            `is-${data.type}`,
            data.status ? `status-${String(data.status).toLowerCase()}` : '',
            { 'is-selected': selected || data.selected },
          ]"
        >
          <Handle type="target" :position="Position.Left" class="fg-handle" />
          <div class="fg-node-head">
            <span class="fg-node-type">{{ typeLabel(data.type) }}</span>
            <span class="fg-node-id">{{ id }}</span>
          </div>
          <div class="fg-node-name" :title="data.name || id">
            {{ data.name || typeLabel(data.type) }}
          </div>
          <div v-if="data.status" class="fg-node-status">
            {{ statusLabel(data.status) }}
          </div>
          <template v-if="data.type === 'fork'">
            <Handle id="branch" type="source" :position="Position.Right" class="fg-handle is-branch"
              style="top: 30%" />
            <Handle id="join" type="source" :position="Position.Right" class="fg-handle is-join"
              style="top: 72%" />
          </template>
          <template v-else-if="data.type === 'condition'">
            <Handle id="next" type="source" :position="Position.Right" class="fg-handle is-true"
              style="top: 30%" />
            <Handle id="else" type="source" :position="Position.Right" class="fg-handle is-false"
              style="top: 72%" />
            <Handle v-if="editable" id="fail" type="source" :position="Position.Bottom"
              class="fg-handle is-fail" />
          </template>
          <template v-else>
            <Handle id="next" type="source" :position="Position.Right" class="fg-handle" />
            <Handle v-if="editable" id="fail" type="source" :position="Position.Bottom"
              class="fg-handle is-fail" />
          </template>
          <button
            v-if="editable"
            type="button"
            class="fg-node-del"
            :aria-label="t('flowGraph.deleteStep')"
            :title="t('flowGraph.deleteStep')"
            @click.stop="emit('delete-node', id)"
          >×</button>
        </div>
      </template>

      <template #edge-flowGraphEdge="ep">
        <path :d="edgeGeom(ep).d" fill="none" stroke="transparent" stroke-width="18" />
        <path
          :d="edgeGeom(ep).d"
          fill="none"
          class="fg-edge-path"
          :class="[`is-${ep.data.kind}`, { 'is-selected': ep.selected }]"
          :marker-end="ep.markerEnd || ''"
        />
        <EdgeLabelRenderer v-if="ep.data.label && !ep.selected">
          <div
            class="fg-edge-label"
            :class="`is-${ep.data.kind}`"
            :style="labelStyle(ep)"
          >{{ ep.data.label }}</div>
        </EdgeLabelRenderer>
        <EdgeLabelRenderer v-if="editable && ep.selected">
          <button
            type="button"
            class="fg-edge-del"
            :style="labelStyle(ep)"
            :aria-label="t('flowGraph.deleteEdge')"
            :title="t('flowGraph.deleteEdge')"
            @click.stop="emit('delete-edge', { id: ep.id, kind: ep.data.kind, source: ep.data.source, target: ep.data.target })"
          >×</button>
        </EdgeLabelRenderer>
      </template>
    </VueFlow>

    <div class="fg-toolbar">
      <button type="button" class="fg-tool" :title="t('flowGraph.zoomIn')" :aria-label="t('flowGraph.zoomIn')"
        @click="zoomIn()">+</button>
      <button type="button" class="fg-tool" :title="t('flowGraph.zoomOut')" :aria-label="t('flowGraph.zoomOut')"
        @click="zoomOut()">−</button>
      <button type="button" class="fg-tool" :title="t('flowGraph.fitView')" :aria-label="t('flowGraph.fitView')"
        @click="fit()">⤢</button>
      <button type="button" class="fg-tool" :title="t('flowGraph.relayout')" :aria-label="t('flowGraph.relayout')"
        @click="relayout">▦</button>
    </div>

    <div v-if="!graphNodes.length" class="fg-empty">{{ t('flowGraph.empty') }}</div>
  </div>
</template>

<script setup>
import { computed, nextTick, reactive, watch } from 'vue'
import {
  EdgeLabelRenderer,
  Handle,
  MarkerType,
  Position,
  VueFlow,
  getSmoothStepPath,
  useVueFlow,
} from '@vue-flow/core'
import '@vue-flow/core/dist/style.css'
import '@vue-flow/core/dist/theme-default.css'
import { useI18n } from 'vue-i18n'

const props = defineProps({
  graphNodes: { type: Array, default: () => [] },
  statusMap: { type: Object, default: () => ({}) },
  selectedId: { type: String, default: '' },
  editable: { type: Boolean, default: false },
  height: { type: String, default: '360px' },
  canvasId: { type: String, default: 'flowGraphCanvas' },
})
const emit = defineEmits(['select', 'connect', 'delete-edge', 'delete-node'])

const { t } = useI18n()

// Vue Flow 通过 id 区分实例 store；这里用 getStore 拿到的动作不需要 pinia，直接调用。
const flow = useVueFlow(props.canvasId)

const NODE_W = 210
const NODE_H = 78
const X_GAP = 44
const Y_GAP = 34

const positions = reactive({})
let layoutSig = ''

const EDGE_MARKERS = {
  next: { type: MarkerType.ArrowClosed, width: 16, height: 16, color: '#94a3b8' },
  true: { type: MarkerType.ArrowClosed, width: 16, height: 16, color: '#f59e0b' },
  else: { type: MarkerType.ArrowClosed, width: 16, height: 16, color: '#f59e0b' },
  fail: { type: MarkerType.ArrowClosed, width: 16, height: 16, color: '#f43f5e' },
  branch: { type: MarkerType.ArrowClosed, width: 16, height: 16, color: '#6366f1' },
  join: { type: MarkerType.ArrowClosed, width: 16, height: 16, color: '#94a3b8' },
}

function typeLabel(type) {
  return t(`flowDef.stepType.${type}`)
}

function statusLabel(status) {
  return t(`flowRun.status.${status}`)
}

// computePositions 最长路径分层：同层按节点声明顺序排成行。
// fork→join 装饰边不参与分层（否则 join 会被拉到与分支起点同层）。
function computePositions(nodes) {
  const ids = nodes.map((n) => n.id)
  const idSet = new Set(ids)
  const adj = new Map(ids.map((id) => [id, []]))
  const addEdge = (u, v) => {
    if (u && v && u !== v && idSet.has(u) && idSet.has(v)) adj.get(u).push(v)
  }
  for (const n of nodes) {
    if (n.type === 'fork') {
      for (const b of n.branches || []) addEdge(n.id, b)
    } else {
      addEdge(n.id, n.next)
      if (n.type === 'condition') addEdge(n.id, n.elseNext)
    }
    addEdge(n.id, n.onFailure)
  }
  const indeg = new Map(ids.map((id) => [id, 0]))
  for (const vs of adj.values()) {
    for (const v of vs) indeg.set(v, indeg.get(v) + 1)
  }
  const depth = new Map(ids.map((id) => [id, 0]))
  const queue = ids.filter((id) => indeg.get(id) === 0)
  for (let head = 0; head < queue.length; head++) {
    const u = queue[head]
    for (const v of adj.get(u)) {
      depth.set(v, Math.max(depth.get(v), depth.get(u) + 1))
      indeg.set(v, indeg.get(v) - 1)
      if (indeg.get(v) === 0) queue.push(v)
    }
  }
  const rows = new Map()
  const pos = {}
  ids.forEach((id) => {
    const d = depth.get(id) || 0
    const row = rows.get(d) || 0
    rows.set(d, row + 1)
    pos[id] = {
      x: 24 + d * (NODE_W + X_GAP),
      y: 24 + row * (NODE_H + Y_GAP),
    }
  })
  return pos
}

function graphSignature(nodes) {
  return nodes.map((n) => [
    n.id,
    n.type,
    n.next || '',
    n.elseNext || '',
    n.onFailure || '',
    (n.branches || []).join(','),
    n.join || '',
  ].join('|')).join(';')
}

function syncPositions(force = false) {
  const nodes = props.graphNodes || []
  const sig = graphSignature(nodes)
  const ids = new Set(nodes.map((n) => n.id))
  for (const id of Object.keys(positions)) {
    if (!ids.has(id)) delete positions[id]
  }
  if (!force && sig === layoutSig) return
  layoutSig = sig
  const layout = computePositions(nodes)
  if (force) {
    for (const id of Object.keys(layout)) positions[id] = layout[id]
    return
  }
  // 只为缺失位置的节点（新增步骤）补位，保留用户拖动过的位置。
  for (const id of Object.keys(layout)) {
    if (!positions[id]) positions[id] = layout[id]
  }
}

watch(
  () => props.graphNodes,
  () => syncPositions(false),
  { immediate: true, deep: true },
)

// 由节点推导边：next / elseNext / onFailure / fork 分支 / fork→join。
const canvasEdges = computed(() => {
  const edges = []
  const ids = new Set((props.graphNodes || []).map((n) => n.id))
  const add = (edge) => {
    if (!ids.has(edge.source) || !ids.has(edge.target) || edge.source === edge.target) return
    edges.push({
      ...edge,
      type: 'flowGraphEdge',
      data: { kind: edge.kind, label: edge.label || '', source: edge.source, target: edge.target },
      markerEnd: EDGE_MARKERS[edge.kind] || EDGE_MARKERS.next,
    })
  }
  for (const n of props.graphNodes || []) {
    if (n.type === 'fork') {
      ;(n.branches || []).forEach((b, i) => {
        add({
          id: `${n.id}~branch~${b}`,
          source: n.id,
          sourceHandle: 'branch',
          target: b,
          label: t('flowGraph.branch', { n: i + 1 }),
          kind: 'branch',
        })
      })
      if (n.join) {
        add({
          id: `${n.id}~join~${n.join}`,
          source: n.id,
          sourceHandle: 'join',
          target: n.join,
          label: t('flowGraph.join'),
          kind: 'join',
        })
      }
      if (n.onFailure) {
        add({
          id: `${n.id}~fail~${n.onFailure}`,
          source: n.id,
          sourceHandle: 'fail',
          target: n.onFailure,
          label: t('flowGraph.onFailure'),
          kind: 'fail',
        })
      }
      continue
    }
    if (n.next) {
      add({
        id: `${n.id}~next~${n.next}`,
        source: n.id,
        sourceHandle: 'next',
        target: n.next,
        label: n.type === 'condition' ? t('flowGraph.trueBranch') : '',
        kind: n.type === 'condition' ? 'true' : 'next',
      })
    }
    if (n.type === 'condition' && n.elseNext) {
      add({
        id: `${n.id}~else~${n.elseNext}`,
        source: n.id,
        sourceHandle: 'else',
        target: n.elseNext,
        label: t('flowGraph.falseBranch'),
        kind: 'else',
      })
    }
    if (n.onFailure) {
      add({
        id: `${n.id}~fail~${n.onFailure}`,
        source: n.id,
        sourceHandle: 'fail',
        target: n.onFailure,
        label: t('flowGraph.onFailure'),
        kind: 'fail',
      })
    }
  }
  return edges
})

// 位置同步放在 graphNodes watcher 里完成；computed 只读 positions，避免在
// computed 求值过程中写响应式状态导致重复失效。
const canvasNodes = computed(() => {
  return (props.graphNodes || []).map((n) => ({
    id: n.id,
    type: 'flowStep',
    position: positions[n.id] || { x: 24, y: 24 },
    connectable: props.editable,
    draggable: true,
    selectable: true,
    data: {
      name: n.name || '',
      type: n.type,
      status: props.statusMap[n.id] || '',
      selected: props.selectedId === n.id,
    },
  }))
})

function edgeGeom(ep) {
  const [d, labelX, labelY] = getSmoothStepPath({
    sourceX: ep.sourceX,
    sourceY: ep.sourceY,
    sourcePosition: ep.sourcePosition,
    targetX: ep.targetX,
    targetY: ep.targetY,
    targetPosition: ep.targetPosition,
    borderRadius: 12,
    offset: 18,
  })
  return { d, labelX, labelY }
}

function labelStyle(ep) {
  const g = edgeGeom(ep)
  return {
    position: 'absolute',
    transform: `translate(-50%, -50%) translate(${g.labelX}px, ${g.labelY}px)`,
    pointerEvents: 'all',
  }
}

function handleConnect(conn) {
  if (!props.editable) return
  if (!conn?.source || !conn?.target || conn.source === conn.target) return
  emit('connect', {
    source: conn.source,
    sourceHandle: conn.sourceHandle || 'next',
    target: conn.target,
  })
}

function handleNodeClick(payload) {
  const id = payload?.node?.id
  if (id) emit('select', id)
}

function handleNodeDragStop(payload) {
  const node = payload?.node
  if (!node?.id) return
  positions[node.id] = { x: node.position.x, y: node.position.y }
}

function fit() {
  flow.fitView({ padding: 0.15, duration: 200 })
}

function relayout() {
  syncPositions(true)
  nextTick(() => fit())
}
</script>

<style scoped>
.fg-wrap {
  position: relative;
  width: 100%;
  border: 1px solid var(--line, #e5e7eb);
  border-radius: 10px;
  background: var(--canvas, #fafafa);
  overflow: hidden;
}

.fg-wrap :deep(.vue-flow) {
  background: transparent;
}

.fg-toolbar {
  position: absolute;
  top: 8px;
  right: 8px;
  z-index: 10;
  display: flex;
  gap: 4px;
}

.fg-tool {
  width: 26px;
  height: 26px;
  border: 1px solid var(--line, #e5e7eb);
  border-radius: 6px;
  background: var(--panel, #fff);
  color: var(--ink-2, #475569);
  font-size: 14px;
  line-height: 1;
  cursor: pointer;
}

.fg-tool:hover {
  border-color: var(--ink-3, #94a3b8);
  color: var(--ink, #0f172a);
}

.fg-empty {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 12px;
  color: var(--ink-3, #94a3b8);
  pointer-events: none;
}

.fg-node {
  position: relative;
  width: 210px;
  box-sizing: border-box;
  padding: 8px 10px;
  border: 1px solid var(--line, #e5e7eb);
  border-left: 3px solid #64748b;
  border-radius: 8px;
  background: var(--panel, #fff);
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.06);
  font-size: 12px;
  color: var(--ink, #0f172a);
}

.fg-node.is-selected {
  border-color: #3b82f6;
  box-shadow: 0 0 0 2px rgba(59, 130, 246, 0.25);
}

.fg-node.is-condition {
  border-left-color: #f59e0b;
}

.fg-node.is-fork {
  border-left-color: #6366f1;
}

.fg-node.is-join {
  border-left-color: #8b5cf6;
}

.fg-node.is-for_each {
  border-left-color: #0ea5e9;
}

.fg-node.is-action_goal {
  border-left-color: #14b8a6;
}

.fg-node.is-robot_task {
  border-left-color: #10b981;
}

.fg-node.is-write_point {
  border-left-color: #ef4444;
}

.fg-node.is-wait_point {
  border-left-color: #f97316;
}

.fg-node.is-http {
  border-left-color: #06b6d4;
}

.fg-node.is-notify {
  border-left-color: #a855f7;
}

.fg-node.status-succeeded {
  background: #f0fdf4;
  border-color: #86efac;
}

.fg-node.status-running {
  background: #fffbeb;
  border-color: #fcd34d;
  box-shadow: 0 0 0 2px rgba(245, 158, 11, 0.2);
}

.fg-node.status-failed {
  background: #fff1f2;
  border-color: #fda4af;
}

.fg-node.status-cancelled {
  background: #f8fafc;
  border-color: #cbd5e1;
  opacity: 0.75;
}

.fg-node-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.fg-node-type {
  padding: 1px 5px;
  border-radius: 4px;
  background: var(--canvas, #f1f5f9);
  color: var(--ink-2, #475569);
  font-size: 10px;
  white-space: nowrap;
}

.fg-node-id {
  font-family: var(--font-mono, monospace);
  font-size: 10px;
  color: var(--ink-3, #94a3b8);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.fg-node-name {
  margin-top: 4px;
  font-size: 12px;
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.fg-node-status {
  margin-top: 2px;
  font-size: 10px;
  color: var(--ink-3, #94a3b8);
}

.fg-node-del {
  position: absolute;
  top: -8px;
  right: -8px;
  display: none;
  width: 18px;
  height: 18px;
  border: none;
  border-radius: 50%;
  background: #f43f5e;
  color: #fff;
  font-size: 12px;
  line-height: 1;
  cursor: pointer;
}

.fg-node:hover .fg-node-del,
.fg-node.is-selected .fg-node-del {
  display: block;
}

.fg-wrap :deep(.fg-handle) {
  width: 9px;
  height: 9px;
  border: 2px solid var(--panel, #fff);
  background: #94a3b8;
}

.fg-wrap :deep(.fg-handle.is-true),
.fg-wrap :deep(.fg-handle.is-branch) {
  background: #6366f1;
}

.fg-wrap :deep(.fg-handle.is-false) {
  background: #f59e0b;
}

.fg-wrap :deep(.fg-handle.is-fail) {
  background: #f43f5e;
}

.fg-wrap :deep(.fg-handle.is-else) {
  background: #f59e0b;
}

.fg-wrap :deep(.fg-edge-path) {
  stroke: #94a3b8;
  stroke-width: 1.6;
}

.fg-wrap :deep(.fg-edge-path.is-else),
.fg-wrap :deep(.fg-edge-path.is-true) {
  stroke: #f59e0b;
}

.fg-wrap :deep(.fg-edge-path.is-fail) {
  stroke: #f43f5e;
  stroke-dasharray: 5 4;
}

.fg-wrap :deep(.fg-edge-path.is-branch) {
  stroke: #6366f1;
  stroke-dasharray: 2 3;
}

.fg-wrap :deep(.fg-edge-path.is-join) {
  stroke: #cbd5e1;
  stroke-dasharray: 2 4;
}

.fg-wrap :deep(.fg-edge-path.is-selected) {
  stroke-width: 2.4;
  stroke: #3b82f6;
}

.fg-edge-label {
  padding: 1px 6px;
  border-radius: 8px;
  background: var(--panel, #fff);
  border: 1px solid var(--line, #e5e7eb);
  color: var(--ink-2, #475569);
  font-size: 10px;
  white-space: nowrap;
}

.fg-edge-label.is-fail {
  color: #e11d48;
  border-color: #fecdd3;
}

.fg-edge-label.is-else,
.fg-edge-label.is-true {
  color: #b45309;
  border-color: #fde68a;
}

.fg-edge-label.is-branch {
  color: #4f46e5;
  border-color: #c7d2fe;
}

.fg-edge-del {
  width: 20px;
  height: 20px;
  border: none;
  border-radius: 50%;
  background: #f43f5e;
  color: #fff;
  font-size: 13px;
  line-height: 1;
  cursor: pointer;
}
</style>
