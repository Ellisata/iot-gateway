// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package router

import (
	"github.com/gin-gonic/gin"

	"iot-gateway/controller"
)

// RobotTaskRoutes 机器人任务编排（管理端，JWT）。
//
// 任务定义（/robotTaskDef）是可复用配置的 CRUD；执行记录（/robotTaskRun）
// 是每次执行的结果与生命周期跟踪。
func RobotTaskRoutes(r gin.IRouter, ctr *controller.RobotTaskController) {
	def := r.Group("/robotTaskDef")
	def.POST("/create", ctr.CreateDef)
	def.POST("/update", ctr.UpdateDef)
	def.POST("/delete", ctr.DeleteDef)
	def.GET("/page", ctr.PageDef)
	def.GET("/get", ctr.GetDef)

	run := r.Group("/robotTaskRun")
	run.POST("/execute", ctr.Execute)
	run.POST("/reExecute", ctr.ReExecute)
	run.GET("/page", ctr.PageRun)
	run.GET("/get", ctr.GetRun)
	run.GET("/events", ctr.Events)
	run.POST("/cancel", ctr.Cancel)
}
