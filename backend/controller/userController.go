// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package controller

import (
	"github.com/gin-gonic/gin"

	"iot-gateway/appError"
	"iot-gateway/enums"
	"iot-gateway/model/dto"
	"iot-gateway/response"
	"iot-gateway/service"
)

// UserController 用户控制器
type UserController struct {
	userService *service.UserService
}

// NewUserController 创建用户控制器
func NewUserController(userService *service.UserService) *UserController {
	return &UserController{userService: userService}
}

// CreateUser 创建用户
func (ctr *UserController) CreateUser(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.CreateUserDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	err := ctr.userService.CreateUser(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(nil))
}

// GetUser 获取用户
func (ctr *UserController) GetUser(c *gin.Context) {
	ctx := c.Request.Context()
	id := c.Param("id")
	data, err := ctr.userService.GetUser(ctx, id)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// UpdateUser 更新用户
func (ctr *UserController) UpdateUser(c *gin.Context) {
	ctx := c.Request.Context()
	id := c.Param("id")
	var req dto.UpdateUserDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	if err := ctr.userService.UpdateUser(ctx, id, &req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(nil))
}

// Login 用户登录
func (ctr *UserController) Login(c *gin.Context) {
	ctx := c.Request.Context()
	var req dto.LoginDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.userService.Login(ctx, &req)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// PageUser 用户分页查询
func (ctr *UserController) PageUser(c *gin.Context) {
	ctx := c.Request.Context()
	var pageDTO dto.PageDTO
	if err := c.ShouldBindQuery(&pageDTO); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	data, err := ctr.userService.PageUser(ctx, &pageDTO)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// GetProfile 获取当前用户信息
//
// 用户 id 来自 AuthMiddleware 注入的 JWT 声明。**/agentApi 镜像不经过认证**，
// 走这条路径时上下文里没有 userId —— 直接断言会 panic 并被 Recovery 兜成 500。
// 所以这里先判空，返回与「没有有效令牌」一致的业务错误。
func (ctr *UserController) GetProfile(c *gin.Context) {
	ctx := c.Request.Context()
	userId, _ := c.Get("userId")
	uid, ok := userId.(string)
	if !ok || uid == "" {
		c.JSON(200, appError.HandleErrorCtx(ctx, appError.NewAppErrorCtx(
			enums.TokenInvalidErr.GetCode(),
			enums.TokenInvalidErr.GetMessage(),
			enums.TokenInvalidErr.GetMsgKey(),
		)))
		return
	}
	data, err := ctr.userService.GetUser(ctx, uid)
	if err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(data))
}

// ChangePassword 修改当前用户密码（校验旧密码）
func (ctr *UserController) ChangePassword(c *gin.Context) {
	ctx := c.Request.Context()
	// 用户名取自 JWT 声明（AuthMiddleware 注入），不以请求体为准
	username, _ := c.Get("username")
	name, _ := username.(string)
	var req dto.ChangePasswordDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	if err := ctr.userService.ChangePassword(ctx, name, &req); err != nil {
		c.JSON(200, appError.HandleErrorCtx(ctx, err))
		return
	}
	c.JSON(200, response.Success(nil))
}
