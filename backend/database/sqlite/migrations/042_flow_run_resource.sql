-- 流程级互斥资源租约（任务调度引擎 P2）。
--
-- 一行表示某条 RUNNING 执行正在持有某个互斥资源；表只保存活跃租约：
-- 流程进入终态/取消即删除对应行，申请时按全部资源一次性写入（全有或全无，
-- 多行 INSERT 单语句原子），避免两条流程各占一半互相等待的死锁。
-- resource 唯一索引保证同一资源同时只有一个持有者，也作为并发争抢的兜底
-- （与 robot_task_run 的活跃设备唯一索引同一思路）。
CREATE TABLE IF NOT EXISTS flow_run_resource (
    run_id      TEXT NOT NULL,      -- 持有租约的流程执行 ID（flow_run.id）
    resource    TEXT NOT NULL,      -- 互斥资源名（自由命名，如 robot-a / cnc-1）
    acquired_at TEXT NOT NULL DEFAULT (datetime('now','localtime')),
    PRIMARY KEY (run_id, resource)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_flow_run_resource_active
    ON flow_run_resource(resource);
