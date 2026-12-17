-- 流程报警触发（任务调度引擎 P3）。
--
-- 一行表示「某类报警事件发生时拉起指定流程」的配置。过滤字段为 JSON 数组，
-- 空数组表示不限制；on_status 取 active（报警发生）/ cleared（报警恢复）/ any。
CREATE TABLE IF NOT EXISTS flow_alarm_trigger (
    id                TEXT PRIMARY KEY,
    name              TEXT NOT NULL,
    description       TEXT NOT NULL DEFAULT '',
    flow_id           TEXT NOT NULL DEFAULT '',            -- 目标流程定义 ID
    flow_name         TEXT NOT NULL DEFAULT '',            -- 流程名称快照
    on_status         TEXT NOT NULL DEFAULT 'active',      -- active | cleared | any
    alarm_types_json  TEXT NOT NULL DEFAULT '[]',          -- ["offline","quality","threshold","recover"]
    target_types_json TEXT NOT NULL DEFAULT '[]',          -- ["device","channel","point","point_threshold"]
    levels_json       TEXT NOT NULL DEFAULT '[]',          -- ["warning","critical",...]
    params_json       TEXT NOT NULL DEFAULT '{}',          -- 每次触发合并进流程参数的 JSON 对象
    status            INTEGER NOT NULL DEFAULT 1,          -- 1 启用 0 停用
    last_fired_at_ms  INTEGER NOT NULL DEFAULT 0,
    last_run_id       TEXT NOT NULL DEFAULT '',
    last_error        TEXT NOT NULL DEFAULT '',
    created_at        TEXT NOT NULL DEFAULT (datetime('now','localtime')),
    updated_at        TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_flow_alarm_trigger_name ON flow_alarm_trigger(name);
CREATE INDEX IF NOT EXISTS idx_flow_alarm_trigger_flow ON flow_alarm_trigger(flow_id);
CREATE INDEX IF NOT EXISTS idx_flow_alarm_trigger_status ON flow_alarm_trigger(status);
