import { useState } from 'react';
import { DagGraph } from '../../components/DagGraph';
import { StateBox } from '../../components/StateBox';
import { useData } from '../../hooks/useData';
import { api } from '../../lib/api';
import { fmtDate, ago } from '../../lib/format';
import type { Workflow, Schedule } from '../../lib/types';
import type { Ctx } from '../context';

export function WorkflowDetail({ ctx, id, schedules, reloadSchedules, onBack, onEdit, onTrigger }: { ctx: Ctx; id: string; schedules: Schedule[]; reloadSchedules: () => Promise<void>; onBack: () => void; onEdit: (w: Workflow) => void; onTrigger: (w: Workflow) => Promise<void> }) {
  const { data: w, error, loading } = useData(() => api<Workflow>(`/workflows/${id}`), [id, ctx.tick]);
  const [cron, setCron] = useState('*/5 * * * *');
  const [showJson, setShowJson] = useState(false);
  if (!w) return <div className="page"><button className="btn btn-sm" onClick={onBack}>← Workflows</button><StateBox loading={loading} error={error} /></div>;

  const addSchedule = async () => {
    if (!cron.trim()) { ctx.toast('Nhập cron expression trước đã', 'err'); return; }
    try {
      await api('/schedules', { method: 'POST', body: JSON.stringify({ workflow_id: id, cron_expr: cron.trim(), enabled: true }) });
      ctx.toast('Đã đặt lịch cron'); void reloadSchedules();
    } catch (e) { ctx.toast(e instanceof Error ? e.message : 'Đặt lịch thất bại', 'err'); }
  };
  const toggle = async (s: Schedule) => {
    try { await api(`/schedules/${s.id}`, { method: 'PATCH', body: JSON.stringify({ enabled: !s.enabled }) }); void reloadSchedules(); }
    catch (e) { ctx.toast(e instanceof Error ? e.message : 'Cập nhật thất bại', 'err'); }
  };
  const del = async (s: Schedule) => {
    if (!window.confirm(`Xoá lịch cron "${s.cron_expr}"?`)) return;
    try { await api(`/schedules/${s.id}`, { method: 'DELETE' }); ctx.toast('Đã xoá lịch'); void reloadSchedules(); }
    catch (e) { ctx.toast(e instanceof Error ? e.message : 'Xoá thất bại', 'err'); }
  };

  return (
    <div className="page">
      <button className="btn btn-sm" onClick={onBack}>← Tất cả workflows</button>
      <div className="page-head">
        <div><h1>{w.name} <span className="badge badge-dim">v{w.version}</span></h1><p className="muted">{w.description || 'Không có mô tả.'} · cập nhật {fmtDate(w.updated_at)}</p></div>
        <div className="btn-row">
          <button className="btn" onClick={() => onEdit(w)}>Sửa definition</button>
          <button className="btn btn-primary" onClick={() => void onTrigger(w)}>Trigger ngay</button>
        </div>
      </div>
      <section className="card">
        <h2>DAG — {w.definition.nodes.length} nodes</h2>
        <DagGraph nodes={w.definition.nodes} />
        <div className="legend">{Object.entries(w.definition.nodes.reduce<Record<string, number>>((a, n) => { a[n.type] = (a[n.type] || 0) + 1; return a; }, {})).map(([t, n]) => <span key={t}><i style={{ background: '#5b6b8c' }} />{t} ×{n}</span>)}</div>
      </section>
      <div className="grid-2">
        <section className="card">
          <h2>Lịch cron</h2>
          {schedules.length === 0 && <p className="muted">Chưa có lịch nào. Ví dụ: <code>*/5 * * * *</code> (5 phút/lần), <code>0 9 * * 1-5</code> (9h sáng ngày thường).</p>}
          {schedules.map((s) => (
            <div key={s.id} className="mini-row wrap">
              <code className="cron">{s.cron_expr}</code>
              <span className="muted">next: {s.enabled ? fmtDate(s.next_run_at) : 'đang tắt'}{s.last_fired_at ? ` · last fired ${ago(s.last_fired_at)}` : ''}</span>
              <span className="spacer" />
              <button className="btn btn-sm" onClick={() => void toggle(s)}>{s.enabled ? 'Tắt' : 'Bật'}</button>
              <button className="btn btn-sm btn-danger-ghost" onClick={() => void del(s)}>Xoá</button>
            </div>
          ))}
          <div className="inline-form">
            <input value={cron} onChange={(e) => setCron(e.target.value)} placeholder="*/5 * * * *" aria-label="Cron expression" className="mono" />
            <button className="btn btn-primary" onClick={() => void addSchedule()}>Đặt lịch</button>
          </div>
        </section>
        <section className="card">
          <div className="page-head"><h2>Definition JSON</h2><button className="btn btn-sm" onClick={() => setShowJson(!showJson)}>{showJson ? 'Ẩn' : 'Xem JSON'}</button></div>
          {showJson ? <pre className="code">{JSON.stringify(w.definition, null, 2)}</pre> : <p className="muted">{w.definition.nodes.map((n) => `${n.id} (${n.type})`).join(' → ')}</p>}
        </section>
      </div>
    </div>
  );
}
