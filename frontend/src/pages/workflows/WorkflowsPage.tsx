import { useState } from 'react';
import { Badge } from '../../components/Badge';
import { StateBox } from '../../components/StateBox';
import { useData } from '../../hooks/useData';
import { api } from '../../lib/api';
import { ago, shortId } from '../../lib/format';
import type { Workflow, Schedule, Run } from '../../lib/types';
import type { Ctx } from '../context';
import { WorkflowDetail } from './WorkflowDetail';
import { WorkflowEditor } from './WorkflowEditor';

/* ---------------- Workflows ---------------- */
export function WorkflowsPage({ ctx, selectedId, setSelectedId }: { ctx: Ctx; selectedId: string | null; setSelectedId: (id: string | null) => void }) {
  const list = useData(() => api<{ items: Workflow[] }>('/workflows'), [ctx.tick]);
  const schedules = useData(() => api<{ items: Schedule[] }>('/schedules'), [ctx.tick]);
  const [editing, setEditing] = useState<Workflow | 'new' | null>(null);
  const [busy, setBusy] = useState('');

  const trigger = async (w: Workflow) => {
    setBusy(w.id);
    try {
      const run = await api<Run>(`/workflows/${w.id}/trigger`, { method: 'POST', body: JSON.stringify({ idempotency_key: `ui-${Date.now()}-${Math.random().toString(36).slice(2, 8)}` }) });
      ctx.toast(`Đã trigger "${w.name}" — run #${shortId(run.id)}`);
      ctx.openRun(run.id);
    } catch (e) { ctx.toast(e instanceof Error ? e.message : 'Trigger thất bại', 'err'); }
    finally { setBusy(''); }
  };
  const remove = async (w: Workflow) => {
    if (!window.confirm(`Xoá workflow "${w.name}"? Lịch cron của nó cũng sẽ bị xoá.`)) return;
    try { await api(`/workflows/${w.id}`, { method: 'DELETE' }); ctx.toast('Đã xoá workflow'); if (selectedId === w.id) setSelectedId(null); void list.reload(); }
    catch (e) { ctx.toast(e instanceof Error ? e.message : 'Xoá thất bại', 'err'); }
  };

  if (editing) return <WorkflowEditor ctx={ctx} initial={editing === 'new' ? null : editing} onClose={() => setEditing(null)} onSaved={(w) => { setEditing(null); setSelectedId(w.id); void list.reload(); }} />;
  if (selectedId) return <WorkflowDetail ctx={ctx} id={selectedId} schedules={(schedules.data?.items || []).filter((s) => s.workflow_id === selectedId)} reloadSchedules={schedules.reload} onBack={() => setSelectedId(null)} onEdit={(w) => setEditing(w)} onTrigger={trigger} />;

  const items = list.data?.items || [];
  return (
    <div className="page">
      <div className="page-head">
        <div><h1>Workflows</h1><p className="muted">Định nghĩa DAG, trigger thủ công hoặc đặt lịch cron.</p></div>
        <button className="btn btn-primary" onClick={() => setEditing('new')}>+ Tạo workflow</button>
      </div>
      <StateBox loading={list.loading} error={list.error} empty={!list.loading && !items.length ? 'Chưa có workflow nào. Bấm "Tạo workflow" và chọn template mẫu để bắt đầu.' : undefined} />
      <div className="wf-grid">
        {items.map((w) => {
          const sched = (schedules.data?.items || []).filter((s) => s.workflow_id === w.id && s.enabled);
          return (
            <article key={w.id} className="card wf-card">
              <div className="wf-top"><h3>{w.name}</h3><span className="badge badge-dim">v{w.version}</span></div>
              <p className="muted clamp">{w.description || 'Không có mô tả.'}</p>
              <div className="wf-meta">
                <span>{w.definition?.nodes?.length || 0} nodes</span>
                <Badge status={w.last_run_status} />
                <span className="muted">{w.last_run_at ? ago(w.last_run_at) : ''}</span>
                {sched.length > 0 && <span className="badge badge-cron">cron: {sched[0].cron_expr}</span>}
              </div>
              <div className="btn-row">
                <button className="btn btn-primary btn-sm" disabled={busy === w.id} onClick={() => void trigger(w)}>{busy === w.id ? 'Đang trigger…' : 'Trigger'}</button>
                <button className="btn btn-sm" onClick={() => setSelectedId(w.id)}>Chi tiết / DAG</button>
                <button className="btn btn-sm" onClick={() => setEditing(w)}>Sửa</button>
                <button className="btn btn-sm btn-danger-ghost" onClick={() => void remove(w)}>Xoá</button>
              </div>
            </article>
          );
        })}
      </div>
    </div>
  );
}
