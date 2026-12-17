-- 机器人任务编排：可复用任务定义 + 每次执行记录 + 状态迁移事件。
--
-- 任务定义保存「做什么」（目标设备、动作/goal 或命令点位、超时），可编辑、
-- 名称全局唯一；执行记录保存「这一次执行」的参数快照与生命周期，定义后续
-- 编辑/删除不影响历史，重新执行按快照重放。
--
-- 两种执行模式由定义/快照里的 action_name 是否为空区分：
--   - 点位模式：下发命令点位，从状态点位判定完成（ROS 2 为 action:/名称#_state）；
--   - 动作模式：action_name 非空，taskengine 直接经 driver.Actioner 提交 goal，
--     按 goal_id 轮询状态，不再依赖 action 状态点位采集。
CREATE TABLE IF NOT EXISTS robot_task_def (
    id                  TEXT PRIMARY KEY,                -- 定义 ID，UUID v7
    name                TEXT NOT NULL,                   -- 任务名称，全局唯一
    source_device_id    TEXT NOT NULL DEFAULT '',        -- 可选：触发任务的来源设备 ID
    target_device_id    TEXT NOT NULL,                   -- 执行任务的机器人设备 ID
    target_device_code  TEXT NOT NULL DEFAULT '',        -- 保存时冗余的设备编码，展示用
    target_device_name  TEXT NOT NULL DEFAULT '',        -- 保存时冗余的设备名称，展示用
    status_address_id   TEXT NOT NULL DEFAULT '',        -- 点位模式状态点位；动作模式可为空
    command_items_json  TEXT NOT NULL DEFAULT '[]',      -- 点位模式下发项 JSON [{deviceAddressId,value}]
    cancel_address_id   TEXT NOT NULL DEFAULT '',        -- 点位模式取消点位
    action_name         TEXT NOT NULL DEFAULT '',        -- 动作模式驱动动作名；非空即走 driver.Actioner
    goal_json           TEXT NOT NULL DEFAULT '',        -- 动作模式 goal JSON；空串表示使用驱动目标模板
    timeout_ms          INTEGER NOT NULL DEFAULT 60000,  -- 执行时限（毫秒），0 表示默认 60000
    created_at          TEXT DEFAULT (datetime('now','localtime')),
    updated_at          TEXT DEFAULT (datetime('now','localtime'))
);

-- 任务名称全局唯一，服务层先查，唯一索引兜底并发创建。
CREATE UNIQUE INDEX IF NOT EXISTS idx_robot_task_def_name ON robot_task_def(name);
CREATE INDEX IF NOT EXISTS idx_robot_task_def_target ON robot_task_def(target_device_id);
CREATE INDEX IF NOT EXISTS idx_robot_task_def_created ON robot_task_def(created_at);

CREATE TABLE IF NOT EXISTS robot_task_run (
    id                  TEXT PRIMARY KEY,                -- 执行记录 ID，UUID v7
    task_def_id         TEXT NOT NULL DEFAULT '',        -- 来源定义 ID；内联执行或定义已删除时仍保留原值
    task_name           TEXT NOT NULL DEFAULT '',        -- 执行时的任务名称快照（不唯一）
    status              TEXT NOT NULL DEFAULT 'PENDING', -- PENDING / RUNNING / SUCCEEDED / FAILED / TIMEOUT / CANCELLED
    -- 以下为触发时的定义参数快照，定义后续编辑/删除不影响历史记录
    source_device_id    TEXT NOT NULL DEFAULT '',
    target_device_id    TEXT NOT NULL,
    target_device_code  TEXT NOT NULL DEFAULT '',
    target_device_name  TEXT NOT NULL DEFAULT '',
    status_address_id   TEXT NOT NULL DEFAULT '',
    command_items_json  TEXT NOT NULL DEFAULT '[]',
    cancel_address_id   TEXT NOT NULL DEFAULT '',
    action_name         TEXT NOT NULL DEFAULT '',
    goal_json           TEXT NOT NULL DEFAULT '',
    timeout_ms          INTEGER NOT NULL DEFAULT 60000,
    -- 以下为运行期字段
    goal_id             TEXT NOT NULL DEFAULT '',        -- 驱动返回的 goal 句柄，用于状态查询与取消
    last_feedback_json  TEXT NOT NULL DEFAULT '',        -- 最近一次动作反馈 JSON 快照，供排障与前端展示
    result_json         TEXT NOT NULL DEFAULT '',        -- 动作终态结果 JSON（驱动提供时写入）
    deadline_at_ms      INTEGER NOT NULL DEFAULT 0,      -- 截止时间（Unix 毫秒），RUNNING 时写入，终态清零
    last_state          TEXT NOT NULL DEFAULT '',        -- 最近一次读到的原始状态值（如 EXECUTING），供排障
    message             TEXT NOT NULL DEFAULT '',        -- 失败/取消/超时的原因或补充说明
    source              TEXT NOT NULL DEFAULT 'api',     -- 创建来源：admin / openapi / api 等
    operator            TEXT NOT NULL DEFAULT '',        -- 操作人（管理端用户名或 openapi）
    started_at_ms       INTEGER NOT NULL DEFAULT 0,      -- 进入 RUNNING 的时刻（Unix 毫秒），用于丢弃旧状态记录
    finished_at_ms      INTEGER NOT NULL DEFAULT 0,      -- 进入终态的时刻（Unix 毫秒），未结束为 0
    created_at          TEXT DEFAULT (datetime('now','localtime')),
    updated_at          TEXT DEFAULT (datetime('now','localtime'))
);

CREATE INDEX IF NOT EXISTS idx_robot_task_run_status ON robot_task_run(status);
CREATE INDEX IF NOT EXISTS idx_robot_task_run_target ON robot_task_run(target_device_id);
CREATE INDEX IF NOT EXISTS idx_robot_task_run_created ON robot_task_run(created_at);
CREATE INDEX IF NOT EXISTS idx_robot_task_run_def ON robot_task_run(task_def_id);
-- 同一设备最多一条未结束执行（跨所有定义与内联执行）。机器人作业单元一次只执行
-- 一个作业，并发下发会互相覆盖工位状态。服务层先查，唯一索引兜底并发创建。
CREATE UNIQUE INDEX IF NOT EXISTS idx_robot_task_run_active_device
    ON robot_task_run(target_device_id) WHERE status IN ('PENDING', 'RUNNING');

-- 动作模式按 goal_id 查询/取消；只索引非空值，避免所有点位模式任务都进索引。
CREATE INDEX IF NOT EXISTS idx_robot_task_run_goal
    ON robot_task_run(goal_id) WHERE goal_id <> '';

-- 执行状态迁移事件：每次状态变化一条，执行记录主表只保留当前状态。
CREATE TABLE IF NOT EXISTS robot_task_event (
    id          TEXT PRIMARY KEY,                -- 事件 ID，UUID v7
    run_id      TEXT NOT NULL,                   -- 所属执行记录 ID
    from_status TEXT NOT NULL DEFAULT '',        -- 迁移前状态，首条事件为空
    to_status   TEXT NOT NULL,                   -- 迁移后状态
    state_value TEXT NOT NULL DEFAULT '',        -- 触发本次迁移的状态点原始值（如 SUCCEEDED）
    message     TEXT NOT NULL DEFAULT '',        -- 迁移原因或错误信息
    created_at  TEXT DEFAULT (datetime('now','localtime')) -- 事件时间（本地时间）
);

CREATE INDEX IF NOT EXISTS idx_robot_task_event_run ON robot_task_event(run_id, created_at);
