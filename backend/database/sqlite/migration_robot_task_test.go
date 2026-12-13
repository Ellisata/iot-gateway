// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package sqlite

import "testing"

// TestMigration039RobotTaskSchema 钉住机器人任务迁移在真实 SQL 路径上建出的结构。
func TestMigration039RobotTaskSchema(t *testing.T) {
	db := newTestDB(t)

	assertTableExists(t, db, "robot_task", []string{
		"id", "task_type", "status", "source_device_id", "target_device_id",
		"target_device_code", "target_device_name", "status_address_id",
		"command_items_json", "cancel_address_id", "timeout_ms", "deadline_at_ms",
		"last_state", "message", "source", "operator", "started_at_ms",
		"finished_at_ms", "created_at", "updated_at",
		"action_name", "goal_json", "goal_id", "last_feedback_json", "result_json",
	})
	assertTableExists(t, db, "robot_task_event", []string{
		"id", "task_id", "from_status", "to_status", "state_value", "message", "created_at",
	})

	for _, idx := range []string{
		"idx_robot_task_status",
		"idx_robot_task_target",
		"idx_robot_task_created",
		"idx_robot_task_active_device",
		"idx_robot_task_event_task",
		"idx_robot_task_goal",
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

	insert := func(id, status string) error {
		return db.Exec(`INSERT INTO robot_task
			(id, task_type, status, target_device_id, status_address_id)
			VALUES (?, 'pick', ?, 'dev-1', 'state-1')`, id, status).Error
	}
	// 同一设备只允许一条未结束任务（PENDING/RUNNING）。
	if err := insert("t1", "RUNNING"); err != nil {
		t.Fatalf("insert running: %v", err)
	}
	if err := insert("t2", "PENDING"); err == nil {
		t.Error("同一设备第二条未结束任务应当被唯一索引拒绝")
	}
	// 终态任务不占槽位。
	if err := db.Exec(`UPDATE robot_task SET status = 'SUCCEEDED' WHERE id = 't1'`).Error; err != nil {
		t.Fatalf("finish t1: %v", err)
	}
	if err := insert("t3", "PENDING"); err != nil {
		t.Errorf("终态之后应允许创建新任务: %v", err)
	}

	for _, version := range []string{"039_robot_task.sql", "040_robot_task_action.sql"} {
		var applied int64
		if err := db.Raw("SELECT COUNT(*) FROM schema_migrations WHERE version = ?",
			version).Scan(&applied).Error; err != nil {
			t.Fatalf("query schema_migrations: %v", err)
		}
		if applied != 1 {
			t.Fatalf("%s 未被记入 schema_migrations，实际 %d 条", version, applied)
		}
	}
	if err := runMigrations(db); err != nil {
		t.Fatalf("重复执行迁移应幂等，实际报错：%v", err)
	}
}
