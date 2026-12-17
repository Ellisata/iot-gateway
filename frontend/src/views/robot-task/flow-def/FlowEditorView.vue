<!--
// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors
-->

<!--
  流程定义编辑页（任务调度引擎）—— 新建与编辑共用，按路由是否带 id 区分。

  步骤列表按执行顺序编辑：每个步骤显式选择「成功后下一步」与「失败时执行」
  （指向任意步骤或结束）。失败分支步骤通常放在列表末尾，其「成功后下一步」
  选择「结束」即可，不会被串进主路径。

  步骤类型：robot_task（机器人任务）、write_point（点位下发）、delay（延时）、
  wait_point（等待点位条件，DNF）、script（goja 脚本 function run(ctx)）等。
  流程级可选声明互斥资源（resources + resourcePolicy）：执行前整体占用，
  结束/取消时释放。

  独立页面而非弹窗：编排带 DAG 画布和十余种步骤表单，需要完整页面空间；
  同时用路由离开守卫 + beforeunload 做未保存修改提示（弹窗点遮罩关闭会丢数据）。
-->
<template>
  <div ref="pageRef" class="iot-page fd-page">
    <header class="iot-head iot-enter">
      <div class="iot-head-main">
        <div class="iot-head-top">
          <button type="button" class="iot-back" @click="goBack">
            <el-icon><ArrowLeft /></el-icon>
            {{ t('flowDef.backToList') }}
          </button>
          <p class="iot-eyebrow">
            <span class="iot-eyebrow-dot" aria-hidden="true" />
            {{ t('menu.industrial') }}
          </p>
        </div>
        <div class="iot-title-row fd-title-row">
          <h1 class="iot-title">{{ isEdit ? t('flowDef.editTitle') : t('flowDef.addTitle') }}</h1>
          <span class="fd-status" :class="form.status === 1 ? 'is-on' : 'is-off'">
            <span class="fd-status-dot" aria-hidden="true" />
            {{ form.status === 1 ? t('common.enabled') : t('common.enableDisable.off') }}
          </span>
        </div>
        <p class="fd-head-sub">{{ t('flowDef.editorSubtitle') }}</p>
      </div>
      <div class="iot-head-aside">
        <div class="fd-meta">
          <div class="fd-meta-item">
            <span class="fd-meta-num">{{ form.steps.length }}</span>
            <span class="fd-meta-label">{{ t('flowDef.stepsUnit') }}</span>
          </div>
          <span v-if="isEdit" class="fd-version">v{{ defVersion }}</span>
        </div>
      </div>
    </header>

    <el-form ref="formRef" v-loading="loadingDef" :model="form" :rules="formRules"
      label-position="top" class="fd-form iot-enter" style="animation-delay: 60ms">
      <section class="fd-card">
        <header class="fd-card-head">
          <div class="fd-card-lead">
            <span class="fd-card-icon" aria-hidden="true">
              <el-icon><AdjustmentsHorizontal /></el-icon>
            </span>
            <div>
              <h3 class="fd-card-title">{{ t('flowDef.form.sectionBasic') }}</h3>
              <p class="fd-card-desc">{{ t('flowDef.form.sectionBasicDesc') }}</p>
            </div>
          </div>
          <div class="fd-enable">
            <span class="fd-enable-label">{{ t('common.status') }}</span>
            <el-switch v-model="form.status" :active-value="1" :inactive-value="0" />
          </div>
        </header>
        <div class="fd-card-body fd-grid">
          <el-form-item :label="t('flowDef.name')" prop="name">
            <el-input v-model="form.name" maxlength="64" show-word-limit
              :placeholder="t('flowDef.form.namePlaceholder')" />
          </el-form-item>
          <el-form-item :label="t('common.description')">
            <el-input v-model="form.description" maxlength="500" show-word-limit
              :placeholder="t('flowDef.form.descriptionPlaceholder')" />
          </el-form-item>
          <el-form-item :label="t('flowDef.form.resources')">
            <el-select v-model="form.resources" multiple filterable allow-create
              default-first-option :multiple-limit="MAX_RESOURCES" style="width: 100%"
              :placeholder="t('flowDef.form.resourcesPlaceholder')">
              <el-option v-for="r in resourceOptions" :key="r" :label="r" :value="r" />
            </el-select>
            <div class="fd-hint">{{ t('flowDef.form.resourcesHint') }}</div>
          </el-form-item>
          <el-form-item :label="t('flowDef.form.resourcePolicy')">
            <el-select v-model="form.resourcePolicy" style="width: 100%">
              <el-option :label="t('flowDef.form.resourcePolicyQueue')" value="queue" />
              <el-option :label="t('flowDef.form.resourcePolicyReject')" value="reject" />
            </el-select>
          </el-form-item>
        </div>
      </section>

      <section class="fd-card">
        <header class="fd-card-head">
          <div class="fd-card-lead">
            <span class="fd-card-icon" aria-hidden="true">
              <el-icon><Sitemap /></el-icon>
            </span>
            <div>
              <h3 class="fd-card-title">
                {{ t('flowDef.form.sectionSteps') }}
                <span class="fd-card-count">{{ form.steps.length }}</span>
              </h3>
              <p class="fd-card-desc">{{ t('flowDef.form.sectionStepsDesc') }}</p>
            </div>
          </div>
          <div class="fd-head-actions">
            <el-radio-group v-model="editorMode" size="small" class="fd-view-toggle">
              <el-radio-button value="list">
                <el-icon><LayoutList /></el-icon>
                {{ t('flowDef.form.viewList') }}
              </el-radio-button>
              <el-radio-button value="canvas">
                <el-icon><Sitemap /></el-icon>
                {{ t('flowDef.form.viewCanvas') }}
              </el-radio-button>
            </el-radio-group>
            <el-button type="primary" :icon="Plus"
              :disabled="form.steps.length >= MAX_STEPS" @click="addStep">
              {{ t('flowDef.form.addStep') }}
            </el-button>
          </div>
        </header>
        <div class="fd-card-body">
          <div v-if="editorMode === 'canvas'" class="fd-canvas-box">
            <FlowGraphCanvas
              canvas-id="flowDefCanvas"
              :graph-nodes="graphNodes"
              :selected-id="selectedStepId"
              editable
              height="520px"
              @select="selectStep"
              @connect="handleCanvasConnect"
              @delete-edge="handleCanvasDeleteEdge"
              @delete-node="removeStepById"
            />
            <div class="fd-hint fd-canvas-hint">
              <el-icon><InfoCircle /></el-icon>
              <span>{{ selectedStepId ? t('flowDef.form.canvasHint') : t('flowDef.form.canvasSelectHint') }}</span>
            </div>
          </div>
          <div v-for="{ step, idx } in visibleSteps" :key="step.id"
            class="fd-step" :class="[`is-type-${step.type}`, { 'is-collapsed': isCollapsed(step.id) }]">
            <header class="fd-step-head">
              <div class="fd-step-title">
                <span class="fd-step-no" aria-hidden="true">{{ String(idx + 1).padStart(2, '0') }}</span>
                <span class="fd-step-icon" aria-hidden="true">
                  <el-icon><component :is="typeIcon(step.type)" /></el-icon>
                </span>
                <div class="fd-step-meta">
                  <span class="fd-step-name" :title="step.name || step.id">
                    {{ step.name || typeLabel(step.type) }}
                  </span>
                  <span class="fd-step-sub">
                    <span class="fd-step-id">{{ step.id }}</span>
                    <span class="fd-step-type">{{ typeLabel(step.type) }}</span>
                  </span>
                </div>
              </div>
              <div class="fd-step-tools">
                <template v-if="editorMode === 'list'">
                  <el-tooltip :content="t('flowDef.form.moveUp')" placement="top">
                    <el-button class="fd-tool-btn" text circle size="small" :icon="ArrowUp"
                      :disabled="idx === 0" :aria-label="t('flowDef.form.moveUp')"
                      @click="moveStep(idx, -1)" />
                  </el-tooltip>
                  <el-tooltip :content="t('flowDef.form.moveDown')" placement="top">
                    <el-button class="fd-tool-btn" text circle size="small" :icon="ArrowDown"
                      :disabled="idx === form.steps.length - 1" :aria-label="t('flowDef.form.moveDown')"
                      @click="moveStep(idx, 1)" />
                  </el-tooltip>
                  <span class="fd-tool-sep" aria-hidden="true" />
                  <el-tooltip
                    :content="isCollapsed(step.id) ? t('flowDef.form.expand') : t('flowDef.form.collapse')"
                    placement="top">
                    <el-button class="fd-tool-btn" text circle size="small"
                      :icon="isCollapsed(step.id) ? ChevronDown : ChevronUp"
                      :aria-label="isCollapsed(step.id) ? t('flowDef.form.expand') : t('flowDef.form.collapse')"
                      @click="toggleCollapse(step.id)" />
                  </el-tooltip>
                  <span class="fd-tool-sep" aria-hidden="true" />
                </template>
                <el-tooltip :content="t('flowDef.form.removeStep')" placement="top">
                  <el-button class="fd-tool-btn is-danger" text circle size="small" :icon="Delete"
                    :disabled="form.steps.length <= 1" :aria-label="t('flowDef.form.removeStep')"
                    @click="removeStep(idx)" />
                </el-tooltip>
              </div>
            </header>

            <div v-show="!isCollapsed(step.id)" class="fd-step-body">
            <div class="fd-grid">
              <el-form-item :label="t('flowDef.form.stepName')">
                <el-input v-model="step.name" maxlength="64"
                  :placeholder="t('flowDef.form.stepNamePlaceholder')" />
              </el-form-item>
              <el-form-item :label="t('flowDef.form.stepType')">
                <el-select v-model="step.type" style="width: 100%" @change="onTypeChange(step)">
                  <el-option :label="t('flowDef.stepType.robot_task')" value="robot_task" />
                  <el-option :label="t('flowDef.stepType.write_point')" value="write_point" />
                  <el-option :label="t('flowDef.stepType.delay')" value="delay" />
                  <el-option :label="t('flowDef.stepType.wait_point')" value="wait_point" />
                  <el-option :label="t('flowDef.stepType.script')" value="script" />
                  <el-option :label="t('flowDef.stepType.sub_flow')" value="sub_flow" />
                  <el-option :label="t('flowDef.stepType.http')" value="http" />
                  <el-option :label="t('flowDef.stepType.notify')" value="notify" />
                  <el-option :label="t('flowDef.stepType.fork')" value="fork" />
                  <el-option :label="t('flowDef.stepType.join')" value="join" />
                  <el-option :label="t('flowDef.stepType.for_each')" value="for_each" />
                  <el-option :label="t('flowDef.stepType.action_goal')" value="action_goal" />
                  <el-option :label="t('flowDef.stepType.condition')" value="condition" />
                </el-select>
              </el-form-item>
            </div>

            <!-- robot_task -->
            <template v-if="step.type === 'robot_task'">
              <el-form-item :label="t('flowDef.form.taskDef')" required>
                <el-select v-model="step.taskDefId" filterable style="width: 100%"
                  :placeholder="t('flowDef.form.taskDefPlaceholder')">
                  <el-option v-for="d in taskDefs" :key="d.id" :label="d.taskName" :value="d.id" />
                </el-select>
                <div class="fd-hint">{{ t('flowDef.form.taskDefHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('flowDef.form.robotGoal')">
                <el-input v-model="step.goalText" type="textarea" :rows="3" class="fd-script-input"
                  spellcheck="false" :placeholder="t('flowDef.form.robotGoalPlaceholder')" />
                <div class="fd-hint">{{ t('flowDef.form.robotGoalHint') }}</div>
              </el-form-item>
            </template>

            <!-- write_point -->
            <template v-else-if="step.type === 'write_point'">
              <el-form-item :label="t('flowDef.form.device')" required>
                <el-select v-model="step.deviceId" filterable style="width: 100%"
                  :placeholder="t('flowDef.form.devicePlaceholder')" @change="onDeviceChange(step)">
                  <el-option v-for="d in devices" :key="d.id" :label="deviceLabel(d)" :value="d.id" />
                </el-select>
              </el-form-item>
              <div class="fd-items">
                <div class="fd-items-head">
                  <span>{{ t('flowDef.form.items') }}</span>
                  <el-button type="primary" link size="small" :icon="Plus"
                    :disabled="!step.deviceId" @click="addItem(step)">
                    {{ t('flowDef.form.addItem') }}
                  </el-button>
                </div>
                <div v-for="(item, ii) in step.items" :key="ii" class="fd-item-row">
                  <el-select v-model="item.deviceAddressId" filterable style="flex: 1"
                    :placeholder="t('flowDef.form.itemAddressPlaceholder')" :disabled="!step.deviceId">
                    <el-option v-for="a in writableOptions(step.deviceId)" :key="a.id"
                      :label="addressLabel(a)" :value="a.id" />
                  </el-select>
                  <el-input v-model="item.value" style="width: 140px"
                    :placeholder="t('flowDef.form.itemValuePlaceholder')" />
                  <el-button type="danger" link size="small" :icon="Delete"
                    :disabled="step.items.length <= 1" :aria-label="t('flowDef.form.removeItem')"
                    @click="step.items.splice(ii, 1)" />
                </div>
                <div class="fd-hint">{{ t('flowDef.form.itemsHint') }}</div>
              </div>
            </template>

            <!-- delay -->
            <template v-else-if="step.type === 'delay'">
              <el-form-item :label="t('flowDef.form.durationMs')" required>
                <el-input-number v-model="step.durationMs" :min="1" :max="86400000" :step="1000"
                  controls-position="right" />
                <span class="fd-unit">{{ t('flowDef.form.msUnit') }}</span>
              </el-form-item>
            </template>

            <!-- wait_point -->
            <template v-else-if="step.type === 'wait_point'">
              <div class="fd-wait">
                <div class="fd-items-head">
                  <span>{{ t('flowDef.form.waitConditions') }}</span>
                  <el-button type="primary" link size="small" :icon="Plus" @click="addWaitGroup(step)">
                    {{ t('flowDef.form.addGroup') }}
                  </el-button>
                </div>
                <div v-for="(group, gi) in step.groups" :key="'g' + gi" class="fd-wait-group">
                  <div class="fd-wait-group-head">
                    <span>{{ t('flowDef.form.groupLabel', { n: gi + 1 }) }}</span>
                    <el-button type="danger" link size="small" :icon="Delete"
                      :aria-label="t('flowDef.form.removeGroup')"
                      :disabled="step.groups.length <= 1" @click="removeWaitGroup(step, gi)" />
                  </div>
                  <div v-for="(cond, ci) in group.conditions" :key="'c' + gi + '-' + ci" class="fd-wait-row">
                    <el-select v-model="cond.deviceId" filterable size="small" style="width: 140px"
                      :placeholder="t('flowDef.form.waitDevice')" @change="onWaitDeviceChange(cond)">
                      <el-option v-for="d in devices" :key="d.id" :label="deviceLabel(d)" :value="d.id" />
                    </el-select>
                    <el-select v-model="cond.addressId" filterable size="small" style="flex: 1; min-width: 120px"
                      :placeholder="t('flowDef.form.waitAddress')" :disabled="!cond.deviceId"
                      @change="onWaitAddressChange(cond)">
                      <el-option v-for="a in readableOptions(cond.deviceId)" :key="a.id"
                        :label="addressLabel(a)" :value="a.id" />
                    </el-select>
                    <el-select v-model="cond.op" size="small" style="width: 110px"
                      :placeholder="t('flowDef.form.waitOp')" :disabled="!cond.addressId"
                      @change="onWaitOperatorChange(cond)">
                      <el-option v-for="op in operatorsFor(cond)" :key="op" :label="opLabel(op)" :value="op" />
                    </el-select>
                    <template v-if="cond.op === 'range'">
                      <el-input v-model="cond.values[0]" size="small" style="width: 84px"
                        :placeholder="t('flowDef.form.rangeMin')" />
                      <el-input v-model="cond.values[1]" size="small" style="width: 84px"
                        :placeholder="t('flowDef.form.rangeMax')" />
                    </template>
                    <el-select v-else-if="cond.op === 'in'" v-model="cond.valuesText" multiple filterable
                      allow-create default-first-option size="small" style="flex: 1; min-width: 120px"
                      :placeholder="t('flowDef.form.inPlaceholder')" />
                    <el-select v-else-if="cond.kind === 'bool'" v-model="cond.values[0]" size="small"
                      style="width: 100px" :disabled="!cond.op">
                      <el-option label="1 / true" value="1" />
                      <el-option label="0 / false" value="0" />
                    </el-select>
                    <el-input v-else v-model="cond.values[0]" size="small" style="width: 100px"
                      :placeholder="t('flowDef.form.waitValue')" :disabled="!cond.op" />
                    <el-button type="danger" link size="small" :icon="Delete"
                      :aria-label="t('flowDef.form.removeCondition')"
                      :disabled="group.conditions.length <= 1" @click="removeWaitCondition(step, gi, ci)" />
                  </div>
                  <el-button type="primary" link size="small" :icon="Plus" @click="addWaitCondition(step, gi)">
                    {{ t('flowDef.form.addCondition') }}
                  </el-button>
                </div>
                <div class="fd-hint">{{ t('flowDef.form.waitHint') }}</div>
              </div>
            </template>

            <!-- script -->
            <template v-else-if="step.type === 'script'">
              <el-form-item :label="t('flowDef.form.script')" required>
                <el-input v-model="step.script" type="textarea" :rows="7" class="fd-script-input"
                  spellcheck="false" :placeholder="t('flowDef.form.scriptPlaceholder')" />
                <div class="fd-hint">{{ t('flowDef.form.scriptHint') }}</div>
              </el-form-item>
            </template>

            <!-- sub_flow -->
            <template v-else-if="step.type === 'sub_flow'">
              <el-form-item :label="t('flowDef.form.subFlow')" required>
                <el-select v-model="step.subFlowId" filterable style="width: 100%"
                  :placeholder="t('flowDef.form.subFlowPlaceholder')">
                  <el-option v-for="f in subFlowOptions" :key="f.id"
                    :label="f.name" :value="f.id" />
                </el-select>
                <div class="fd-hint">{{ t('flowDef.form.subFlowHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('flowDef.form.subFlowParams')">
                <el-input v-model="step.subFlowParamsText" type="textarea" :rows="3"
                  class="fd-script-input" spellcheck="false"
                  :placeholder="t('flowDef.form.subFlowParamsPlaceholder')" />
                <div class="fd-hint">{{ t('flowDef.form.subFlowParamsHint') }}</div>
              </el-form-item>
              <el-form-item>
                <el-checkbox v-model="step.subFlowWait">
                  {{ t('flowDef.form.subFlowWait') }}
                </el-checkbox>
                <div class="fd-hint">{{ t('flowDef.form.subFlowWaitHint') }}</div>
              </el-form-item>
            </template>

            <!-- http -->
            <template v-else-if="step.type === 'http'">
              <div class="fd-grid">
                <el-form-item :label="t('flowDef.form.httpMethod')" required>
                  <el-select v-model="step.httpMethod" style="width: 100%">
                    <el-option v-for="m in HTTP_METHODS" :key="m" :label="m" :value="m" />
                  </el-select>
                </el-form-item>
                <el-form-item :label="t('flowDef.form.httpSuccessStatus')">
                  <el-input v-model="step.httpSuccessStatus"
                    :placeholder="t('flowDef.form.httpSuccessStatusPlaceholder')" />
                  <div class="fd-hint">{{ t('flowDef.form.httpSuccessStatusHint') }}</div>
                </el-form-item>
              </div>
              <el-form-item :label="t('flowDef.form.httpUrl')" required>
                <el-input v-model="step.httpUrl" class="fd-script-input"
                  :placeholder="t('flowDef.form.httpUrlPlaceholder')" />
              </el-form-item>
              <div class="fd-items">
                <div class="fd-items-head">
                  <span>{{ t('flowDef.form.httpHeaders') }}</span>
                  <el-button type="primary" link size="small" :icon="Plus" @click="addHeader(step)">
                    {{ t('flowDef.form.addHeader') }}
                  </el-button>
                </div>
                <div v-for="(h, hi) in step.httpHeaders" :key="'h' + hi" class="fd-item-row">
                  <el-input v-model="h.key" style="width: 190px"
                    :placeholder="t('flowDef.form.httpHeaderKey')" />
                  <el-input v-model="h.value" style="flex: 1"
                    :placeholder="t('flowDef.form.httpHeaderValue')" />
                  <el-button type="danger" link size="small" :icon="Delete"
                    :aria-label="t('flowDef.form.removeHeader')"
                    @click="step.httpHeaders.splice(hi, 1)" />
                </div>
              </div>
              <el-form-item :label="t('flowDef.form.httpBody')">
                <el-input v-model="step.httpBody" type="textarea" :rows="4" class="fd-script-input"
                  spellcheck="false" :placeholder="t('flowDef.form.httpBodyPlaceholder')" />
              </el-form-item>
              <div class="fd-hint">{{ t('flowDef.form.templateHint') }}</div>
            </template>

            <!-- notify -->
            <template v-else-if="step.type === 'notify'">
              <el-form-item :label="t('flowDef.form.notifyWebhook')">
                <el-select v-model="step.notifyWebhookId" style="width: 100%"
                  :placeholder="t('flowDef.form.notifyWebhookAll')">
                  <el-option :label="t('flowDef.form.notifyWebhookAll')" value="" />
                  <el-option v-for="w in webhookOptions" :key="w.id"
                    :label="w.name" :value="w.id" />
                </el-select>
                <div class="fd-hint">{{ t('flowDef.form.notifyWebhookHint') }}</div>
              </el-form-item>
              <div class="fd-grid">
                <el-form-item :label="t('flowDef.form.notifyTitle')">
                  <el-input v-model="step.notifyTitle" maxlength="128"
                    :placeholder="t('flowDef.form.notifyTitlePlaceholder')" />
                </el-form-item>
                <el-form-item :label="t('flowDef.form.notifyLevel')">
                  <el-input v-model="step.notifyLevel" maxlength="32"
                    :placeholder="t('flowDef.form.notifyLevelPlaceholder')" />
                </el-form-item>
              </div>
              <el-form-item :label="t('flowDef.form.notifyContent')" required>
                <el-input v-model="step.notifyContent" type="textarea" :rows="3"
                  spellcheck="false" :placeholder="t('flowDef.form.notifyContentPlaceholder')" />
              </el-form-item>
              <div class="fd-hint">{{ t('flowDef.form.templateHint') }}</div>
            </template>

            <!-- condition -->
            <template v-else-if="step.type === 'condition'">
              <el-form-item :label="t('flowDef.form.conditionExpr')" required>
                <el-input v-model="step.conditionExpr" type="textarea" :rows="2" class="fd-script-input"
                  spellcheck="false" :placeholder="t('flowDef.form.conditionExprPlaceholder')" />
                <div class="fd-hint">{{ t('flowDef.form.conditionExprHint') }}</div>
              </el-form-item>
              <div class="fd-grid">
                <el-form-item :label="t('flowDef.form.conditionTrueNext')">
                  <el-select v-model="step.next" style="width: 100%">
                    <el-option :label="t('flowDef.form.end')" value="" />
                    <el-option v-for="o in otherSteps(step)" :key="o.id"
                      :label="`${o.id}${o.name ? ' · ' + o.name : ''}`" :value="o.id" />
                  </el-select>
                </el-form-item>
                <el-form-item :label="t('flowDef.form.conditionFalseNext')">
                  <el-select v-model="step.elseNext" style="width: 100%">
                    <el-option :label="t('flowDef.form.end')" value="" />
                    <el-option v-for="o in otherSteps(step)" :key="o.id"
                      :label="`${o.id}${o.name ? ' · ' + o.name : ''}`" :value="o.id" />
                  </el-select>
                </el-form-item>
              </div>
            </template>

            <!-- fork -->
            <template v-if="step.type === 'fork'">
              <div class="fd-items">
                <div class="fd-items-head">
                  <span>{{ t('flowDef.form.forkBranches') }}</span>
                  <el-button type="primary" link size="small" :icon="Plus"
                    :disabled="step.forkBranches.length >= 8" @click="addForkBranch(step)">
                    {{ t('flowDef.form.addBranch') }}
                  </el-button>
                </div>
                <div v-for="(b, bi) in step.forkBranches" :key="'fb' + bi" class="fd-item-row">
                  <span class="fd-branch-no">{{ bi + 1 }}</span>
                  <el-select v-model="step.forkBranches[bi]" filterable style="flex: 1"
                    :placeholder="t('flowDef.form.branchStartPlaceholder')">
                    <el-option v-for="o in branchStartSteps(step)" :key="o.id"
                      :label="`${o.id}${o.name ? ' · ' + o.name : ''}`" :value="o.id" />
                  </el-select>
                  <el-button type="danger" link size="small" :icon="Delete"
                    :aria-label="t('flowDef.form.removeBranch')"
                    :disabled="step.forkBranches.length <= 1"
                    @click="step.forkBranches.splice(bi, 1)" />
                </div>
                <div class="fd-hint">{{ t('flowDef.form.forkHint') }}</div>
              </div>
              <el-form-item :label="t('flowDef.form.forkJoin')" required>
                <el-select v-model="step.forkJoin" style="width: 100%"
                  :placeholder="t('flowDef.form.forkJoinPlaceholder')">
                  <el-option v-for="o in joinSteps(step)" :key="o.id"
                    :label="`${o.id}${o.name ? ' · ' + o.name : ''}`" :value="o.id" />
                </el-select>
                <div class="fd-hint">{{ t('flowDef.form.forkJoinHint') }}</div>
              </el-form-item>
            </template>

            <!-- join -->
            <template v-else-if="step.type === 'join'">
              <div class="fd-grid">
                <el-form-item :label="t('flowDef.form.joinFork')" required>
                  <el-select v-model="step.joinForkId" style="width: 100%"
                    :placeholder="t('flowDef.form.joinForkPlaceholder')">
                    <el-option v-for="o in forkSteps(step)" :key="o.id"
                      :label="`${o.id}${o.name ? ' · ' + o.name : ''}`" :value="o.id" />
                  </el-select>
                </el-form-item>
                <el-form-item :label="t('flowDef.form.joinMode')">
                  <el-select v-model="step.joinMode" style="width: 100%">
                    <el-option :label="t('flowDef.form.joinModeAll')" value="all" />
                    <el-option :label="t('flowDef.form.joinModeAny')" value="any" />
                  </el-select>
                </el-form-item>
              </div>
              <div class="fd-hint">{{ t('flowDef.form.joinHint') }}</div>
            </template>

            <!-- for_each -->
            <template v-else-if="step.type === 'for_each'">
              <el-form-item :label="t('flowDef.form.forEachFlow')" required>
                <el-select v-model="step.foreachFlowId" filterable style="width: 100%"
                  :placeholder="t('flowDef.form.forEachFlowPlaceholder')">
                  <el-option v-for="f in subFlowOptions" :key="f.id" :label="f.name" :value="f.id" />
                </el-select>
                <div class="fd-hint">{{ t('flowDef.form.forEachFlowHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('flowDef.form.forEachItems')" required>
                <el-input v-model="step.foreachItemsText" type="textarea" :rows="3"
                  class="fd-script-input" spellcheck="false"
                  :placeholder="t('flowDef.form.forEachItemsPlaceholder')" />
                <div class="fd-hint">{{ t('flowDef.form.forEachItemsHint') }}</div>
              </el-form-item>
              <el-form-item :label="t('flowDef.form.forEachParams')">
                <el-input v-model="step.foreachParamsText" type="textarea" :rows="3"
                  class="fd-script-input" spellcheck="false"
                  :placeholder="t('flowDef.form.forEachParamsPlaceholder')" />
                <div class="fd-hint">{{ t('flowDef.form.forEachParamsHint') }}</div>
              </el-form-item>
              <div class="fd-grid">
                <el-form-item :label="t('flowDef.form.forEachParallel')">
                  <el-input-number v-model="step.foreachParallel" :min="1" :max="8"
                    controls-position="right" />
                </el-form-item>
                <el-form-item>
                  <el-checkbox v-model="step.foreachContinueOnError">
                    {{ t('flowDef.form.forEachContinueOnError') }}
                  </el-checkbox>
                </el-form-item>
              </div>
            </template>

            <!-- action_goal -->
            <template v-else-if="step.type === 'action_goal'">
              <div class="fd-grid">
                <el-form-item :label="t('flowDef.form.actionDevice')" required>
                  <el-select v-model="step.actionGoalDeviceId" filterable style="width: 100%"
                    :placeholder="t('flowDef.form.actionDevicePlaceholder')">
                    <el-option v-for="d in devices" :key="d.id" :label="deviceLabel(d)" :value="d.id" />
                  </el-select>
                </el-form-item>
                <el-form-item :label="t('flowDef.form.actionName')" required>
                  <el-input v-model="step.actionGoalActionName" maxlength="128"
                    :placeholder="t('flowDef.form.actionNamePlaceholder')" />
                </el-form-item>
              </div>
              <el-form-item :label="t('flowDef.form.actionGoal')">
                <el-input v-model="step.actionGoalGoalText" type="textarea" :rows="3"
                  class="fd-script-input" spellcheck="false"
                  :placeholder="t('flowDef.form.actionGoalPlaceholder')" />
                <div class="fd-hint">{{ t('flowDef.form.actionGoalHint') }}</div>
              </el-form-item>
              <div class="fd-grid">
                <el-form-item :label="t('flowDef.form.actionTaskTimeout')">
                  <el-input-number v-model="step.actionGoalTaskTimeoutMs" :min="0" :max="86400000"
                    :step="1000" controls-position="right" />
                  <span class="fd-unit">{{ t('flowDef.form.msUnit') }}</span>
                </el-form-item>
                <el-form-item :label="t('flowDef.form.actionCancelAddress')">
                  <el-input v-model="step.actionGoalCancelAddressId" maxlength="64" />
                </el-form-item>
              </div>
            </template>

            <div class="fd-route">
              <div class="fd-grid">
                <el-form-item :label="t('flowDef.form.timeoutMs')">
                  <el-input-number v-model="step.timeoutMs" :min="0" :max="86400000" :step="1000"
                    controls-position="right" />
                  <span class="fd-unit">{{ t('flowDef.form.msUnit') }}</span>
                  <div class="fd-hint">{{ t('flowDef.form.timeoutHint') }}</div>
                </el-form-item>
                <el-form-item v-if="step.type !== 'condition'" :label="t('flowDef.form.next')">
                  <el-select v-model="step.next" style="width: 100%" :disabled="step.type === 'fork'">
                    <el-option :label="t('flowDef.form.end')" value="" />
                    <el-option v-for="o in otherSteps(step)" :key="o.id"
                      :label="`${o.id}${o.name ? ' · ' + o.name : ''}`" :value="o.id" />
                  </el-select>
                </el-form-item>
                <el-form-item :label="t('flowDef.form.onFailure')">
                  <el-select v-model="step.onFailure" style="width: 100%">
                    <el-option :label="t('flowDef.form.noFailureBranch')" value="" />
                    <el-option v-for="o in otherSteps(step)" :key="o.id"
                      :label="`${o.id}${o.name ? ' · ' + o.name : ''}`" :value="o.id" />
                  </el-select>
                </el-form-item>
              </div>
            </div>
            </div>
          </div>
        </div>
      </section>
    </el-form>

    <div class="fd-action-bar iot-enter">
      <div class="fd-action-lead">
        <el-icon class="fd-action-icon"><InfoCircle /></el-icon>
        <span class="fd-footer-hint">{{ t('flowDef.form.footerHint') }}</span>
      </div>
      <div class="fd-action-btns">
        <el-button @click="goBack">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :icon="Check" :loading="submitting" @click="handleSubmit">
          {{ t('common.save') }}
        </el-button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  IconAdjustmentsHorizontal as AdjustmentsHorizontal,
  IconArrowDown as ArrowDown,
  IconArrowLeft as ArrowLeft,
  IconArrowUp as ArrowUp,
  IconBell as Bell,
  IconCheck as Check,
  IconChevronDown as ChevronDown,
  IconChevronUp as ChevronUp,
  IconClock as Clock,
  IconCode as Code,
  IconGitBranch as GitBranch,
  IconGitFork as GitFork,
  IconGitMerge as GitMerge,
  IconHourglass as Hourglass,
  IconInfoCircle as InfoCircle,
  IconLayoutList as LayoutList,
  IconPlus as Plus,
  IconRepeat as Repeat,
  IconRobot as Robot,
  IconSitemap as Sitemap,
  IconSubtask as Subtask,
  IconTargetArrow as TargetArrow,
  IconTrash as Delete,
  IconWorld as World,
  IconWriting as Writing,
} from '@tabler/icons-vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import {
  createFlowDef,
  getFlowDef,
  getFlowResourceOptions,
  pageFlowDefs,
  updateFlowDef,
} from '@/api/modules/flow'
import { getWebhookList } from '@/api/modules/alarmWebhook'
import { pageRobotTaskDefs } from '@/api/modules/robotTask'
import { getDeviceObjectList } from '@/api/modules/deviceObject'
import { getDeviceAddressList } from '@/api/modules/deviceAddress'
import { getDataTypes } from '@/api/modules/protocol'
import FlowGraphCanvas from '@/components/flow/FlowGraphCanvas.vue'

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const editingId = computed(() => route.params.id || '')
const isEdit = computed(() => !!editingId.value)
const defVersion = ref(1)
const loadingDef = ref(false)

// sub_flow 可选目标：启用的其他流程（编辑时排除自身）。
const subFlowOptions = computed(() => {
  const selfId = editingId.value
  return flowOptions.value.filter((f) => f.id !== selfId)
})

const DEFAULT_SCRIPT = 'function run(ctx) {\n  return {};\n}'
const HTTP_METHODS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD']
// 与后端 flowengine 上限保持一致，避免超出后保存才被拒。
const MAX_STEPS = 50
const MAX_RESOURCES = 10

const OPERATORS_BY_KIND = {
  int: ['range', 'gt', 'ge', 'lt', 'le', 'eq', 'ne'],
  uint: ['range', 'gt', 'ge', 'lt', 'le', 'eq', 'ne'],
  float: ['range', 'gt', 'ge', 'lt', 'le', 'eq', 'ne'],
  bool: ['eq', 'ne'],
  string: ['eq', 'ne', 'in'],
}

const OP_LABEL_KEYS = {
  range: 'triggerRule.opRange',
  gt: 'triggerRule.opGt',
  ge: 'triggerRule.opGe',
  lt: 'triggerRule.opLt',
  le: 'triggerRule.opLe',
  eq: 'triggerRule.opEq',
  ne: 'triggerRule.opNe',
  in: 'triggerRule.opIn',
}

const formRef = ref(null)
const pageRef = ref(null)
const submitting = ref(false)
// 步骤编辑视图：list 列表表单 / canvas DAG 画布（画布下方显示选中步骤的属性）
const editorMode = ref('list')
const selectedStepId = ref('')
const devices = ref([])
const taskDefs = ref([])
const resourceOptions = ref([])
const flowOptions = ref([])
const webhookOptions = ref([])
const addressCache = reactive({})
const kindCache = reactive({})
// 进行中的请求去重：多个步骤引用同一设备/协议时只发一次请求。
const addressPending = new Map()
const kindPending = new Map()

const form = reactive({
  name: '',
  description: '',
  status: 1,
  resources: [],
  resourcePolicy: 'queue',
  steps: [],
})

const formRules = {
  name: [{ required: true, message: () => t('flowDef.form.nameRequired'), trigger: 'blur' }],
}

function typeLabel(type) {
  return t(`flowDef.stepType.${type}`)
}

// 步骤类型图标：与画布节点左侧色条一一对应，列表模式下靠图标 + 色彩快速辨认类型。
const TYPE_ICONS = {
  robot_task: Robot,
  write_point: Writing,
  delay: Clock,
  wait_point: Hourglass,
  script: Code,
  sub_flow: Subtask,
  http: World,
  notify: Bell,
  fork: GitFork,
  join: GitMerge,
  for_each: Repeat,
  action_goal: TargetArrow,
  condition: GitBranch,
}

function typeIcon(type) {
  return TYPE_ICONS[type] || Sitemap
}

// 步骤卡片折叠状态（按步骤 id 记录）。仅列表视图生效：画布视图本来就只渲染选中步骤。
const collapsedMap = reactive({})

function isCollapsed(id) {
  return editorMode.value === 'list' && !!collapsedMap[id]
}

function toggleCollapse(id) {
  collapsedMap[id] = !collapsedMap[id]
}

function expandAllSteps() {
  for (const key of Object.keys(collapsedMap)) delete collapsedMap[key]
}

// 调整步骤在列表中的展示顺序（步骤间以 id 引用，顺序不影响流转关系）。
function moveStep(idx, delta) {
  const target = idx + delta
  if (target < 0 || target >= form.steps.length) return
  const steps = form.steps
  ;[steps[idx], steps[target]] = [steps[target], steps[idx]]
}

function deviceLabel(dev) {
  if (!dev) return ''
  return dev.code ? `${dev.name} (${dev.code})` : dev.name
}

function addressLabel(a) {
  return a.label && a.name ? `${a.label}（${a.name}）` : (a.label || a.name)
}

function addressOptions(deviceId) {
  return deviceId ? addressCache[deviceId] || [] : []
}

function writableOptions(deviceId) {
  return addressOptions(deviceId).filter((a) => /W/i.test(a.rwPermission || ''))
}

function readableOptions(deviceId) {
  return addressOptions(deviceId).filter((a) => /R/i.test(a.rwPermission || ''))
}

// 逐页拉全分页接口（后端单页上限 100）；最多翻 maxPages 页防止异常分页拖死。
async function fetchAllRecords(fetcher, params = {}, maxPages = 20) {
  const size = 100
  const first = await fetcher({ ...params, page: 1, size })
  const records = [...(first?.records ?? [])]
  const total = Number(first?.total ?? records.length)
  const pages = Math.min(Math.ceil(total / size), maxPages)
  if (pages <= 1 || records.length < size) return records
  const rest = await Promise.all(
    Array.from({ length: pages - 1 }, (_, i) => fetcher({ ...params, page: i + 2, size })),
  )
  for (const res of rest) records.push(...(res?.records ?? []))
  return records
}

async function ensureAddresses(deviceId) {
  if (!deviceId || addressCache[deviceId]) return
  let pending = addressPending.get(deviceId)
  if (!pending) {
    pending = (async () => {
      try {
        const records = await fetchAllRecords(getDeviceAddressList, { deviceObjectId: deviceId })
        addressCache[deviceId] = records.filter((a) => a.status === 1)
        await ensureKindMap(deviceId)
      } catch {
        delete addressCache[deviceId]
      } finally {
        addressPending.delete(deviceId)
      }
    })()
    addressPending.set(deviceId, pending)
  }
  await pending
}

async function ensureKindMap(deviceId) {
  const dev = devices.value.find((d) => d.id === deviceId)
  const protocolName = dev?.protocolName
  if (!protocolName || kindCache[protocolName]) return
  let pending = kindPending.get(protocolName)
  if (!pending) {
    pending = (async () => {
      try {
        const data = await getDataTypes(protocolName)
        kindCache[protocolName] = data?.kindByType ?? {}
      } catch {
        kindCache[protocolName] = {}
      } finally {
        kindPending.delete(protocolName)
      }
    })()
    kindPending.set(protocolName, pending)
  }
  await pending
}

function kindOf(deviceId, address) {
  const dev = devices.value.find((d) => d.id === deviceId)
  const map = kindCache[dev?.protocolName] || {}
  return map[address?.commonDataType] || address?.kind || ''
}

function ensureDeviceOption(meta) {
  if (!meta?.deviceId || devices.value.some((d) => d.id === meta.deviceId)) return
  devices.value.push({
    id: meta.deviceId,
    name: meta.deviceName || meta.deviceId,
    protocolName: meta.protocolName || '',
    status: 1,
  })
}

function ensureAddressOption(meta) {
  if (!meta?.deviceId || !meta?.id) return
  const list = addressCache[meta.deviceId] || (addressCache[meta.deviceId] = [])
  if (list.some((a) => a.id === meta.id)) return
  list.push({
    id: meta.id,
    label: meta.label,
    name: meta.name,
    commonDataType: meta.dataType,
    kind: meta.kind,
    rwPermission: meta.rwPermission,
  })
  if (!kindCache[meta.protocolName] && meta.kind) {
    kindCache[meta.protocolName] = { [meta.dataType]: meta.kind }
  }
}

function opLabel(op) {
  return OP_LABEL_KEYS[op] ? t(OP_LABEL_KEYS[op]) : op
}

function operatorsFor(cond) {
  return OPERATORS_BY_KIND[cond.kind] || []
}

async function loadOptions() {
  // 各选项互不依赖：任一项失败只影响自己，不拖垮其余选项。
  const [devRes, defRes, resOpts, flowRes, whRes] = await Promise.allSettled([
    fetchAllRecords(getDeviceObjectList),
    fetchAllRecords(pageRobotTaskDefs),
    getFlowResourceOptions(),
    fetchAllRecords(pageFlowDefs, { status: 1 }),
    fetchAllRecords(getWebhookList, { status: 1 }),
  ])
  devices.value = (devRes.status === 'fulfilled' ? devRes.value : []).filter((d) => d.status === 1)
  taskDefs.value = defRes.status === 'fulfilled' ? defRes.value : []
  resourceOptions.value = resOpts.status === 'fulfilled' && Array.isArray(resOpts.value) ? resOpts.value : []
  flowOptions.value = flowRes.status === 'fulfilled' ? flowRes.value : []
  webhookOptions.value = whRes.status === 'fulfilled' ? whRes.value : []
}

function nextStepId() {
  let max = 0
  for (const s of form.steps) {
    const m = /^s(\d+)$/.exec(s.id)
    if (m) max = Math.max(max, Number(m[1]))
  }
  return `s${max + 1}`
}

function newWaitCondition() {
  return { deviceId: '', addressId: '', kind: '', op: '', values: [''], valuesText: [] }
}

function newWaitGroup() {
  return { conditions: [newWaitCondition()] }
}

function newStep(id) {
  return {
    id,
    name: '',
    type: 'robot_task',
    taskDefId: '',
    deviceId: '',
    items: [{ deviceAddressId: '', value: '1' }],
    durationMs: 1000,
    groups: [newWaitGroup()],
    script: DEFAULT_SCRIPT,
    goalText: '',
    subFlowId: '',
    subFlowParamsText: '',
    subFlowWait: true,
    httpMethod: 'GET',
    httpUrl: '',
    httpHeaders: [],
    httpBody: '',
    httpSuccessStatus: '',
    notifyWebhookId: '',
    notifyTitle: '',
    notifyLevel: 'warning',
    notifyContent: '',
    conditionExpr: '',
    elseNext: '',
    forkBranches: [''],
    forkJoin: '',
    joinForkId: '',
    joinMode: 'all',
    foreachFlowId: '',
    foreachItemsText: '["A", "B"]',
    foreachParamsText: '',
    foreachParallel: 1,
    foreachContinueOnError: false,
    actionGoalDeviceId: '',
    actionGoalActionName: '',
    actionGoalGoalText: '',
    actionGoalTaskTimeoutMs: 0,
    actionGoalCancelAddressId: '',
    timeoutMs: 0,
    next: '',
    onFailure: '',
  }
}

function otherSteps(step) {
  return form.steps.filter((s) => s.id !== step.id)
}

function branchStartSteps(step) {
  return otherSteps(step).filter((s) => s.type !== 'fork' && s.type !== 'join' && s.type !== 'condition')
}

function joinSteps(step) {
  return otherSteps(step).filter((s) => s.type === 'join')
}

function forkSteps(step) {
  return otherSteps(step).filter((s) => s.type === 'fork')
}

function addForkBranch(step) {
  step.forkBranches.push('')
}

function addStep() {
  if (form.steps.length >= MAX_STEPS) return
  const current = form.steps[form.steps.length - 1]
  const step = newStep(nextStepId())
  form.steps.push(step)
  // 便捷串接：上一个步骤尚未指定下一步、且不是失败分支入口时，自动指向新步骤。
  // fork 的 next 必须为空（后续路径由 join 接管），不能串接。
  if (current && current.type !== 'fork' && !current.next && !form.steps.some((s) => s.onFailure === current.id)) {
    current.next = step.id
  }
  if (editorMode.value === 'canvas') {
    selectedStepId.value = step.id
  } else {
    // 新步骤追加在列表末尾，滚入可视区域，避免还要手动下拉。
    nextTick(() => {
      const cards = pageRef.value?.querySelectorAll('.fd-step')
      cards?.[cards.length - 1]?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
    })
  }
}

function removeStep(idx) {
  if (form.steps.length <= 1) return
  const removed = form.steps[idx]
  if (!removed) return
  form.steps.splice(idx, 1)
  for (const s of form.steps) {
    if (s.next === removed.id) s.next = ''
    if (s.elseNext === removed.id) s.elseNext = ''
    if (s.onFailure === removed.id) s.onFailure = ''
    if (s.forkBranches?.length) {
      s.forkBranches = s.forkBranches.filter((b) => b !== removed.id)
      if (!s.forkBranches.length) s.forkBranches = ['']
    }
    if (s.forkJoin === removed.id) s.forkJoin = ''
    if (s.joinForkId === removed.id) s.joinForkId = ''
  }
  if (selectedStepId.value === removed.id) selectedStepId.value = ''
}

function removeStepById(id) {
  const idx = form.steps.findIndex((s) => s.id === id)
  if (idx >= 0) removeStep(idx)
}

// 画布视图下只渲染选中的步骤；列表视图渲染全部步骤。
const visibleSteps = computed(() => {
  if (editorMode.value !== 'canvas') {
    return form.steps.map((step, idx) => ({ step, idx }))
  }
  const idx = form.steps.findIndex((s) => s.id === selectedStepId.value)
  return idx >= 0 ? [{ step: form.steps[idx], idx }] : []
})

const graphNodes = computed(() => form.steps.map((s) => ({
  id: s.id,
  name: s.name,
  type: s.type,
  next: s.type === 'fork' ? '' : s.next,
  elseNext: s.type === 'condition' ? s.elseNext : '',
  onFailure: s.onFailure,
  branches: s.type === 'fork' ? (s.forkBranches || []).filter(Boolean) : [],
  join: s.type === 'fork' ? s.forkJoin : '',
})))

async function selectStep(id) {
  selectedStepId.value = id
  // 选中节点后把下方属性卡片滚入可视区域，避免画布撑满时看不到编辑区。
  await nextTick()
  pageRef.value?.querySelector('.fd-step')?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
}

function resetSelectedStep() {
  if (selectedStepId.value && !form.steps.some((s) => s.id === selectedStepId.value)) {
    selectedStepId.value = ''
  }
}

// 画布连线：按源连接点把连线写回步骤字段。
function handleCanvasConnect({ source, sourceHandle, target }) {
  const src = form.steps.find((s) => s.id === source)
  const tgt = form.steps.find((s) => s.id === target)
  if (!src || !tgt || src.id === tgt.id) return
  if (sourceHandle === 'next') {
    src.next = tgt.id
  } else if (sourceHandle === 'else') {
    if (src.type === 'condition') src.elseNext = tgt.id
  } else if (sourceHandle === 'fail') {
    src.onFailure = tgt.id
  } else if (sourceHandle === 'branch') {
    if (src.type !== 'fork') return
    if (tgt.type === 'fork' || tgt.type === 'join') {
      ElMessage.warning(t('flowDef.form.canvasBranchTarget'))
      return
    }
    const list = src.forkBranches || (src.forkBranches = [''])
    if (!list.includes(tgt.id)) {
      if (list.length >= 8) {
        ElMessage.warning(t('flowDef.form.canvasBranchLimit'))
        return
      }
      const emptyIdx = list.indexOf('')
      if (emptyIdx >= 0) list[emptyIdx] = tgt.id
      else list.push(tgt.id)
    }
  } else if (sourceHandle === 'join') {
    if (src.type !== 'fork') return
    if (tgt.type !== 'join') {
      ElMessage.warning(t('flowDef.form.canvasJoinTarget'))
      return
    }
    src.forkJoin = tgt.id
    tgt.joinForkId = src.id
  }
}

// 画布删除连线：清空对应字段。
function handleCanvasDeleteEdge({ kind, source, target }) {
  const src = form.steps.find((s) => s.id === source)
  const tgt = form.steps.find((s) => s.id === target)
  if (!src) return
  if (kind === 'next' || kind === 'true') {
    if (src.next === target) src.next = ''
  } else if (kind === 'else') {
    if (src.elseNext === target) src.elseNext = ''
  } else if (kind === 'fail') {
    if (src.onFailure === target) src.onFailure = ''
  } else if (kind === 'branch') {
    const list = (src.forkBranches || []).filter((b) => b !== target)
    src.forkBranches = list.length ? list : ['']
  } else if (kind === 'join') {
    if (src.forkJoin === target) src.forkJoin = ''
    if (tgt && tgt.joinForkId === source) tgt.joinForkId = ''
  }
}

// 类型切换后清理其他步骤上不再成立的 fork/join 交叉引用。
function cleanupTypeReferences(step) {
  for (const s of form.steps) {
    if (s.id === step.id) continue
    if (s.type === 'fork') {
      if (s.forkJoin === step.id && step.type !== 'join') s.forkJoin = ''
      if (step.type === 'fork' || step.type === 'join') {
        const list = (s.forkBranches || []).filter((b) => b !== step.id)
        s.forkBranches = list.length ? list : ['']
      }
    }
    if (s.type === 'join' && s.joinForkId === step.id && step.type !== 'fork') {
      s.joinForkId = ''
    }
  }
}

function onTypeChange(step) {
  cleanupTypeReferences(step)
  step.taskDefId = ''
  step.deviceId = ''
  step.items = [{ deviceAddressId: '', value: '1' }]
  step.groups = [newWaitGroup()]
  step.script = DEFAULT_SCRIPT
  step.goalText = ''
  step.subFlowId = ''
  step.subFlowParamsText = ''
  step.subFlowWait = true
  step.httpMethod = 'GET'
  step.httpUrl = ''
  step.httpHeaders = []
  step.httpBody = ''
  step.httpSuccessStatus = ''
  step.notifyWebhookId = ''
  step.notifyTitle = ''
  step.notifyLevel = 'warning'
  step.notifyContent = ''
  step.conditionExpr = ''
  step.elseNext = ''
  step.forkBranches = ['']
  step.forkJoin = ''
  step.joinForkId = ''
  step.joinMode = 'all'
  step.foreachFlowId = ''
  step.foreachItemsText = '["A", "B"]'
  step.foreachParamsText = ''
  step.foreachParallel = 1
  step.foreachContinueOnError = false
  step.actionGoalDeviceId = ''
  step.actionGoalActionName = ''
  step.actionGoalGoalText = ''
  step.actionGoalTaskTimeoutMs = 0
  step.actionGoalCancelAddressId = ''
  if (step.type === 'fork') step.next = ''
}

function addHeader(step) {
  step.httpHeaders.push({ key: '', value: '' })
}

async function onDeviceChange(step) {
  step.items = [{ deviceAddressId: '', value: '1' }]
  await ensureAddresses(step.deviceId)
}

function addItem(step) {
  step.items.push({ deviceAddressId: '', value: '1' })
}

// ---------- wait_point ----------

async function onWaitDeviceChange(cond) {
  cond.addressId = ''
  cond.kind = ''
  cond.op = ''
  cond.values = ['']
  cond.valuesText = []
  await ensureAddresses(cond.deviceId)
}

function onWaitAddressChange(cond) {
  const addr = addressOptions(cond.deviceId).find((a) => a.id === cond.addressId)
  cond.kind = kindOf(cond.deviceId, addr)
  cond.op = ''
  cond.values = ['']
  cond.valuesText = []
}

function onWaitOperatorChange(cond) {
  if (cond.op === 'range') cond.values = ['', '']
  else if (cond.op === 'in') cond.valuesText = []
  else cond.values = ['']
}

function addWaitCondition(step, gi) {
  step.groups[gi].conditions.push(newWaitCondition())
}

function removeWaitCondition(step, gi, ci) {
  step.groups[gi].conditions.splice(ci, 1)
}

function addWaitGroup(step) {
  step.groups.push(newWaitGroup())
}

function removeWaitGroup(step, gi) {
  step.groups.splice(gi, 1)
}

function conditionValues(cond) {
  if (cond.op === 'in') {
    return (cond.valuesText || []).map((v) => String(v).trim()).filter(Boolean)
  }
  return (cond.values || []).map((v) => String(v ?? ''))
}

function stepFromDefinition(st, addrMetaById = {}) {
  const base = newStep(st.id)
  base.name = st.name || ''
  base.type = st.type || 'robot_task'
  base.timeoutMs = st.timeoutMs || 0
  base.next = st.next || ''
  base.elseNext = st.elseNext || ''
  base.onFailure = st.onFailure || ''
  const cfg = st.config || {}
  if (base.type === 'robot_task') {
    base.taskDefId = cfg.taskDefId || ''
    base.goalText = cfg.goal ? JSON.stringify(cfg.goal, null, 2) : ''
  } else if (base.type === 'write_point') {
    base.deviceId = cfg.deviceId || ''
    base.items = (cfg.items || []).map((it) => ({
      deviceAddressId: it.deviceAddressId || '',
      value: it.value ?? '',
    }))
    if (!base.items.length) base.items = [{ deviceAddressId: '', value: '1' }]
  } else if (base.type === 'delay') {
    base.durationMs = cfg.durationMs || 1000
  } else if (base.type === 'wait_point') {
    const groups = cfg.conditions?.groups || []
    base.groups = groups.length
      ? groups.map((g) => ({
          conditions: (g.conditions || []).map((c) => {
            const meta = addrMetaById[c.addressId]
            const isIn = c.op === 'in'
            return {
              deviceId: meta?.deviceId || '',
              addressId: c.addressId,
              kind: meta?.kind || '',
              op: c.op,
              values: c.op === 'range'
                ? [c.values?.[0] ?? '', c.values?.[1] ?? '']
                : [c.values?.[0] ?? ''],
              valuesText: isIn ? [...(c.values || [])] : [],
            }
          }),
        }))
      : [newWaitGroup()]
    if (!base.groups.every((g) => g.conditions.length)) base.groups = [newWaitGroup()]
  } else if (base.type === 'script') {
    base.script = cfg.script || DEFAULT_SCRIPT
  } else if (base.type === 'sub_flow') {
    base.subFlowId = cfg.flowId || ''
    base.subFlowWait = cfg.wait !== false
    base.subFlowParamsText = cfg.params && Object.keys(cfg.params).length
      ? JSON.stringify(cfg.params, null, 2)
      : ''
  } else if (base.type === 'http') {
    base.httpMethod = (cfg.method || 'GET').toUpperCase()
    base.httpUrl = cfg.url || ''
    base.httpHeaders = Object.entries(cfg.headers || {}).map(([key, value]) => ({ key, value }))
    base.httpBody = cfg.body || ''
    base.httpSuccessStatus = (cfg.successStatus || []).join(',')
  } else if (base.type === 'notify') {
    base.notifyWebhookId = cfg.webhookId || ''
    base.notifyTitle = cfg.title || ''
    base.notifyLevel = cfg.level || 'warning'
    base.notifyContent = cfg.content || ''
  } else if (base.type === 'condition') {
    base.conditionExpr = cfg.expr || ''
  } else if (base.type === 'fork') {
    base.forkBranches = (cfg.branches || []).length ? [...cfg.branches] : ['']
    base.forkJoin = cfg.join || ''
  } else if (base.type === 'join') {
    base.joinForkId = cfg.forkId || ''
    base.joinMode = cfg.mode || 'all'
  } else if (base.type === 'for_each') {
    base.foreachFlowId = cfg.flowId || ''
    base.foreachItemsText = cfg.items !== undefined ? JSON.stringify(cfg.items, null, 2) : '[]'
    base.foreachParamsText = cfg.params && Object.keys(cfg.params).length
      ? JSON.stringify(cfg.params, null, 2)
      : ''
    base.foreachParallel = cfg.parallel || 1
    base.foreachContinueOnError = !!cfg.continueOnError
  } else if (base.type === 'action_goal') {
    base.actionGoalDeviceId = cfg.deviceId || ''
    base.actionGoalActionName = cfg.actionName || ''
    base.actionGoalGoalText = cfg.goal ? JSON.stringify(cfg.goal, null, 2) : ''
    base.actionGoalTaskTimeoutMs = cfg.taskTimeoutMs || 0
    base.actionGoalCancelAddressId = cfg.cancelAddressId || ''
  }
  return base
}

async function reset() {
  form.name = ''
  form.description = ''
  form.status = 1
  form.resources = []
  form.resourcePolicy = 'queue'
  form.steps = [newStep('s1')]
  editorMode.value = 'list'
  selectedStepId.value = ''
  expandAllSteps()
  for (const key of Object.keys(addressCache)) delete addressCache[key]
  for (const key of Object.keys(kindCache)) delete kindCache[key]
  addressPending.clear()
  kindPending.clear()
  formRef.value?.clearValidate()
}

async function loadDefinition(id, token) {
  const def = await getFlowDef(id)
  // 路由参数在请求期间再次变化（旧 init 作废）：不要覆盖新页面的表单。
  if (token !== initToken) return null
  form.name = def.name || ''
  form.description = def.description || ''
  form.status = def.status ?? 1
  form.resources = [...(def.resources || [])]
  form.resourcePolicy = def.resourcePolicy || 'queue'
  const addrMetaById = {}
  const conditionDeviceIds = new Set()
  for (const meta of def.conditionAddresses || []) {
    if (meta?.id) addrMetaById[meta.id] = meta
    ensureDeviceOption(meta)
    if (meta?.deviceId) conditionDeviceIds.add(meta.deviceId)
  }
  form.steps = (def.steps || []).map((st) => stepFromDefinition(st, addrMetaById))
  if (!form.steps.length) form.steps = [newStep('s1')]

  const deviceIdsToLoad = new Set(conditionDeviceIds)
  for (const st of form.steps) {
    if ((st.type === 'sub_flow' && st.subFlowId) || (st.type === 'for_each' && st.foreachFlowId)) {
      const fid = st.type === 'sub_flow' ? st.subFlowId : st.foreachFlowId
      if (!flowOptions.value.some((f) => f.id === fid)) {
        flowOptions.value.push({ id: fid, name: fid })
      }
    }
    if (st.type === 'notify' && st.notifyWebhookId && !webhookOptions.value.some((w) => w.id === st.notifyWebhookId)) {
      webhookOptions.value.push({ id: st.notifyWebhookId, name: st.notifyWebhookId })
    }
    if (st.type === 'write_point' && st.deviceId) {
      deviceIdsToLoad.add(st.deviceId)
    }
  }
  // 所有引用设备的点位并行加载（同设备由 ensureAddresses 内部去重）。
  await Promise.all([...deviceIdsToLoad].map((deviceId) => ensureAddresses(deviceId)))
  if (token !== initToken) return null
  for (const meta of def.conditionAddresses || []) {
    if (meta?.deviceId) ensureAddressOption(meta)
  }
  for (const st of form.steps) {
    if (st.type !== 'write_point' || !st.deviceId) continue
    // 编辑时若点位不在返回结果里，仍保留已选项以避免值被清空。
    const list = addressCache[st.deviceId]
    if (!list) continue
    for (const it of st.items) {
      if (it.deviceAddressId && !list.some((a) => a.id === it.deviceAddressId)) {
        list.push({ id: it.deviceAddressId, name: it.deviceAddressId })
      }
    }
  }
  resetSelectedStep()
  formRef.value?.clearValidate()
  return def
}

function validateWaitStep(step, stepIndex, label) {
  if (!step.groups.length) {
    ElMessage.warning(t('flowDef.form.waitIncomplete', { n: stepIndex + 1, step: label }))
    return false
  }
  for (const group of step.groups) {
    if (!group.conditions.length) {
      ElMessage.warning(t('flowDef.form.waitIncomplete', { n: stepIndex + 1, step: label }))
      return false
    }
    for (const cond of group.conditions) {
      if (!cond.addressId || !cond.op) {
        ElMessage.warning(t('flowDef.form.waitIncomplete', { n: stepIndex + 1, step: label }))
        return false
      }
      const values = conditionValues(cond)
      if (cond.op === 'range') {
        if (!values[0] && !values[1]) {
          ElMessage.warning(t('flowDef.form.waitIncomplete', { n: stepIndex + 1, step: label }))
          return false
        }
      } else if (cond.op === 'in') {
        if (!values.length) {
          ElMessage.warning(t('flowDef.form.waitIncomplete', { n: stepIndex + 1, step: label }))
          return false
        }
      } else if (!values[0]) {
        ElMessage.warning(t('flowDef.form.waitIncomplete', { n: stepIndex + 1, step: label }))
        return false
      }
    }
  }
  return true
}

function parseJSONObject(text) {
  if (!String(text || '').trim()) return {}
  const parsed = JSON.parse(text)
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    throw new Error('not object')
  }
  return parsed
}

function parseSuccessStatus(text) {
  const raw = String(text || '').trim()
  if (!raw) return []
  return raw.split(/[,\s，]+/).filter(Boolean).map((v) => Number(v))
}

// for_each items：JSON 数组，或渲染后为 JSON 数组文本的模板（可直接写模板文本，
// 也接受带引号的 JSON 字符串）。
function parseForEachItems(text) {
  const raw = String(text || '').trim()
  if (!raw) throw new Error('empty')
  try {
    const parsed = JSON.parse(raw)
    if (Array.isArray(parsed) || typeof parsed === 'string') return parsed
    throw new Error('not array')
  } catch (e) {
    if (raw.includes('{{')) return raw
    throw e
  }
}

function validateSteps() {
  for (let i = 0; i < form.steps.length; i++) {
    const st = form.steps[i]
    const label = st.name || st.id
    if (st.type === 'robot_task') {
      if (!st.taskDefId) {
        ElMessage.warning(t('flowDef.form.stepIncomplete', { n: i + 1, step: label, field: t('flowDef.form.taskDef') }))
        return false
      }
      if ((st.goalText || '').trim()) {
        try {
          parseJSONObject(st.goalText)
        } catch {
          ElMessage.warning(t('flowDef.form.robotGoalInvalid'))
          return false
        }
      }
    }
    if (st.type === 'write_point') {
      if (!st.deviceId) {
        ElMessage.warning(t('flowDef.form.stepIncomplete', { n: i + 1, step: label, field: t('flowDef.form.device') }))
        return false
      }
      if (!st.items.length || st.items.some((it) => !it.deviceAddressId)) {
        ElMessage.warning(t('flowDef.form.stepIncomplete', { n: i + 1, step: label, field: t('flowDef.form.items') }))
        return false
      }
    }
    if (st.type === 'delay' && !(st.durationMs > 0)) {
      ElMessage.warning(t('flowDef.form.stepIncomplete', { n: i + 1, step: label, field: t('flowDef.form.durationMs') }))
      return false
    }
    if (st.type === 'wait_point' && !validateWaitStep(st, i, label)) {
      return false
    }
    if (st.type === 'script' && !(st.script || '').trim()) {
      ElMessage.warning(t('flowDef.form.scriptRequired'))
      return false
    }
    if (st.type === 'sub_flow') {
      if (!st.subFlowId) {
        ElMessage.warning(t('flowDef.form.stepIncomplete', { n: i + 1, step: label, field: t('flowDef.form.subFlow') }))
        return false
      }
      if ((st.subFlowParamsText || '').trim()) {
        try {
          parseJSONObject(st.subFlowParamsText)
        } catch {
          ElMessage.warning(t('flowDef.form.subFlowParamsInvalid'))
          return false
        }
      }
    }
    if (st.type === 'http') {
      if (!(st.httpUrl || '').trim()) {
        ElMessage.warning(t('flowDef.form.stepIncomplete', { n: i + 1, step: label, field: t('flowDef.form.httpUrl') }))
        return false
      }
      // 后端允许「有 key、value 为空」的请求头，但会拒绝空 key；这里只拦截空 key 带值。
      if ((st.httpHeaders || []).some((h) => !String(h.key || '').trim() && String(h.value || '').trim())) {
        ElMessage.warning(t('flowDef.form.httpHeaderIncomplete'))
        return false
      }
      const statuses = parseSuccessStatus(st.httpSuccessStatus)
      if (statuses.some((c) => !Number.isInteger(c) || c < 100 || c > 599)) {
        ElMessage.warning(t('flowDef.form.httpSuccessStatusInvalid'))
        return false
      }
    }
    if (st.type === 'notify' && !(st.notifyContent || '').trim()) {
      ElMessage.warning(t('flowDef.form.stepIncomplete', { n: i + 1, step: label, field: t('flowDef.form.notifyContent') }))
      return false
    }
    if (st.type === 'condition' && !(st.conditionExpr || '').trim()) {
      ElMessage.warning(t('flowDef.form.stepIncomplete', { n: i + 1, step: label, field: t('flowDef.form.conditionExpr') }))
      return false
    }
    if (st.type === 'fork') {
      if (!st.forkBranches.length || st.forkBranches.some((b) => !b)) {
        ElMessage.warning(t('flowDef.form.forkBranchRequired', { step: label }))
        return false
      }
      if (!st.forkJoin) {
        ElMessage.warning(t('flowDef.form.stepIncomplete', { n: i + 1, step: label, field: t('flowDef.form.forkJoin') }))
        return false
      }
    }
    if (st.type === 'join' && !st.joinForkId) {
      ElMessage.warning(t('flowDef.form.stepIncomplete', { n: i + 1, step: label, field: t('flowDef.form.joinFork') }))
      return false
    }
    if (st.type === 'for_each') {
      if (!st.foreachFlowId) {
        ElMessage.warning(t('flowDef.form.stepIncomplete', { n: i + 1, step: label, field: t('flowDef.form.forEachFlow') }))
        return false
      }
      try {
        parseForEachItems(st.foreachItemsText)
      } catch {
        ElMessage.warning(t('flowDef.form.forEachItemsInvalid'))
        return false
      }
      if ((st.foreachParamsText || '').trim()) {
        try {
          parseJSONObject(st.foreachParamsText)
        } catch {
          ElMessage.warning(t('flowDef.form.forEachParamsInvalid'))
          return false
        }
      }
    }
    if (st.type === 'action_goal') {
      if (!st.actionGoalDeviceId) {
        ElMessage.warning(t('flowDef.form.stepIncomplete', { n: i + 1, step: label, field: t('flowDef.form.actionDevice') }))
        return false
      }
      if (!(st.actionGoalActionName || '').trim()) {
        ElMessage.warning(t('flowDef.form.stepIncomplete', { n: i + 1, step: label, field: t('flowDef.form.actionName') }))
        return false
      }
      if ((st.actionGoalGoalText || '').trim()) {
        try {
          parseJSONObject(st.actionGoalGoalText)
        } catch {
          ElMessage.warning(t('flowDef.form.actionGoalInvalid'))
          return false
        }
      }
    }
  }
  return true
}

function buildDefinition() {
  const def = {
    steps: form.steps.map((s) => {
      const out = {
        id: s.id,
        type: s.type,
        next: s.type === 'fork' ? undefined : (s.next || undefined),
        elseNext: s.type === 'condition' ? (s.elseNext || undefined) : undefined,
        onFailure: s.onFailure || undefined,
      }
      if (s.name.trim()) out.name = s.name.trim()
      if (s.timeoutMs > 0) out.timeoutMs = Number(s.timeoutMs)
      if (s.type === 'robot_task') {
        out.config = { taskDefId: s.taskDefId }
        if ((s.goalText || '').trim()) {
          try {
            out.config.goal = parseJSONObject(s.goalText)
          } catch {
            // 已在 validateSteps 拦截
          }
        }
      } else if (s.type === 'write_point') {
        out.config = {
          deviceId: s.deviceId,
          items: s.items.map((it) => ({ deviceAddressId: it.deviceAddressId, value: it.value ?? '' })),
        }
      } else if (s.type === 'delay') {
        out.config = { durationMs: Number(s.durationMs) }
      } else if (s.type === 'wait_point') {
        out.config = {
          conditions: {
            groups: s.groups.map((g) => ({
              conditions: g.conditions.map((c) => ({
                addressId: c.addressId,
                op: c.op,
                values: conditionValues(c),
              })),
            })),
          },
        }
      } else if (s.type === 'script') {
        out.config = { script: s.script }
      } else if (s.type === 'sub_flow') {
        out.config = { flowId: s.subFlowId, wait: s.subFlowWait !== false }
        if ((s.subFlowParamsText || '').trim()) {
          try {
            out.config.params = parseJSONObject(s.subFlowParamsText)
          } catch {
            // 已在 validateSteps 拦截
          }
        }
      } else if (s.type === 'http') {
        const headers = {}
        for (const h of s.httpHeaders || []) {
          const k = String(h.key || '').trim()
          if (k) headers[k] = String(h.value ?? '')
        }
        out.config = { method: s.httpMethod || 'GET', url: s.httpUrl.trim() }
        if (Object.keys(headers).length) out.config.headers = headers
        if ((s.httpBody || '') !== '') out.config.body = s.httpBody
        const statuses = parseSuccessStatus(s.httpSuccessStatus)
        if (statuses.length) out.config.successStatus = statuses
      } else if (s.type === 'notify') {
        out.config = { content: s.notifyContent }
        if (s.notifyWebhookId) out.config.webhookId = s.notifyWebhookId
        if ((s.notifyTitle || '').trim()) out.config.title = s.notifyTitle.trim()
        if ((s.notifyLevel || '').trim()) out.config.level = s.notifyLevel.trim()
      } else if (s.type === 'condition') {
        out.config = { expr: String(s.conditionExpr || '').trim() }
      } else if (s.type === 'fork') {
        out.config = { branches: s.forkBranches.map((b) => String(b || '').trim()).filter(Boolean), join: s.forkJoin }
      } else if (s.type === 'join') {
        out.config = { forkId: s.joinForkId, mode: s.joinMode || 'all' }
      } else if (s.type === 'for_each') {
        out.config = {
          flowId: s.foreachFlowId,
          items: parseForEachItems(s.foreachItemsText),
          parallel: Number(s.foreachParallel) || 1,
          continueOnError: !!s.foreachContinueOnError,
        }
        if ((s.foreachParamsText || '').trim()) {
          try {
            out.config.params = parseJSONObject(s.foreachParamsText)
          } catch {
            // 已在 validateSteps 拦截
          }
        }
      } else if (s.type === 'action_goal') {
        out.config = {
          deviceId: s.actionGoalDeviceId,
          actionName: String(s.actionGoalActionName || '').trim(),
        }
        if ((s.actionGoalGoalText || '').trim()) {
          try {
            out.config.goal = parseJSONObject(s.actionGoalGoalText)
          } catch {
            // 已在 validateSteps 拦截
          }
        }
        if (s.actionGoalTaskTimeoutMs > 0) out.config.taskTimeoutMs = Number(s.actionGoalTaskTimeoutMs)
        if (s.actionGoalCancelAddressId) out.config.cancelAddressId = s.actionGoalCancelAddressId.trim()
      }
      return out
    }),
  }
  const resources = (form.resources || []).map((r) => String(r).trim()).filter(Boolean)
  if (resources.length) {
    def.resources = resources
    def.resourcePolicy = form.resourcePolicy || 'queue'
  }
  return def
}

async function handleSubmit() {
  try {
    await formRef.value?.validate()
  } catch {
    return
  }
  if (!form.steps.length) {
    ElMessage.warning(t('flowDef.form.stepsRequired'))
    return
  }
  if (!validateSteps()) {
    // 校验失败时展开全部步骤，避免待修正的字段被折叠隐藏。
    expandAllSteps()
    return
  }

  submitting.value = true
  try {
    const payload = {
      name: form.name.trim(),
      description: form.description.trim(),
      status: form.status,
      definition: buildDefinition(),
    }
    if (isEdit.value) {
      payload.id = editingId.value
      // 携带基础版本，后端据此拦截基于旧版本的覆盖保存。
      payload.version = defVersion.value
      const saved = await updateFlowDef(payload)
      savedSnapshot.value = snapshotForm()
      if (saved?.version) defVersion.value = saved.version
      ElMessage.success(t('flowDef.editSuccess'))
    } else {
      const created = await createFlowDef(payload)
      ElMessage.success(t('flowDef.addSuccess'))
      savedSnapshot.value = snapshotForm()
      if (created?.id) {
        // 留在编辑页继续编辑：换到 edit 路由时组件实例被复用，跳过重载。
        if (created.version) defVersion.value = created.version
        justCreatedId = created.id
        await navigateSafely(() => router.replace({
          name: 'GatewayFlowDefEdit',
          params: { id: created.id },
        }))
      } else {
        await navigateSafely(() => router.push({ name: 'GatewayFlowDef' }))
      }
    }
  } catch {
    // 错误提示由响应拦截器统一给出；保留页面让用户修正
  } finally {
    submitting.value = false
  }
}

// ---------- 页面生命周期：加载 / 未保存守卫 / 返回 ----------

// 创建成功后 replace 到 edit 路由时置为新建的 id，避免 watch 再整页重载一次。
let justCreatedId = ''
// 保存后主动跳转时放行离开守卫（仅这一次导航）。
let skipLeaveGuard = false
// 编辑页初始化序号：路由参数在加载期间再次变化时，旧加载结果作废。
let initToken = 0

async function navigateSafely(nav) {
  skipLeaveGuard = true
  try {
    await nav()
  } finally {
    skipLeaveGuard = false
  }
}

function goBack() {
  if (window.history.state?.back) router.back()
  else router.push({ name: 'GatewayFlowDef' })
}

// 未保存检测：按表单可编辑字段序列化对比（与 buildDefinition 无关，避免校验函数抛错）。
const savedSnapshot = ref('')

function snapshotForm() {
  return JSON.stringify({
    name: form.name,
    description: form.description,
    status: form.status,
    resources: form.resources,
    resourcePolicy: form.resourcePolicy,
    steps: form.steps,
  })
}

// 仅在离开页面时才序列化比对，避免每次输入都全量 JSON.stringify。
function isDirty() {
  return savedSnapshot.value !== '' && snapshotForm() !== savedSnapshot.value
}

async function init(id) {
  const token = ++initToken
  loadingDef.value = true
  reset()
  defVersion.value = 1
  try {
    await loadOptions()
    if (token !== initToken) return
    if (id) {
      const def = await loadDefinition(id, token)
      if (token !== initToken || !def) return
      defVersion.value = def.version ?? 1
    }
  } catch {
    // 错误提示由响应拦截器统一给出
  } finally {
    if (token === initToken) {
      savedSnapshot.value = snapshotForm()
      loadingDef.value = false
    }
  }
}

watch(
  () => editingId.value,
  async (id) => {
    if (id && id === justCreatedId) {
      justCreatedId = ''
      return
    }
    justCreatedId = ''
    await init(id)
  },
  { immediate: true },
)

onBeforeRouteLeave(async () => {
  if (skipLeaveGuard || !isDirty()) return true
  try {
    await ElMessageBox.confirm(
      t('flowDef.unsavedConfirm'),
      t('flowDef.unsavedTitle'),
      {
        type: 'warning',
        confirmButtonText: t('flowDef.unsavedConfirmButton'),
        cancelButtonText: t('common.cancel'),
      },
    )
    return true
  } catch {
    return false
  }
})

function handleBeforeUnload(e) {
  if (!isDirty()) return
  e.preventDefault()
  e.returnValue = ''
}
window.addEventListener('beforeunload', handleBeforeUnload)
onBeforeUnmount(() => window.removeEventListener('beforeunload', handleBeforeUnload))
</script>

<style scoped>
/* 编辑页比列表页略收窄，表单行长更舒适 */
.fd-page {
  max-width: 1180px;
}

/* ---------- 页头 ---------- */
.fd-title-row {
  align-items: center;
  gap: 8px 12px;
}
.fd-status {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 10px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 550;
  line-height: 1.5;
  white-space: nowrap;
}
.fd-status-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
}
.fd-status.is-on {
  color: var(--success);
  background: var(--success-soft);
}
.fd-status.is-off {
  color: var(--ink-3);
  background: #f1f5f9;
}
.fd-head-sub {
  max-width: 680px;
  margin: 8px 0 0;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--ink-3);
}
.fd-meta {
  display: flex;
  align-items: center;
  gap: 16px;
}
.fd-meta-item {
  display: flex;
  align-items: baseline;
  gap: 6px;
  white-space: nowrap;
}
.fd-meta-num {
  font-size: 22px;
  font-weight: 650;
  line-height: 1;
  letter-spacing: -0.02em;
  color: var(--ink);
  font-variant-numeric: tabular-nums;
}
.fd-meta-label {
  font-size: 12px;
  color: var(--ink-4);
}
.fd-version {
  padding: 3px 10px;
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.5;
  color: var(--ink-2);
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 999px;
}

/* ---------- 分区卡片 ---------- */
.fd-card {
  margin-bottom: 16px;
  overflow: hidden;
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: var(--radius);
  box-shadow:
    0 1px 2px rgba(15, 23, 42, 0.04),
    0 18px 40px -32px rgba(15, 23, 42, 0.28);
}
.fd-card-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  padding: 18px 22px;
  background: linear-gradient(180deg, #ffffff 0%, #fbfcfe 100%);
  border-bottom: 1px solid var(--line-soft);
}
.fd-card-lead {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  min-width: 0;
}
.fd-card-icon {
  display: grid;
  flex: none;
  place-items: center;
  width: 36px;
  height: 36px;
  color: var(--brand);
  background: linear-gradient(135deg, var(--brand-soft), var(--brand-tint));
  border-radius: 10px;
  box-shadow: inset 0 0 0 1px var(--brand-line);
}
.fd-card-icon .el-icon {
  font-size: 18px;
}
.fd-card-title {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0 0 3px;
  font-size: 15px;
  font-weight: 650;
  letter-spacing: -0.01em;
  color: var(--ink);
}
.fd-card-count {
  display: inline-grid;
  place-items: center;
  min-width: 22px;
  height: 20px;
  padding: 0 6px;
  font-size: 11px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  color: var(--brand);
  background: var(--brand-soft);
  border-radius: 999px;
}
.fd-card-desc {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.55;
  color: var(--ink-3);
}
.fd-card-body {
  padding: 20px 22px 8px;
}
.fd-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 0 18px;
}
.fd-enable {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
  padding: 4px 8px 4px 12px;
  background: var(--canvas);
  border: 1px solid var(--line-soft);
  border-radius: 999px;
}
.fd-enable-label {
  font-size: 12px;
  font-weight: 500;
  color: var(--ink-2);
}

/* ---------- 表单控件统一触感 ---------- */
.fd-form :deep(.el-form-item) {
  margin-bottom: 16px;
}
.fd-form :deep(.el-form-item__label) {
  margin-bottom: 6px;
  font-size: 12.5px;
  font-weight: 550;
  line-height: 1.4;
  color: var(--ink-2);
}
.fd-form :deep(.el-input__wrapper),
.fd-form :deep(.el-select__wrapper),
.fd-form :deep(.el-input-number .el-input__wrapper) {
  border-radius: 9px;
}
.fd-form :deep(.el-textarea__inner) {
  border-radius: 10px;
  line-height: 1.55;
}

/* ---------- 步骤编排：视图切换与操作区 ---------- */
.fd-head-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 10px;
  flex-shrink: 0;
}
.fd-head-actions .el-button {
  border-radius: 10px;
}
.fd-view-toggle {
  padding: 3px;
  background: var(--canvas);
  border: 1px solid var(--line-soft);
  border-radius: 11px;
}
.fd-view-toggle :deep(.el-radio-button__inner) {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 6px 12px;
  font-size: 12px;
  font-weight: 550;
  color: var(--ink-3);
  background: transparent;
  border: 0;
  border-radius: 8px;
  box-shadow: none !important;
}
.fd-view-toggle :deep(.el-radio-button__inner .el-icon) {
  font-size: 14px;
}
.fd-view-toggle :deep(.el-radio-button__inner:hover) {
  color: var(--ink);
}
.fd-view-toggle :deep(.el-radio-button__original-radio:checked + .el-radio-button__inner) {
  color: var(--brand);
  background: var(--surface);
  box-shadow:
    0 1px 2px rgba(15, 23, 42, 0.08),
    0 0 0 1px var(--line-soft) !important;
}
.fd-canvas-box {
  margin-bottom: 4px;
}
.fd-canvas-hint {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin: 10px 2px 12px;
}
.fd-canvas-hint .el-icon {
  flex: none;
  margin-top: 2px;
  font-size: 14px;
  color: var(--ink-4);
}

/* ---------- 步骤卡片 ---------- */
.fd-step {
  --fd-type: #64748b;
  --fd-type-soft: #f1f5f9;
  margin-bottom: 14px;
  background: var(--surface);
  border: 1px solid var(--line);
  border-left: 3px solid var(--fd-type);
  border-radius: 14px;
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
}
.fd-step:hover {
  border-color: #d5dde8;
  border-left-color: var(--fd-type);
  box-shadow: 0 10px 24px -20px rgba(15, 23, 42, 0.35);
}
/* 类型主色与画布节点左侧色条保持一致 */
.fd-step.is-type-robot_task { --fd-type: #10b981; --fd-type-soft: #ecfdf5; }
.fd-step.is-type-write_point { --fd-type: #ef4444; --fd-type-soft: #fef2f2; }
.fd-step.is-type-delay { --fd-type: #64748b; --fd-type-soft: #f1f5f9; }
.fd-step.is-type-wait_point { --fd-type: #f97316; --fd-type-soft: #fff7ed; }
.fd-step.is-type-script { --fd-type: #64748b; --fd-type-soft: #f1f5f9; }
.fd-step.is-type-sub_flow { --fd-type: #64748b; --fd-type-soft: #f1f5f9; }
.fd-step.is-type-http { --fd-type: #06b6d4; --fd-type-soft: #ecfeff; }
.fd-step.is-type-notify { --fd-type: #a855f7; --fd-type-soft: #faf5ff; }
.fd-step.is-type-fork { --fd-type: #6366f1; --fd-type-soft: #eef2ff; }
.fd-step.is-type-join { --fd-type: #8b5cf6; --fd-type-soft: #f5f3ff; }
.fd-step.is-type-for_each { --fd-type: #0ea5e9; --fd-type-soft: #f0f9ff; }
.fd-step.is-type-action_goal { --fd-type: #14b8a6; --fd-type-soft: #f0fdfa; }
.fd-step.is-type-condition { --fd-type: #f59e0b; --fd-type-soft: #fffbeb; }

.fd-step-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 14px 12px 12px;
}
.fd-step-title {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.fd-step-no {
  flex: none;
  min-width: 26px;
  padding: 2px 0;
  font-family: var(--font-mono);
  font-size: 11px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  text-align: center;
  color: var(--ink-3);
  background: var(--canvas);
  border-radius: 7px;
}
.fd-step-icon {
  display: grid;
  flex: none;
  place-items: center;
  width: 32px;
  height: 32px;
  color: var(--fd-type);
  background: var(--fd-type-soft);
  border-radius: 9px;
}
.fd-step-icon .el-icon {
  font-size: 17px;
}
.fd-step-meta {
  display: flex;
  flex-direction: column;
  gap: 1px;
  min-width: 0;
}
.fd-step-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13.5px;
  font-weight: 600;
  line-height: 1.35;
  color: var(--ink);
}
.fd-step-sub {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  line-height: 1.4;
  color: var(--ink-3);
}
.fd-step-id {
  font-family: var(--font-mono);
  color: var(--ink-3);
}
.fd-step-type {
  padding: 0 6px;
  font-size: 11px;
  line-height: 1.6;
  color: var(--ink-2);
  background: var(--fd-type-soft);
  border-radius: 999px;
}
.fd-step-tools {
  display: flex;
  align-items: center;
  gap: 2px;
  flex: none;
}
.fd-tool-btn.el-button {
  width: 28px;
  height: 28px;
  margin: 0;
  color: var(--ink-3);
  border-radius: 8px;
}
.fd-tool-btn.el-button:hover:not(.is-disabled) {
  color: var(--ink);
  background: var(--canvas);
}
.fd-tool-btn.is-danger.el-button:hover:not(.is-disabled) {
  color: var(--danger);
  background: var(--danger-soft);
}
.fd-tool-btn.el-button.is-disabled {
  color: var(--ink-4);
  opacity: 0.45;
}
.fd-tool-sep {
  width: 1px;
  height: 14px;
  margin: 0 4px;
  background: var(--line);
}
.fd-step-body {
  padding: 4px 16px 6px;
  border-top: 1px solid var(--line-soft);
}

/* ---------- 子面板：点位行 / 等待条件 / 路由设置 ---------- */
.fd-items,
.fd-wait {
  margin-bottom: 14px;
  padding: 12px 14px;
  background: #f8fafc;
  border: 1px solid var(--line-soft);
  border-radius: 12px;
}
.fd-items-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ink-2);
}
.fd-item-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 8px;
}
.fd-wait-group {
  margin-bottom: 10px;
  padding: 10px 12px;
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 10px;
}
.fd-wait-group-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 8px;
  font-size: 12px;
  font-weight: 600;
  color: var(--ink-2);
}
.fd-wait-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 8px;
}
.fd-branch-no {
  display: inline-grid;
  flex: none;
  place-items: center;
  width: 22px;
  height: 22px;
  font-size: 11px;
  font-weight: 600;
  color: var(--ink-3);
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 6px;
}
.fd-route {
  margin-bottom: 12px;
  padding: 12px 14px 0;
  background: linear-gradient(180deg, #fbfcfe 0%, #f5f8fc 100%);
  border: 1px solid var(--line-soft);
  border-radius: 12px;
}
.fd-route .fd-grid {
  gap: 0 16px;
}

.fd-script-input :deep(textarea) {
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.6;
  background: #fbfcfe;
}
.fd-script-input :deep(textarea:focus) {
  background: var(--surface);
}
.fd-hint {
  flex: 0 0 100%;
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--ink-3);
}
.fd-unit {
  margin-left: 6px;
  font-size: 12px;
  color: var(--ink-3);
  white-space: nowrap;
}

/* ---------- 底部操作条 ---------- */
.fd-action-bar {
  position: sticky;
  bottom: 16px;
  z-index: 5;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  margin-top: 4px;
  padding: 10px 14px 10px 18px;
  background: rgba(255, 255, 255, 0.86);
  backdrop-filter: blur(14px) saturate(1.4);
  -webkit-backdrop-filter: blur(14px) saturate(1.4);
  border: 1px solid var(--line);
  border-radius: 16px;
  box-shadow:
    0 18px 40px -18px rgba(15, 23, 42, 0.28),
    0 1px 2px rgba(15, 23, 42, 0.05);
}
.fd-action-lead {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.fd-action-icon {
  flex: none;
  font-size: 15px;
  color: var(--ink-4);
}
.fd-footer-hint {
  font-size: 12px;
  line-height: 1.5;
  color: var(--ink-3);
}
.fd-action-btns {
  display: flex;
  align-items: center;
  gap: 10px;
  flex: none;
}
.fd-action-btns .el-button {
  min-width: 88px;
  margin: 0;
  border-radius: 10px;
}

@media (max-width: 720px) {
  .fd-card-head {
    flex-direction: column;
    align-items: stretch;
  }
  .fd-enable {
    align-self: flex-start;
  }
  .fd-head-actions {
    justify-content: flex-start;
  }
  .fd-card-body {
    padding: 16px 14px 4px;
  }
  .fd-step-head {
    flex-wrap: wrap;
  }
  .fd-action-bar {
    justify-content: flex-end;
    padding: 10px 12px;
  }
  .fd-action-lead {
    display: none;
  }
}
</style>
