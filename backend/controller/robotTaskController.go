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

// RobotTaskController 机器人任务编排接口。
//
// 同一组 handler 同时挂在管理端（JWT）与 /openApi（X-Api-Key）下：
// 两者都有 username 上下文时 source=admin，否则按外部系统记为 openapi。
// 任务执行会触达现场机器人，风险等级与控制下发相同。
type RobotTaskController struct {
	robotTaskService *service.RobotTaskService
}

func NewRobotTaskController(s *service.RobotTaskService) *RobotTaskController {
	return &RobotTaskController{robotTaskService: s}
}

// actorFrom 从请求上下文取调用方身份：管理端有 username，openApi 记为 openapi。
func actorFrom(c *gin.Context) (source, operator string) {
	operator = c.GetString("username")
	if operator == "" {
		return "openapi", "openapi"
	}
	return "admin", operator
}

// ---------- 任务定义 ----------

// CreateDef 创建任务定义。
func (ctr *RobotTaskController) CreateDef(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.RobotTaskDefDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.robotTaskService.CreateDef(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// UpdateDef 更新任务定义。
func (ctr *RobotTaskController) UpdateDef(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.UpdateRobotTaskDefDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.robotTaskService.UpdateDef(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// DeleteDef 删除任务定义。
func (ctr *RobotTaskController) DeleteDef(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.DeleteRobotTaskDefDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	if err := ctr.robotTaskService.DeleteDef(ctx, req.ID); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(nil))
}

// PageDef 任务定义分页。
func (ctr *RobotTaskController) PageDef(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.PageRobotTaskDefDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.robotTaskService.PageDef(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// GetDef 任务定义详情。
func (ctr *RobotTaskController) GetDef(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.GetRobotTaskDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.robotTaskService.GetDef(ctx, req.ID)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// ---------- 执行记录 ----------

// Execute 执行任务（按 taskDefId 或内联参数）。
func (ctr *RobotTaskController) Execute(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.ExecuteRobotTaskRunDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	source, operator := actorFrom(c)
	data, err := ctr.robotTaskService.Execute(ctx, &req, source, operator)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// ReExecute 按执行记录快照重新执行。
func (ctr *RobotTaskController) ReExecute(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.ReExecuteRobotTaskRunDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	source, operator := actorFrom(c)
	data, err := ctr.robotTaskService.ReExecute(ctx, req.ID, source, operator)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// PageRun 执行记录分页。
func (ctr *RobotTaskController) PageRun(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.PageRobotTaskRunDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.robotTaskService.PageRuns(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// GetRun 执行记录详情。
func (ctr *RobotTaskController) GetRun(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.GetRobotTaskDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.robotTaskService.GetRun(ctx, req.ID)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// Events 执行状态迁移事件。
func (ctr *RobotTaskController) Events(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.ListRobotTaskEventDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.robotTaskService.Events(ctx, req.RunID, req.Limit)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// Cancel 取消执行。
func (ctr *RobotTaskController) Cancel(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.CancelRobotTaskDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	_, operator := actorFrom(c)
	if err := ctr.robotTaskService.Cancel(ctx, req.ID, operator); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(nil))
}
