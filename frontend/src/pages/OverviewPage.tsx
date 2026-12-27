import { Badge } from '../components/Badge';
import { StateBox } from '../components/StateBox';
import { ThroughputChart } from '../components/ThroughputChart';
import { STATUS_COLORS } from '../components/status';
import { useData } from '../hooks/useData';
import { api } from '../lib/api';
import { fmtDate, ago, shortId } from '../lib/format';
import type { Overview, Worker } from '../lib/types';
import type { Ctx } from './context';

/* ---------------- Overview ---------------- */
export function OverviewPage({ ctx }: { ctx: Ctx }) {
  const { data, error, loading } = useData(() => api<Overview>('/overview'), [ctx.tick]);
  const workers = useData(() => api<{ items: Worker[] }>('/workers'), [ctx.tick]);
  if (!data) return <StateBox loading={loading} error={error} />;
  const c = data.counts;
  const cards = [
    { label: 'Workflows', value: c.workflows, sub: `${c.runs_total} runs tổng cộng` },
    { label: 'Runs đang chạy', value: c.runs_running, sub: `${c.runs_succeeded} succeeded · ${c.runs_failed} failed` },
    { label: 'Success rate', value: `${Math.round((data.success_rate || 0) * 100)}%`, sub: `avg run ${data.avg_run_seconds ? data.avg_run_seconds.toFixed(1) + 's' : '—'}` },
    { label: 'Tasks ready / running', value: `${c.tasks_ready} / ${c.tasks_running}`, sub: 'đang chờ worker nhận việc' },
    { label: 'Dead-letter queue', value: c.dlq, sub: c.dlq ? 'cần Replay hoặc Discard' : 'sạch, không có task chết', danger: c.dlq > 0 },
    { label: 'Workers online', value: `${c.workers_online}/${c.workers_total}`, sub: 'heartbeat còn tươi' },
  ];
  const maxQ = Math.max(1, ...(data.queue || []).map((q) => q.count));
  return (
    <div className="page">
      <div className="cards">
        {cards.map((k) => (
          <div key={k.label} className={`card stat${k.danger ? ' stat-danger' : ''}`}>
            <div className="stat-label">{k.label}</div>
            <div className="stat-value">{k.value}</div>
            <div className="stat-sub">{k.sub}</div>
          </div>
        ))}
      </div>
      <div className="grid-2">
        <section className="card">
          <h2>Throughput 24 giờ</h2>
          <ThroughputChart series={data.series || []} />
        </section>
        <section className="card">
          <h2>Queue theo trạng thái</h2>
          {(data.queue || []).length === 0 && <p className="muted">Chưa có task nào trong hệ thống.</p>}
          {(data.queue || []).map((q) => (
            <div key={q.status} className="qbar-row">
              <span className="qbar-label"><i style={{ background: STATUS_COLORS[q.status] || '#94a3b8' }} />{q.status}</span>
              <span className="qbar-track"><span className="qbar-fill" style={{ width: `${(q.count / maxQ) * 100}%`, background: STATUS_COLORS[q.status] || '#94a3b8' }} /></span>
              <strong>{q.count}</strong>
            </div>
          ))}
          <h2 className="mt">Worker health</h2>
          {(workers.data?.items || []).length === 0 && <p className="muted">Chưa có worker nào đăng ký.</p>}
          {(workers.data?.items || []).slice(0, 5).map((w) => (
            <div key={w.id} className="mini-row">
              <span className="dot" style={{ background: w.status === 'online' ? '#4ade80' : '#f87171' }} />
              <strong>{w.name}</strong><span className="muted">{w.running_tasks}/{w.concurrency} tasks · heartbeat {ago(w.last_heartbeat_at)}</span>
            </div>
          ))}
        </section>
      </div>
      <section className="card">
        <h2>Recent failures</h2>
        {(data.recent_failures || []).length === 0 && <p className="muted">Không có run nào fail gần đây.</p>}
        {(data.recent_failures || []).map((r) => (
          <button key={r.id} className="row-btn" onClick={() => ctx.openRun(r.id)}>
            <Badge status={r.status} />
            <strong>{r.workflow_name || shortId(r.workflow_id)}</strong>
            <span className="muted mono">#{shortId(r.id)}</span>
            <span className="muted">{r.trigger_source || 'manual'} · {fmtDate(r.created_at)}</span>
            <span className="row-arrow">Xem run →</span>
          </button>
        ))}
      </section>
    </div>
  );
}
