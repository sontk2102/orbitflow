export const TYPE_COLORS: Record<string, string> = {
  delay: '#8b9dc3', compute_hash: '#a78bfa', transform_json: '#38bdf8', flaky: '#fbbf24',
  always_fail: '#f87171', http_probe: '#34d399', webhook_mock: '#f472b6', echo: '#94a3b8',
};
export const STATUS_COLORS: Record<string, string> = {
  pending: '#64748b', ready: '#38bdf8', running: '#facc15', retry_wait: '#fb923c',
  succeeded: '#4ade80', dead_letter: '#f87171', skipped: '#475569', cancelled: '#475569',
  discarded: '#475569', failed: '#f87171', online: '#4ade80', offline: '#f87171',
};
export const STATUS_LABEL: Record<string, string> = {
  pending: 'Pending', ready: 'Ready', running: 'Running', retry_wait: 'Retry wait',
  succeeded: 'Succeeded', dead_letter: 'Dead letter', skipped: 'Skipped', cancelled: 'Cancelled',
  discarded: 'Discarded', failed: 'Failed', online: 'Online', offline: 'Offline',
};
