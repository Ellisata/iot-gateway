// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Edwin and iot-gateway contributors

package sqlite

import "testing"

// TestMigration040FlowSchema 钉住任务调度引擎（流程）迁移建出的结构：
// flow_def / flow_run / flow_step_run / flow_event，以及 trigger_rule 的动作类型列。
func TestMigration040FlowSchema(t *testing.T) {
	db := newTestDB(t)

	assertTableExists(t, db, "flow_def", []string{
		"id", "name", "description", "status", "definition_json", "version",
		"created_at", "updated_at",
	})
	assertTableExists(t, db, "flow_run", []string{
		"id", "flow_id", "flow_name", "definition_json", "params_json", "status",
		"current_step_id", "context_json", "failure_reason", "message", "source",
		"operator", "started_at_ms", "finished_at_ms", "created_at", "updated_at",
	})
	assertTableExists(t, db, "flow_step_run", []string{
		"id", "run_id", "step_id", "step_name", "step_type", "status", "attempt",
		"config_json", "output_json", "external_ref", "message", "started_at_ms",
		"finished_at_ms", "created_at", "updated_at",
	})
	assertTableExists(t, db, "flow_event", []string{
		"id", "run_id", "step_id", "from_status", "to_status", "message", "created_at",
	})
	assertTableExists(t, db, "trigger_rule", []string{
		"id", "name", "action_type", "flow_id", "action_device_id", "target_channel_id",
	})

	for _, idx := range []string{
		"idx_flow_def_name",
		"idx_flow_def_status",
		"idx_flow_run_status",
		"idx_flow_run_flow",
		"idx_flow_run_created",
		"idx_flow_step_run_unique",
		"idx_flow_step_run_run",
		"idx_flow_step_run_status",
		"idx_flow_event_run",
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

	// 流程名称全局唯一。
	if err := db.Exec(`INSERT INTO flow_def (id, name) VALUES ('f1', 'CNC 上下料')`).Error; err != nil {
		t.Fatalf("insert flow def: %v", err)
	}
	if err := db.Exec(`INSERT INTO flow_def (id, name) VALUES ('f2', 'CNC 上下料')`).Error; err == nil {
		t.Error("重复流程名称应当被唯一索引拒绝")
	}

	// 同一流程执行内步骤 ID 唯一；(run_id, step_id) 唯一索引兜底。
	if err := db.Exec(`INSERT INTO flow_run (id, flow_id, flow_name) VALUES ('r1', 'f1', 'CNC 上下料')`).Error; err != nil {
		t.Fatalf("insert flow run: %v", err)
	}
	insertStep := func(id, stepID string) error {
		return db.Exec(`INSERT INTO flow_step_run (id, run_id, step_id, step_type) VALUES (?, 'r1', ?, 'delay')`,
			id, stepID).Error
	}
	if err := insertStep("s1", "wait"); err != nil {
		t.Fatalf("insert step: %v", err)
	}
	if err := insertStep("s2", "wait"); err == nil {
		t.Error("同一执行内重复 step_id 应当被唯一索引拒绝")
	}
	if err := insertStep("s3", "load"); err != nil {
		t.Errorf("不同 step_id 应允许: %v", err)
	}

	// 旧库触发行 action_type 有默认值（push_channel）。
	if err := db.Exec(`INSERT INTO trigger_rule (id, name, action_device_id, target_channel_id)
		VALUES ('tr1', 'legacy', 'dev-1', 'ch-1')`).Error; err != nil {
		t.Fatalf("insert legacy trigger rule: %v", err)
	}
	var actionType string
	if err := db.Raw(`SELECT action_type FROM trigger_rule WHERE id = 'tr1'`).Scan(&actionType).Error; err != nil {
		t.Fatal(err)
	}
	if actionType != "push_channel" {
		t.Fatalf("action_type 默认值 = %q，期望 push_channel", actionType)
	}

	var applied int64
	if err := db.Raw("SELECT COUNT(*) FROM schema_migrations WHERE version = ?",
		"040_flow.sql").Scan(&applied).Error; err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	if applied != 1 {
		t.Fatalf("040_flow.sql 未被记入 schema_migrations，实际 %d 条", applied)
	}
	if err := runMigrations(db); err != nil {
		t.Fatalf("重复执行迁移应幂等，实际报错：%v", err)
	}
}
