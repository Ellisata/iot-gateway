-- 机器人任务：一等的动作（Action / Goal）模式。
--
-- 039 的任务是「写命令点 + 轮询状态点」。本迁移让任务可以直接提交驱动声明的
-- 动作：action_name 非空即走 driver.Actioner，由 taskengine 按 goal_id 轮询
-- 状态，不再依赖 action:/名称#_state 点位。两条路径共用同一张任务表与状态机。
ALTER TABLE robot_task ADD COLUMN action_name TEXT NOT NULL DEFAULT '';
ALTER TABLE robot_task ADD COLUMN goal_json TEXT NOT NULL DEFAULT '';
ALTER TABLE robot_task ADD COLUMN goal_id TEXT NOT NULL DEFAULT '';
ALTER TABLE robot_task ADD COLUMN last_feedback_json TEXT NOT NULL DEFAULT '';
ALTER TABLE robot_task ADD COLUMN result_json TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_robot_task_goal ON robot_task(goal_id) WHERE goal_id <> '';
