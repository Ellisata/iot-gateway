-- 流程定时调度（任务调度引擎 P2）：按 5 段 cron 表达式周期性拉起流程定义。
--
-- 每次触发以 source=cron、operator=调度名称创建一次 flow_run，参数合并
-- scheduleId/scheduleName/firedAt。运行期只记录最近一次触发结果供观测，
-- 历史执行在 flow_run 里查。按网关本地时区计算触发时刻。
CREATE TABLE IF NOT EXISTS flow_schedule (
    id                TEXT PRIMARY KEY,                    -- 调度 ID，UUID v7
    name              TEXT NOT NULL,                       -- 调度名称，全局唯一
    description       TEXT NOT NULL DEFAULT '',
    flow_id           TEXT NOT NULL DEFAULT '',            -- 目标流程定义 ID
    flow_name         TEXT NOT NULL DEFAULT '',            -- 保存时冗余的流程名称，展示用
    cron_expr         TEXT NOT NULL,                       -- 5 段 cron（分 时 日 月 周）
    params_json       TEXT NOT NULL DEFAULT '{}',          -- 触发参数 JSON
    status            INTEGER NOT NULL DEFAULT 1,          -- 1 启用 / 0 停用
    last_fired_at_ms  INTEGER NOT NULL DEFAULT 0,          -- 最近一次触发的计划时刻（Unix 毫秒）
    last_run_id       TEXT NOT NULL DEFAULT '',            -- 最近一次创建的流程执行 ID
    last_error        TEXT NOT NULL DEFAULT '',            -- 最近一次触发失败原因（成功为空）
    created_at        TEXT DEFAULT (datetime('now','localtime')),
    updated_at        TEXT DEFAULT (datetime('now','localtime'))
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_flow_schedule_name ON flow_schedule(name);
CREATE INDEX IF NOT EXISTS idx_flow_schedule_status ON flow_schedule(status);
CREATE INDEX IF NOT EXISTS idx_flow_schedule_flow ON flow_schedule(flow_id);
