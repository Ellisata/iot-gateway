-- 机器人任务编排：任务从创建到终态的可持久化状态机与事件轨迹。
--
-- 任务本身只保存「下发什么 + 看哪个状态点」，不保存机器人轨迹与关节运动。
-- 执行状态由采集引擎轮询状态点位后经 RecordSink 回灌给 taskengine。
CREATE TABLE IF NOT EXISTS robot_task (
    id                  TEXT PRIMARY KEY,                -- 任务 ID，UUID v7，创建时生成
    task_type           TEXT NOT NULL,                   -- 业务任务类型（如 cnc_unloading），仅用于筛选与展示
    status              TEXT NOT NULL DEFAULT 'PENDING', -- PENDING / RUNNING / SUCCEEDED / FAILED / TIMEOUT / CANCELLED
    source_device_id    TEXT NOT NULL DEFAULT '',        -- 触发任务的来源设备 ID（如 CNC），可为空
    target_device_id    TEXT NOT NULL,                   -- 执行任务的机器人设备 ID
    target_device_code  TEXT NOT NULL DEFAULT '',        -- 目标设备编码，创建时冗余保存，设备改名后仍可追溯
    target_device_name  TEXT NOT NULL DEFAULT '',        -- 目标设备名称，创建时冗余保存
    status_address_id   TEXT NOT NULL,                   -- 机器人上报执行状态的只读点位 ID（ROS 2 为 action:/名称#_state）
    command_items_json  TEXT NOT NULL DEFAULT '[]',      -- 下发项 JSON 数组 [{deviceAddressId,value}]
    cancel_address_id   TEXT NOT NULL DEFAULT '',        -- 取消点位 ID，为空时执行中的任务不允许取消
    timeout_ms          INTEGER NOT NULL DEFAULT 60000,  -- 从下发成功起算的执行时限（毫秒），0 表示不判超时
    deadline_at_ms      INTEGER NOT NULL DEFAULT 0,      -- 截止时间（Unix 毫秒），RUNNING 时写入，终态清零
    last_state          TEXT NOT NULL DEFAULT '',        -- 最近一次从状态点读到的原始值（如 EXECUTING），供排障
    message             TEXT NOT NULL DEFAULT '',        -- 失败/取消/超时的原因或补充说明
    source              TEXT NOT NULL DEFAULT 'api',     -- 创建来源：admin / openapi / api 等
    operator            TEXT NOT NULL DEFAULT '',        -- 操作人（管理端用户名或 openapi）
    started_at_ms       INTEGER NOT NULL DEFAULT 0,      -- 进入 RUNNING 的时刻（Unix 毫秒），用于丢弃旧状态记录
    finished_at_ms      INTEGER NOT NULL DEFAULT 0,      -- 进入终态的时刻（Unix 毫秒），未结束为 0
    created_at          TEXT DEFAULT (datetime('now','localtime')), -- 创建时间（本地时间）
    updated_at          TEXT DEFAULT (datetime('now','localtime'))  -- 最后更新时间（本地时间）
);

CREATE INDEX IF NOT EXISTS idx_robot_task_status ON robot_task(status);
CREATE INDEX IF NOT EXISTS idx_robot_task_target ON robot_task(target_device_id);
CREATE INDEX IF NOT EXISTS idx_robot_task_created ON robot_task(created_at);
-- 同一设备最多一条未结束任务。机器人作业单元一次只执行一个任务，并发下发会
-- 互相覆盖工位状态。服务层先查，唯一索引兜底并发创建。
CREATE UNIQUE INDEX IF NOT EXISTS idx_robot_task_active_device
    ON robot_task(target_device_id) WHERE status IN ('PENDING', 'RUNNING');

-- 任务状态迁移事件：每次状态变化一条，任务主表只保留当前状态。
CREATE TABLE IF NOT EXISTS robot_task_event (
    id          TEXT PRIMARY KEY,                -- 事件 ID，UUID v7
    task_id     TEXT NOT NULL,                   -- 所属任务 ID
    from_status TEXT NOT NULL DEFAULT '',        -- 迁移前状态，首条事件为空
    to_status   TEXT NOT NULL,                   -- 迁移后状态
    state_value TEXT NOT NULL DEFAULT '',        -- 触发本次迁移的状态点原始值（如 SUCCEEDED）
    message     TEXT NOT NULL DEFAULT '',        -- 迁移原因或错误信息
    created_at  TEXT DEFAULT (datetime('now','localtime')) -- 事件时间（本地时间）
);

CREATE INDEX IF NOT EXISTS idx_robot_task_event_task ON robot_task_event(task_id, created_at);
