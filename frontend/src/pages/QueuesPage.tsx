import { useState } from 'react';
import { StateBox } from '../components/StateBox';
import { STATUS_COLORS } from '../components/status';
import { useData } from '../hooks/useData';
import { api } from '../lib/api';
import { fmtDate, shortId, truncate } from '../lib/format';
import type { Overview, Task } from '../lib/types';
import type { Ctx } from './context';

/* ---------------- Queues & DLQ ---------------- */
export function QueuesPage({ ctx }: { ctx: Ctx }) {
  const overview = useData(() => api<Overview>('/overview'), [ctx.tick]);
  const dlq = useData(() => api<{ items: Task[] }>('/dlq'), [ctx.tick]);
  const [busy, setBusy] = useState('');
  const act = async (t: Task, kind: 'replay' | 'discard') => {
    const msg = kind === 'replay'
      ? `Replay task "${t.node_id}"? Task sẽ quay lại hàng đợi với attempt mới.`
      : `Discard task "${t.node_id}"? Task sẽ bị bỏ hẳn, không chạy lại nữa.`;
    if (!window.confirm(msg)) return;
    setBusy(t.id + kind);
    try { await api(`/dlq/${t.id}/${kind}`, { method: 'POST', body: '{}' }); ctx.toast(kind === 'replay' ? 'Đã replay task từ DLQ' : 'Đã discard task'); void dlq.reload(); }
    catch (e) { ctx.toast(e instanceof Error ? e.message : 'Thao tác thất bại', 'err'); }
    finally { setBusy(''); }
  };
  const queue = overview.data?.queue || [];
  const maxQ = Math.max(1, ...queue.map((q) => q.count));
  const items = dlq.data?.items || [];
  return (
    <div className="page">
      <div className="page-head"><div><h1>Queues & Dead-Letter</h1><p className="muted">Task fail hết số attempt sẽ vào DLQ. Replay để chạy lại sau khi sửa nguyên nhân, Discard để bỏ hẳn.</p></div></div>
      <section className="card">
        <h2>Queue counts</h2>
        {queue.length === 0 && <p className="muted">Chưa có task nào.</p>}
        {queue.map((q) => (
          <div key={q.status} className="qbar-row">
            <span className="qbar-label"><i style={{ background: STATUS_COLORS[q.status] || '#94a3b8' }} />{q.status}</span>
            <span className="qbar-track"><span className="qbar-fill" style={{ width: `${(q.count / maxQ) * 100}%`, background: STATUS_COLORS[q.status] || '#94a3b8' }} /></span>
            <strong>{q.count}</strong>
          </div>
        ))}
      </section>
      <section className="card table-card">
        <h2 className="pad">Dead-letter queue ({items.length})</h2>
        <StateBox loading={dlq.loading} error={dlq.error} empty={!dlq.loading && !items.length ? 'DLQ trống — không có task nào chết. Thử template "Retry / DLQ demo" để thấy nó hoạt động.' : undefined} />
        {items.length > 0 && (
          <div className="table-wrap"><table>
            <thead><tr><th>Workflow</th><th>Node</th><th>Attempt</th><th>Error</th><th>Thời gian</th><th>Thao tác</th></tr></thead>
            <tbody>
              {items.map((t) => (
                <tr key={t.id}>
                  <td><button className="link-btn" onClick={() => ctx.openRun(t.run_id)}>{t.workflow_name || shortId(t.run_id)}</button></td>
                  <td><strong>{t.label || t.node_id}</strong><div className="muted mono small">{t.node_id} · {t.type}</div></td>
                  <td>{t.attempt}/{t.max_attempts}</td>
                  <td className="err-text small" title={t.error || ''}>{truncate(t.error, 180)}</td>
                  <td className="muted">{fmtDate(t.finished_at || t.available_at)}</td>
                  <td><div className="btn-row nowrap">
                    <button className="btn btn-sm btn-primary" disabled={!!busy} onClick={() => void act(t, 'replay')}>Replay</button>
                    <button className="btn btn-sm btn-danger-ghost" disabled={!!busy} onClick={() => void act(t, 'discard')}>Discard</button>
                  </div></td>
                </tr>
              ))}
            </tbody>
          </table></div>
        )}
      </section>
    </div>
  );
}
