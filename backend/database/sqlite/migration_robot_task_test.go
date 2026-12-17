// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package sqlite

import "testing"

// TestMigration039RobotTaskSchema 钉住机器人任务迁移在真实 SQL 路径上建出的结构：
// 任务定义（robot_task_def）+ 执行记录（robot_task_run）+ 事件（robot_task_event）。
func TestMigration039RobotTaskSchema(t *testing.T) {
	db := newTestDB(t)

	assertTableExists(t, db, "robot_task_def", []string{
		"id", "name", "source_device_id", "target_device_id", "target_device_code",
		"target_device_name", "status_address_id", "command_items_json",
		"cancel_address_id", "action_name", "goal_json", "timeout_ms",
		"created_at", "updated_at",
	})
	assertTableExists(t, db, "robot_task_run", []string{
		"id", "task_def_id", "task_name", "status", "source_device_id",
		"target_device_id", "target_device_code", "target_device_name",
		"status_address_id", "command_items_json", "cancel_address_id",
		"action_name", "goal_json", "timeout_ms", "goal_id", "last_feedback_json",
		"result_json", "deadline_at_ms", "last_state", "message", "source",
		"operator", "started_at_ms", "finished_at_ms", "created_at", "updated_at",
	})
	assertTableExists(t, db, "robot_task_event", []string{
		"id", "run_id", "from_status", "to_status", "state_value", "message", "created_at",
	})

	var legacy int64
	if err := db.Raw(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'robot_task'`).
		Scan(&legacy).Error; err != nil {
		t.Fatalf("query legacy table: %v", err)
	}
	if legacy != 0 {
		t.Fatal("旧的 robot_task 表不应存在")
	}

	for _, idx := range []string{
		"idx_robot_task_def_name",
		"idx_robot_task_def_target",
		"idx_robot_task_def_created",
		"idx_robot_task_run_status",
		"idx_robot_task_run_target",
		"idx_robot_task_run_created",
		"idx_robot_task_run_def",
		"idx_robot_task_run_active_device",
		"idx_robot_task_run_goal",
		"idx_robot_task_event_run",
	} {
		var n int64
		if err := db.Raw(
			"SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?", idx).Scan(&n).Error; err != nil {
			t.Fatalf("query index %s: %v", idx, err)
		}
		if n != 1 {
			t.Fatalf("缺少索引 %s", idx)
		}
	}

	// 任务定义名称全局唯一。
	if err := db.Exec(`INSERT INTO robot_task_def (id, name, target_device_id)
		VALUES ('d1', '1 号工位取料', 'dev-1')`).Error; err != nil {
		t.Fatalf("insert def: %v", err)
	}
	if err := db.Exec(`INSERT INTO robot_task_def (id, name, target_device_id)
		VALUES ('d2', '1 号工位取料', 'dev-2')`).Error; err == nil {
		t.Error("重复任务定义名称应当被唯一索引拒绝")
	}

	insertRun := func(id, status, name string) error {
		return db.Exec(`INSERT INTO robot_task_run
			(id, task_def_id, task_name, status, target_device_id)
			VALUES (?, 'd1', ?, ?, 'dev-1')`, id, name, status).Error
	}
	// 执行记录的 task_name 只是快照，允许重名。
	// 同一设备只允许一条未结束执行（PENDING/RUNNING）。
	if err := insertRun("r1", "RUNNING", "1 号工位取料"); err != nil {
		t.Fatalf("insert running: %v", err)
	}
	if err := insertRun("r2", "PENDING", "1 号工位取料"); err == nil {
		t.Error("同一设备第二条未结束执行应当被唯一索引拒绝")
	}
	// 终态执行不占槽位，且名称快照可重复。
	if err := db.Exec(`UPDATE robot_task_run SET status = 'SUCCEEDED' WHERE id = 'r1'`).Error; err != nil {
		t.Fatalf("finish r1: %v", err)
	}
	if err := insertRun("r3", "PENDING", "1 号工位取料"); err != nil {
		t.Errorf("终态之后应允许创建新执行: %v", err)
	}

	var applied int64
	if err := db.Raw("SELECT COUNT(*) FROM schema_migrations WHERE version = ?",
		"039_robot_task.sql").Scan(&applied).Error; err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	if applied != 1 {
		t.Fatalf("039_robot_task.sql 未被记入 schema_migrations，实际 %d 条", applied)
	}
	if err := runMigrations(db); err != nil {
		t.Fatalf("重复执行迁移应幂等，实际报错：%v", err)
	}
}
