import { useState } from 'react';
import { Badge } from '../components/Badge';
import { StateBox } from '../components/StateBox';
import { useData } from '../hooks/useData';
import { api } from '../lib/api';
import { fmtDate, fmtTime, shortId } from '../lib/format';
import type { Run } from '../lib/types';
import { RunDetailPage } from './RunDetailPage';
import type { Ctx } from './context';

/* ---------------- Runs ---------------- */
const RUN_STATUSES = ['', 'pending', 'running', 'succeeded', 'failed', 'cancelled'];
export function RunsPage({ ctx, selectedId, setSelectedId }: { ctx: Ctx; selectedId: string | null; setSelectedId: (id: string | null) => void }) {
  const [status, setStatus] = useState('');
  const list = useData(() => api<{ items: Run[] }>(`/runs?limit=50${status ? `&status=${status}` : ''}`), [ctx.tick, status]);
  if (selectedId) return <RunDetailPage ctx={ctx} id={selectedId} onBack={() => setSelectedId(null)} />;
  const items = list.data?.items || [];
  return (
    <div className="page">
      <div className="page-head"><div><h1>Runs</h1><p className="muted">Mỗi lần trigger/cron tạo một run. Bấm vào để xem DAG trực tiếp, tasks và logs.</p></div></div>
      <div className="filter-row" role="tablist" aria-label="Lọc theo trạng thái">
        {RUN_STATUSES.map((s) => <button key={s || 'all'} className={`chip${status === s ? ' chip-active' : ''}`} onClick={() => setStatus(s)}>{s || 'Tất cả'}</button>)}
      </div>
      <StateBox loading={list.loading} error={list.error} empty={!list.loading && !items.length ? 'Chưa có run nào khớp bộ lọc. Sang Workflows và bấm Trigger thử.' : undefined} />
      <section className="card table-card">
        <div className="table-wrap"><table>
          <thead><tr><th>Run</th><th>Workflow</th><th>Status</th><th>Trigger</th><th>Tạo lúc</th><th>Bắt đầu</th><th>Kết thúc</th></tr></thead>
          <tbody>
            {items.map((r) => (
              <tr key={r.id} className="clickable" onClick={() => setSelectedId(r.id)} tabIndex={0} onKeyDown={(e) => { if (e.key === 'Enter') setSelectedId(r.id); }}>
                <td className="mono">#{shortId(r.id)}</td>
                <td><strong>{r.workflow_name || shortId(r.workflow_id)}</strong></td>
                <td><Badge status={r.status} /></td>
                <td className="muted">{r.trigger_source || 'manual'}</td>
                <td className="muted">{fmtDate(r.created_at)}</td>
                <td className="muted">{fmtTime(r.started_at)}</td>
                <td className="muted">{fmtTime(r.finished_at)}</td>
              </tr>
            ))}
          </tbody>
        </table></div>
      </section>
    </div>
  );
}
