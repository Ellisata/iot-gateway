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
// 任务创建会触达现场机器人，风险等级与控制下发相同。
type RobotTaskController struct {
	robotTaskService *service.RobotTaskService
}

func NewRobotTaskController(s *service.RobotTaskService) *RobotTaskController {
	return &RobotTaskController{robotTaskService: s}
}

// Create 创建并下发任务。
func (ctr *RobotTaskController) Create(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.CreateRobotTaskDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	operator := c.GetString("username")
	source := "admin"
	if operator == "" {
		operator = "openapi"
		source = "openapi"
	}
	data, err := ctr.robotTaskService.Create(ctx, &req, source, operator)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// Page 任务分页。
func (ctr *RobotTaskController) Page(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.PageRobotTaskDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.robotTaskService.Page(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// Get 任务详情。
func (ctr *RobotTaskController) Get(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.GetRobotTaskDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.robotTaskService.Get(ctx, req.ID)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// Events 状态迁移事件。
func (ctr *RobotTaskController) Events(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.ListRobotTaskEventDTO
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.robotTaskService.Events(ctx, req.TaskID, req.Limit)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// Cancel 取消任务。
func (ctr *RobotTaskController) Cancel(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.CancelRobotTaskDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	operator := c.GetString("username")
	if operator == "" {
		operator = "openapi"
	}
	if err := ctr.robotTaskService.Cancel(ctx, req.ID, operator); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(nil))
}
