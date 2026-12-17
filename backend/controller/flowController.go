// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package controller

import (
	"github.com/gin-gonic/gin"

	"iot-gateway/appError"
	"iot-gateway/model/dto"
	"iot-gateway/response"
	"iot-gateway/service"
)

// FlowController 流程编排（任务调度引擎）接口。
//
// 同一组 handler 可同时挂在管理端（JWT）与 /openApi（X-Api-Key）下：
// 执行流程会触达现场设备（写点/机器人动作），风险等级与控制下发相同；
// 定义读写与执行查询不直接触达设备。
type FlowController struct {
	flowService         *service.FlowService
	scheduleService     *service.FlowScheduleService
	alarmTriggerService *service.FlowAlarmTriggerService
}

func NewFlowController(s *service.FlowService, sched *service.FlowScheduleService,
	alarmTrigger *service.FlowAlarmTriggerService) *FlowController {
	return &FlowController{flowService: s, scheduleService: sched, alarmTriggerService: alarmTrigger}
}

// ---------- 流程定义 ----------

// CreateDef 创建流程定义。
func (ctr *FlowController) CreateDef(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.FlowDefDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.flowService.CreateDef(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// UpdateDef 更新流程定义。
func (ctr *FlowController) UpdateDef(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.UpdateFlowDefDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.flowService.UpdateDef(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// DeleteDef 删除流程定义。
func (ctr *FlowController) DeleteDef(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.DeleteFlowDefDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	if err := ctr.flowService.DeleteDef(ctx, req.ID); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(nil))
}

// PageDef 流程定义分页。
func (ctr *FlowController) PageDef(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.PageFlowDefDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.flowService.PageDef(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// GetDef 流程定义详情。
func (ctr *FlowController) GetDef(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.GetFlowRunDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.flowService.GetDef(ctx, req.ID)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// ResourceOptions 汇总现有流程定义中声明过的互斥资源名，供表单下拉补全。
func (ctr *FlowController) ResourceOptions(c *gin.Context) {
	ctx := c.Request.Context()
	data, err := ctr.flowService.ResourceOptions(ctx)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// ---------- 流程执行 ----------

// Execute 执行流程。
func (ctr *FlowController) Execute(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.ExecuteFlowRunDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	source, operator := actorFrom(c)
	data, err := ctr.flowService.Execute(ctx, &req, source, operator)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// PageRun 流程执行记录分页。
func (ctr *FlowController) PageRun(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.PageFlowRunDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.flowService.PageRuns(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// GetRun 流程执行记录详情。
func (ctr *FlowController) GetRun(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.GetFlowRunDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.flowService.GetRun(ctx, req.ID)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// Events 流程执行状态迁移事件。
func (ctr *FlowController) Events(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.ListFlowEventDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.flowService.Events(ctx, req.RunID, req.Limit)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// Cancel 取消流程执行。
func (ctr *FlowController) Cancel(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.CancelFlowRunDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	_, operator := actorFrom(c)
	if err := ctr.flowService.Cancel(ctx, req.ID, operator); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(nil))
}

// ---------- 定时调度 ----------

// CreateSchedule 创建流程定时调度。
func (ctr *FlowController) CreateSchedule(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.FlowScheduleDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.scheduleService.Create(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// UpdateSchedule 更新流程定时调度。
func (ctr *FlowController) UpdateSchedule(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.UpdateFlowScheduleDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.scheduleService.Update(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// DeleteSchedule 删除流程定时调度。
func (ctr *FlowController) DeleteSchedule(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.DeleteFlowScheduleDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	if err := ctr.scheduleService.Delete(ctx, req.ID); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(nil))
}

// PageSchedule 定时调度分页。
func (ctr *FlowController) PageSchedule(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.PageFlowScheduleDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.scheduleService.Page(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// GetSchedule 定时调度详情。
func (ctr *FlowController) GetSchedule(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.GetFlowScheduleDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.scheduleService.Get(ctx, req.ID)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// ---------- 报警触发 ----------

// CreateAlarmTrigger 创建报警触发流程配置。
func (ctr *FlowController) CreateAlarmTrigger(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.FlowAlarmTriggerDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.alarmTriggerService.Create(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// UpdateAlarmTrigger 更新报警触发流程配置。
func (ctr *FlowController) UpdateAlarmTrigger(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.UpdateFlowAlarmTriggerDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.alarmTriggerService.Update(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// DeleteAlarmTrigger 删除报警触发流程配置。
func (ctr *FlowController) DeleteAlarmTrigger(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.DeleteFlowAlarmTriggerDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	if err := ctr.alarmTriggerService.Delete(ctx, req.ID); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(nil))
}

// PageAlarmTrigger 报警触发流程配置分页。
func (ctr *FlowController) PageAlarmTrigger(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.PageFlowAlarmTriggerDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.alarmTriggerService.Page(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// GetAlarmTrigger 报警触发流程配置详情。
func (ctr *FlowController) GetAlarmTrigger(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.GetFlowAlarmTriggerDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.alarmTriggerService.Get(ctx, req.ID)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}
