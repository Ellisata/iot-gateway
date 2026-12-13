// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package router

import (
	"github.com/gin-gonic/gin"

	"iot-gateway/controller"
)

// RobotTaskRoutes 机器人任务编排（管理端，JWT）。
func RobotTaskRoutes(r gin.IRouter, ctr *controller.RobotTaskController) {
	group := r.Group("/robotTask")
	group.POST("/create", ctr.Create)
	group.GET("/page", ctr.Page)
	group.GET("/get", ctr.Get)
	group.GET("/events", ctr.Events)
	group.POST("/cancel", ctr.Cancel)
}
