// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package router

import (
	"github.com/gin-gonic/gin"

	"iot-gateway/controller"
)

// FlowRoutes 流程编排（任务调度引擎）管理端路由（JWT）。
//
// 流程定义（/flowDef）是可复用编排配置的 CRUD；执行记录（/flowRun）是每次
// 执行的快照、步骤记录与生命周期跟踪。
func FlowRoutes(r gin.IRouter, ctr *controller.FlowController) {
	def := r.Group("/flowDef")
	def.POST("/create", ctr.CreateDef)
	def.POST("/update", ctr.UpdateDef)
	def.POST("/delete", ctr.DeleteDef)
	def.GET("/page", ctr.PageDef)
	def.GET("/get", ctr.GetDef)
	def.GET("/resourceOptions", ctr.ResourceOptions)

	run := r.Group("/flowRun")
	run.POST("/execute", ctr.Execute)
	run.GET("/page", ctr.PageRun)
	run.GET("/get", ctr.GetRun)
	run.GET("/events", ctr.Events)
	run.POST("/cancel", ctr.Cancel)

	sched := r.Group("/flowSchedule")
	sched.POST("/create", ctr.CreateSchedule)
	sched.POST("/update", ctr.UpdateSchedule)
	sched.POST("/delete", ctr.DeleteSchedule)
	sched.GET("/page", ctr.PageSchedule)
	sched.GET("/get", ctr.GetSchedule)

	alarmTrig := r.Group("/flowAlarmTrigger")
	alarmTrig.POST("/create", ctr.CreateAlarmTrigger)
	alarmTrig.POST("/update", ctr.UpdateAlarmTrigger)
	alarmTrig.POST("/delete", ctr.DeleteAlarmTrigger)
	alarmTrig.GET("/page", ctr.PageAlarmTrigger)
	alarmTrig.GET("/get", ctr.GetAlarmTrigger)
}
