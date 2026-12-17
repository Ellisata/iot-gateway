// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package sqlite

import "testing"

// TestMigration042FlowRunResourceSchema 钉住流程级互斥资源租约表：
// 同一资源同时只能被一个执行持有，同一执行不能重复占用同一资源。
func TestMigration042FlowRunResourceSchema(t *testing.T) {
	db := newTestDB(t)

	assertTableExists(t, db, "flow_run_resource", []string{"run_id", "resource", "acquired_at"})

	for _, idx := range []string{"idx_flow_run_resource_active"} {
		var n int64
		if err := db.Raw(
			"SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?", idx).Scan(&n).Error; err != nil {
			t.Fatalf("query index %s: %v", idx, err)
		}
		if n != 1 {
			t.Fatalf("缺少索引 %s", idx)
		}
	}

	if err := db.Exec(`INSERT INTO flow_run_resource (run_id, resource) VALUES ('r1', 'robot-a')`).Error; err != nil {
		t.Fatalf("insert lease: %v", err)
	}
	if err := db.Exec(`INSERT INTO flow_run_resource (run_id, resource) VALUES ('r2', 'robot-a')`).Error; err == nil {
		t.Error("同一资源被第二个执行占用应当被唯一索引拒绝")
	}
	if err := db.Exec(`INSERT INTO flow_run_resource (run_id, resource) VALUES ('r2', 'robot-b')`).Error; err != nil {
		t.Errorf("不同资源应允许不同执行持有: %v", err)
	}
	if err := db.Exec(`INSERT INTO flow_run_resource (run_id, resource) VALUES ('r1', 'robot-a')`).Error; err == nil {
		t.Error("同一执行重复占用同一资源应当被主键拒绝")
	}

	var applied int64
	if err := db.Raw("SELECT COUNT(*) FROM schema_migrations WHERE version = ?",
		"042_flow_run_resource.sql").Scan(&applied).Error; err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	if applied != 1 {
		t.Fatalf("042_flow_run_resource.sql 未被记入 schema_migrations，实际 %d 条", applied)
	}
	if err := runMigrations(db); err != nil {
		t.Fatalf("重复执行迁移应幂等，实际报错：%v", err)
	}
}
