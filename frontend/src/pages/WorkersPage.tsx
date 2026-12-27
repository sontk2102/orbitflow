import { Badge } from '../components/Badge';
import { StateBox } from '../components/StateBox';
import { useData } from '../hooks/useData';
import { api } from '../lib/api';
import { fmtDate, ago, shortId } from '../lib/format';
import type { Worker } from '../lib/types';
import type { Ctx } from './context';

/* ---------------- Workers ---------------- */
export function WorkersPage({ ctx }: { ctx: Ctx }) {
  const { data, error, loading } = useData(() => api<{ items: Worker[] }>('/workers'), [ctx.tick]);
  const items = data?.items || [];
  return (
    <div className="page">
      <div className="page-head"><div><h1>Workers</h1><p className="muted">Worker nhận task qua lease + fencing token; heartbeat quá hạn sẽ bị coi là offline và task được thu hồi.</p></div></div>
      <StateBox loading={loading} error={error} empty={!loading && !items.length ? 'Chưa có worker nào. Khởi động worker process để nó tự đăng ký tại đây.' : undefined} />
      <div className="wf-grid">
        {items.map((w) => (
          <article key={w.id} className="card">
            <div className="wf-top"><h3><span className="dot" style={{ background: w.status === 'online' ? '#4ade80' : '#f87171' }} /> {w.name}</h3><Badge status={w.status} /></div>
            <p className="muted mono small">{w.hostname || '—'} · #{shortId(w.id)}</p>
            <div className="qbar-row">
              <span className="qbar-label">Đang chạy</span>
              <span className="qbar-track"><span className="qbar-fill" style={{ width: `${w.concurrency ? Math.min(100, (w.running_tasks / w.concurrency) * 100) : 0}%`, background: '#38bdf8' }} /></span>
              <strong>{w.running_tasks}/{w.concurrency}</strong>
            </div>
            <div className="kv"><span>Heartbeat cuối</span><strong>{ago(w.last_heartbeat_at)}</strong></div>
            <div className="kv"><span>Khởi động lúc</span><strong>{fmtDate(w.started_at)}</strong></div>
          </article>
        ))}
      </div>
    </div>
  );
}
