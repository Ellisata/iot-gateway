-- 通用任务流程（任务调度引擎 P1）：可复用流程定义 + 每次执行记录 + 步骤执行记录 + 事件。
--
-- 流程定义保存步骤编排（顺序 + 失败分支），每次执行对定义快照后由 flowengine 推进；
-- 定义后续编辑/删除不影响历史执行。步骤执行记录每个步骤一行，外部句柄（如机器人
-- 任务执行 ID）落 external_ref 供重启后恢复跟踪。
--
-- 同时扩展事件触发规则：动作类型 action_type 支持 push_channel（默认，原行为）
-- 与 flow（执行一个流程定义，flow_id 指向 flow_def.id）。
CREATE TABLE IF NOT EXISTS flow_def (
    id              TEXT PRIMARY KEY,                      -- 定义 ID，UUID v7
    name            TEXT NOT NULL,                         -- 流程名称，全局唯一
    description     TEXT NOT NULL DEFAULT '',
    status          INTEGER NOT NULL DEFAULT 1,            -- 1 启用 / 0 停用
    definition_json TEXT NOT NULL DEFAULT '{"steps":[]}',  -- 流程定义快照（steps 数组）
    version         INTEGER NOT NULL DEFAULT 1,            -- 每次更新 +1
    created_at      TEXT DEFAULT (datetime('now','localtime')),
    updated_at      TEXT DEFAULT (datetime('now','localtime'))
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_flow_def_name ON flow_def(name);
CREATE INDEX IF NOT EXISTS idx_flow_def_status ON flow_def(status);

CREATE TABLE IF NOT EXISTS flow_run (
    id              TEXT PRIMARY KEY,                      -- 执行 ID，UUID v7
    flow_id         TEXT NOT NULL DEFAULT '',              -- 来源流程 ID；定义已删除时仍保留原值
    flow_name       TEXT NOT NULL DEFAULT '',              -- 执行时的流程名称快照
    definition_json TEXT NOT NULL DEFAULT '',              -- 执行时的流程定义快照
    params_json     TEXT NOT NULL DEFAULT '{}',            -- 触发参数快照
    status          TEXT NOT NULL DEFAULT 'PENDING',       -- PENDING / RUNNING / SUCCEEDED / FAILED / CANCELLED
    current_step_id TEXT NOT NULL DEFAULT '',              -- 当前（或最后停留的）步骤 ID
    context_json    TEXT NOT NULL DEFAULT '{}',            -- 步骤输出汇总 {"steps":{"<stepId>":{...}}}
    failure_reason  TEXT NOT NULL DEFAULT '',              -- 首次失败原因；非空表示已进入失败分支
    message         TEXT NOT NULL DEFAULT '',              -- 终态原因或补充说明
    source          TEXT NOT NULL DEFAULT 'api',           -- admin / openapi / trigger / api
    operator        TEXT NOT NULL DEFAULT '',
    started_at_ms   INTEGER NOT NULL DEFAULT 0,            -- 进入 RUNNING 的时刻（Unix 毫秒）
    finished_at_ms  INTEGER NOT NULL DEFAULT 0,            -- 进入终态的时刻（Unix 毫秒），未结束为 0
    created_at      TEXT DEFAULT (datetime('now','localtime')),
    updated_at      TEXT DEFAULT (datetime('now','localtime'))
);

CREATE INDEX IF NOT EXISTS idx_flow_run_status ON flow_run(status);
CREATE INDEX IF NOT EXISTS idx_flow_run_flow ON flow_run(flow_id);
CREATE INDEX IF NOT EXISTS idx_flow_run_created ON flow_run(created_at);

CREATE TABLE IF NOT EXISTS flow_step_run (
    id             TEXT PRIMARY KEY,                       -- 步骤执行 ID，UUID v7
    run_id         TEXT NOT NULL,                          -- 所属流程执行 ID
    step_id        TEXT NOT NULL,                          -- 步骤定义 ID（流程内唯一）
    step_name      TEXT NOT NULL DEFAULT '',
    step_type      TEXT NOT NULL,                          -- robot_task / write_point / delay
    status         TEXT NOT NULL DEFAULT 'RUNNING',        -- RUNNING / SUCCEEDED / FAILED / CANCELLED
    attempt        INTEGER NOT NULL DEFAULT 1,             -- 第几次执行（P1 恒为 1）
    config_json    TEXT NOT NULL DEFAULT '',               -- 步骤配置快照
    output_json    TEXT NOT NULL DEFAULT '',               -- 步骤输出 JSON
    external_ref   TEXT NOT NULL DEFAULT '',               -- 异步外部句柄（如 robotTaskRunId）
    branch_id      TEXT NOT NULL DEFAULT '',               -- 并行分支标识（"<forkId>#<分支序号>"，主路径与 join 为空）
    message        TEXT NOT NULL DEFAULT '',               -- 失败/取消原因或补充说明
    started_at_ms  INTEGER NOT NULL DEFAULT 0,
    finished_at_ms INTEGER NOT NULL DEFAULT 0,
    created_at     TEXT DEFAULT (datetime('now','localtime')),
    updated_at     TEXT DEFAULT (datetime('now','localtime'))
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_flow_step_run_unique ON flow_step_run(run_id, step_id);
CREATE INDEX IF NOT EXISTS idx_flow_step_run_run ON flow_step_run(run_id);
CREATE INDEX IF NOT EXISTS idx_flow_step_run_status ON flow_step_run(status);
CREATE INDEX IF NOT EXISTS idx_flow_step_run_branch ON flow_step_run(run_id, branch_id);

CREATE TABLE IF NOT EXISTS flow_event (
    id          TEXT PRIMARY KEY,                          -- 事件 ID，UUID v7
    run_id      TEXT NOT NULL,                             -- 所属流程执行 ID
    step_id     TEXT NOT NULL DEFAULT '',                  -- 相关步骤 ID（仅流程级事件为空）
    from_status TEXT NOT NULL DEFAULT '',                  -- 迁移前状态
    to_status   TEXT NOT NULL,                             -- 迁移后状态
    message     TEXT NOT NULL DEFAULT '',
    created_at  TEXT DEFAULT (datetime('now','localtime'))
);

CREATE INDEX IF NOT EXISTS idx_flow_event_run ON flow_event(run_id, created_at);

-- 事件触发规则的动作类型：push_channel（默认）/ flow。
ALTER TABLE trigger_rule ADD COLUMN action_type TEXT NOT NULL DEFAULT 'push_channel';
ALTER TABLE trigger_rule ADD COLUMN flow_id TEXT NOT NULL DEFAULT '';
