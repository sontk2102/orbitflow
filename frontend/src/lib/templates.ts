import type { Definition } from './types';

export interface Template { key: string; name: string; description: string; definition: Definition; }

export const TEMPLATES: Template[] = [
  {
    key: 'etl', name: 'ETL DAG', description: 'Trích xuất → biến đổi JSON → băm kiểm chứng → webhook thông báo. Nhiều nhánh chạy song song.',
    definition: { nodes: [
      { id: 'extract', type: 'echo', label: 'Extract dữ liệu', config: { message: 'extracted 1200 rows' }, depends_on: [], max_attempts: 3, timeout_seconds: 30, priority: 5 },
      { id: 'transform', type: 'transform_json', label: 'Transform JSON', config: { input: { user: 'demo', amount: 1500, currency: 'VND' }, pick: ['user', 'amount'], set: { processed: true } }, depends_on: ['extract'], max_attempts: 3, timeout_seconds: 30 },
      { id: 'hash', type: 'compute_hash', label: 'Hash kiểm chứng', config: { input: 'orbitflow-etl-batch', iterations: 5000 }, depends_on: ['extract'], max_attempts: 2, timeout_seconds: 60 },
      { id: 'notify', type: 'webhook_mock', label: 'Webhook thông báo', config: { payload: { event: 'etl.done' } }, depends_on: ['transform', 'hash'], max_attempts: 3, timeout_seconds: 15 },
    ] },
  },
  {
    key: 'health', name: 'Health-check', description: 'Probe HTTP song song rồi tổng hợp kết quả. Hợp để đặt cron mỗi 5 phút.',
    definition: { nodes: [
      { id: 'probe_api', type: 'http_probe', label: 'Probe API', config: { url: 'https://example.com' }, depends_on: [], max_attempts: 3, timeout_seconds: 10 },
      { id: 'wait', type: 'delay', label: 'Chờ ổn định', config: { ms: 800 }, depends_on: [], max_attempts: 1, timeout_seconds: 10 },
      { id: 'report', type: 'echo', label: 'Báo cáo', config: { message: 'health check finished' }, depends_on: ['probe_api', 'wait'], max_attempts: 1, timeout_seconds: 10 },
    ] },
  },
  {
    key: 'retry', name: 'Retry / DLQ demo', description: 'Node flaky fail 2 lần rồi thành công; node always_fail đi vào DLQ để thử Replay/Discard.',
    definition: { nodes: [
      { id: 'flaky_step', type: 'flaky', label: 'Flaky (fail 2 lần)', config: { fail_times: 2 }, depends_on: [], max_attempts: 5, timeout_seconds: 15 },
      { id: 'doomed', type: 'always_fail', label: 'Luôn fail → DLQ', config: { message: 'demo failure for DLQ' }, depends_on: [], max_attempts: 2, timeout_seconds: 15 },
      { id: 'after_flaky', type: 'echo', label: 'Sau khi retry xong', config: { message: 'flaky recovered' }, depends_on: ['flaky_step'], max_attempts: 1, timeout_seconds: 10 },
    ] },
  },
];

export const TASK_TYPE_HINTS: { type: string; config: string }[] = [
  { type: 'echo', config: '{ "message": "..." }' },
  { type: 'delay', config: '{ "ms": 1000 }' },
  { type: 'compute_hash', config: '{ "input": "...", "iterations": 5000 }' },
  { type: 'transform_json', config: '{ "input": {...}, "pick": ["a"], "set": {"b": 1} }' },
  { type: 'flaky', config: '{ "fail_times": 2 }' },
  { type: 'always_fail', config: '{ "message": "..." }' },
  { type: 'http_probe', config: '{ "url": "https://..." }' },
  { type: 'webhook_mock', config: '{ "payload": {...} }' },
];
