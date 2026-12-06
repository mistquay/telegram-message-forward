-- +goose Up
-- 概览、渠道成功率等按时间窗统计投递任务（created_at >= ?，不限状态）。
-- 已有的 idx_delivery_tasks_terminal_created_id 是终态部分索引，这类查询用不上，只能全表扫描。
-- INCLUDE status/sink_id 让统计查询走仅索引扫描。
CREATE INDEX idx_delivery_tasks_created_at ON delivery_tasks (created_at) INCLUDE (status, sink_id);

-- +goose Down
DROP INDEX idx_delivery_tasks_created_at;
