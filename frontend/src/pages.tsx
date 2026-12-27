import { useCallback, useEffect, useRef, useState } from 'react';
import { api, fmtDate, fmtTime, ago, shortId, truncate, ApiError } from './api';
import type { Overview, Workflow, Schedule, Run, RunDetail, Worker, Task, Audit, ApiKey, User, Definition } from './types';
import { Badge, DagGraph, ThroughputChart, STATUS_COLORS } from './components';
import { TEMPLATES, TASK_TYPE_HINTS } from './templates';

export interface Ctx {
  tick: number;
  toast: (msg: string, kind?: 'ok' | 'err') => void;
  openRun: (id: string) => void;
  openWorkflow: (id: string) => void;
  user: User;
}

function useData<T>(loader: () => Promise<T>, deps: unknown[]) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const loaderRef = useRef(loader);
  loaderRef.current = loader;
  const reload = useCallback(async () => {
    try {
      const d = await loaderRef.current();
      setData(d); setError('');
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Lỗi không rõ');
    } finally { setLoading(false); }
  }, []);
  useEffect(() => { void reload(); }, [...deps, reload]); // eslint-disable-line react-hooks/exhaustive-deps
  return { data, error, loading, reload };
}

function StateBox({ loading, error, empty }: { loading: boolean; error: string; empty?: string }) {
  if (error) return <div className="banner banner-err" role="alert">{error}</div>;
  if (loading) return <div className="skeleton" aria-label="Đang tải"><div /><div /><div /></div>;
  if (empty) return <div className="empty">{empty}</div>;
  return null;
}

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

function WorkflowDetail({ ctx, id, schedules, reloadSchedules, onBack, onEdit, onTrigger }: { ctx: Ctx; id: string; schedules: Schedule[]; reloadSchedules: () => Promise<void>; onBack: () => void; onEdit: (w: Workflow) => void; onTrigger: (w: Workflow) => Promise<void> }) {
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

function WorkflowEditor({ ctx, initial, onClose, onSaved }: { ctx: Ctx; initial: Workflow | null; onClose: () => void; onSaved: (w: Workflow) => void }) {
  const [name, setName] = useState(initial?.name || '');
  const [description, setDescription] = useState(initial?.description || '');
  const [json, setJson] = useState(JSON.stringify(initial?.definition || TEMPLATES[0].definition, null, 2));
  const [err, setErr] = useState('');
  const [saving, setSaving] = useState(false);
  let preview: Definition | null = null;
  try { preview = JSON.parse(json) as Definition; } catch { preview = null; }

  const applyTemplate = (key: string) => {
    const t = TEMPLATES.find((x) => x.key === key);
    if (!t) return;
    setJson(JSON.stringify(t.definition, null, 2));
    if (!name) setName(t.name);
    if (!description) setDescription(t.description);
  };
  const save = async () => {
    setErr('');
    if (!name.trim()) { setErr('Tên workflow không được để trống.'); return; }
    let def: Definition;
    try { def = JSON.parse(json) as Definition; } catch { setErr('JSON không hợp lệ — kiểm tra dấu phẩy/ngoặc.'); return; }
    if (!def || !Array.isArray(def.nodes) || def.nodes.length === 0) { setErr('Definition phải có "nodes" là mảng không rỗng.'); return; }
    const ids = new Set<string>();
    for (const n of def.nodes) {
      if (!n.id || !n.type) { setErr('Mỗi node cần có "id" và "type".'); return; }
      if (ids.has(n.id)) { setErr(`Node id bị trùng: "${n.id}".`); return; }
      ids.add(n.id);
    }
    for (const n of def.nodes) for (const d of n.depends_on || []) if (!ids.has(d)) { setErr(`Node "${n.id}" depends_on "${d}" không tồn tại.`); return; }
    setSaving(true);
    try {
      const body = JSON.stringify({ name: name.trim(), description: description.trim(), definition: def });
      const w = initial
        ? await api<Workflow>(`/workflows/${initial.id}`, { method: 'PUT', body })
        : await api<Workflow>('/workflows', { method: 'POST', body });
      ctx.toast(initial ? 'Đã cập nhật workflow (version mới)' : 'Đã tạo workflow');
      onSaved(w);
    } catch (e) { setErr(e instanceof Error ? e.message : 'Lưu thất bại'); }
    finally { setSaving(false); }
  };

  return (
    <div className="page">
      <button className="btn btn-sm" onClick={onClose}>← Huỷ, quay lại</button>
      <h1>{initial ? `Sửa workflow — ${initial.name}` : 'Tạo workflow mới'}</h1>
      {!initial && (
        <div className="template-row">
          {TEMPLATES.map((t) => (
            <button key={t.key} className="template-card" onClick={() => applyTemplate(t.key)}>
              <strong>{t.name}</strong><span>{t.description}</span><span className="muted">{t.definition.nodes.length} nodes — bấm để nạp mẫu</span>
            </button>
          ))}
        </div>
      )}
      <div className="grid-editor">
        <section className="card form">
          <label>Tên workflow<input value={name} onChange={(e) => setName(e.target.value)} placeholder="VD: ETL đơn hàng mỗi đêm" /></label>
          <label>Mô tả<input value={description} onChange={(e) => setDescription(e.target.value)} placeholder="Workflow này làm gì?" /></label>
          <label>Definition JSON<textarea className="mono json-area" value={json} onChange={(e) => setJson(e.target.value)} spellCheck={false} rows={18} /></label>
          {err && <div className="banner banner-err" role="alert">{err}</div>}
          <div className="btn-row">
            <button className="btn btn-primary" disabled={saving} onClick={() => void save()}>{saving ? 'Đang lưu…' : initial ? 'Lưu version mới' : 'Tạo workflow'}</button>
            <button className="btn" onClick={onClose}>Huỷ</button>
          </div>
          <details className="hints"><summary>Task types & config mẫu</summary>
            {TASK_TYPE_HINTS.map((h) => <div key={h.type} className="mini-row"><code>{h.type}</code><span className="muted mono">{h.config}</span></div>)}
            <p className="muted">Node fields: id, type, label, config, depends_on, max_attempts, timeout_seconds, priority.</p>
          </details>
        </section>
        <section className="card">
          <h2>Xem trước DAG</h2>
          {preview && Array.isArray(preview.nodes) && preview.nodes.length ? <DagGraph nodes={preview.nodes} /> : <p className="muted">JSON chưa hợp lệ hoặc chưa có node — sửa ở cột trái, DAG sẽ hiện tại đây.</p>}
        </section>
      </div>
    </div>
  );
}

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

function RunDetailPage({ ctx, id, onBack }: { ctx: Ctx; id: string; onBack: () => void }) {
  const { data, error, loading, reload } = useData(() => api<RunDetail>(`/runs/${id}`), [id, ctx.tick]);
  const [busy, setBusy] = useState('');
  if (!data) return <div className="page"><button className="btn btn-sm" onClick={onBack}>← Runs</button><StateBox loading={loading} error={error} /></div>;
  const { run, definition, tasks, logs } = data;
  const statusByNode: Record<string, string> = {};
  tasks.forEach((t) => { statusByNode[t.node_id] = t.status; });
  const act = async (label: string, path: string) => {
    setBusy(path);
    try { await api(path, { method: 'POST', body: '{}' }); ctx.toast(label); void reload(); }
    catch (e) { ctx.toast(e instanceof Error ? e.message : 'Thao tác thất bại', 'err'); }
    finally { setBusy(''); }
  };
  const failedTasks = tasks.filter((t) => ['dead_letter', 'retry_wait'].includes(t.status));
  return (
    <div className="page">
      <button className="btn btn-sm" onClick={onBack}>← Tất cả runs</button>
      <div className="page-head">
        <div>
          <h1>{run.workflow_name || 'Run'} <span className="mono muted">#{shortId(run.id)}</span> <Badge status={run.status} /></h1>
          <p className="muted">Trigger: {run.trigger_source || 'manual'} · tạo {fmtDate(run.created_at)} · bắt đầu {fmtTime(run.started_at)} · kết thúc {fmtTime(run.finished_at)}</p>
        </div>
        <div className="btn-row">
          {failedTasks.length > 0 && <button className="btn" disabled={!!busy} onClick={() => void act('Đã retry các task lỗi', `/runs/${id}/retry-failed`)}>Retry failed ({failedTasks.length})</button>}
          {['pending', 'running'].includes(run.status) && <button className="btn btn-danger" disabled={!!busy} onClick={() => { if (window.confirm('Huỷ run này? Task đang chạy sẽ bị đánh dấu cancelled.')) void act('Đã huỷ run', `/runs/${id}/cancel`); }}>Cancel run</button>}
        </div>
      </div>
      <section className="card">
        <h2>DAG trực tiếp</h2>
        <DagGraph nodes={definition?.nodes || tasks.map((t) => ({ id: t.node_id, type: t.type, label: t.label, depends_on: t.depends_on }))} statusByNode={statusByNode} />
        <div className="legend">{['pending', 'ready', 'running', 'retry_wait', 'succeeded', 'dead_letter', 'skipped'].map((s) => <span key={s}><i style={{ background: STATUS_COLORS[s] }} />{s}</span>)}</div>
      </section>
      <section className="card table-card">
        <h2 className="pad">Tasks — timeline & lease</h2>
        <div className="table-wrap"><table>
          <thead><tr><th>Node</th><th>Status</th><th>Attempt</th><th>Lease owner</th><th>Fencing</th><th>Bắt đầu</th><th>Kết thúc</th><th>Output / Error</th><th /></tr></thead>
          <tbody>
            {tasks.map((t) => (
              <tr key={t.id}>
                <td><strong>{t.label || t.node_id}</strong><div className="muted mono small">{t.node_id} · {t.type}</div></td>
                <td><Badge status={t.status} /></td>
                <td>{t.attempt}/{t.max_attempts}</td>
                <td className="mono small">{t.lease_owner || '—'}{t.lease_expires_at ? <div className="muted">hết hạn {fmtTime(t.lease_expires_at)}</div> : null}</td>
                <td className="mono">{t.fencing_token ?? '—'}</td>
                <td className="muted">{fmtTime(t.started_at)}</td>
                <td className="muted">{fmtTime(t.finished_at)}</td>
                <td className={t.error ? 'err-text small' : 'muted small'} title={t.error || truncate(t.output, 500)}>{t.error ? truncate(t.error) : truncate(t.output)}</td>
                <td>{['dead_letter', 'retry_wait', 'failed', 'cancelled', 'skipped'].includes(t.status) && <button className="btn btn-sm" disabled={!!busy} onClick={() => void act(`Đã retry task ${t.node_id}`, `/tasks/${t.id}/retry`)}>Retry</button>}</td>
              </tr>
            ))}
          </tbody>
        </table></div>
      </section>
      <section className="card">
        <h2>Logs</h2>
        <div className="logs">
          {logs.length === 0 && <p className="muted">Chưa có log nào.</p>}
          {logs.map((l) => (
            <div key={l.id} className={`log-line log-${l.level}`}>
              <span className="muted mono">{fmtTime(l.created_at)}</span>
              <span className="log-level">{l.level}</span>
              <span>{l.message}</span>
            </div>
          ))}
        </div>
      </section>
    </div>
  );
}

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

/* ---------------- Settings ---------------- */
export function SettingsPage({ ctx }: { ctx: Ctx }) {
  const keys = useData(() => api<{ items: ApiKey[] }>('/api-keys'), [ctx.tick]);
  const audit = useData(() => api<{ items: Audit[] }>('/audit?limit=50'), [ctx.tick]);
  const [keyName, setKeyName] = useState('');
  const [newKey, setNewKey] = useState('');
  const createKey = async () => {
    if (!keyName.trim()) { ctx.toast('Đặt tên cho API key trước đã', 'err'); return; }
    try {
      const res = await api<{ key: string }>('/api-keys', { method: 'POST', body: JSON.stringify({ name: keyName.trim() }) });
      setNewKey(res.key); setKeyName(''); void keys.reload();
      ctx.toast('Đã tạo API key — copy ngay, key chỉ hiện 1 lần');
    } catch (e) { ctx.toast(e instanceof Error ? e.message : 'Tạo key thất bại', 'err'); }
  };
  const deleteKey = async (k: ApiKey) => {
    if (!window.confirm(`Xoá API key "${k.name}" (${k.prefix}…)? Client đang dùng key này sẽ mất quyền truy cập.`)) return;
    try { await api(`/api-keys/${k.id}`, { method: 'DELETE' }); ctx.toast('Đã xoá API key'); void keys.reload(); }
    catch (e) { ctx.toast(e instanceof Error ? e.message : 'Xoá thất bại', 'err'); }
  };
  const copy = async () => {
    try { await navigator.clipboard.writeText(newKey); ctx.toast('Đã copy API key'); }
    catch { ctx.toast('Không copy tự động được — bôi đen key và copy thủ công', 'err'); }
  };
  const u = ctx.user;
  return (
    <div className="page">
      <div className="page-head"><div><h1>Settings</h1><p className="muted">Tenant, API keys cho tích hợp bên ngoài, và audit log mọi thao tác.</p></div></div>
      <div className="grid-2">
        <section className="card">
          <h2>Tenant & tài khoản</h2>
          <div className="kv"><span>Tenant</span><strong>{u.tenant_name}</strong></div>
          <div className="kv"><span>Tenant ID</span><strong className="mono small">{u.tenant_id}</strong></div>
          <div className="kv"><span>Người dùng</span><strong>{u.name} ({u.email})</strong></div>
          <div className="kv"><span>Role</span><strong>{u.role}</strong></div>
        </section>
        <section className="card">
          <h2>API keys</h2>
          {newKey && (
            <div className="new-key" role="alert">
              <p><strong>Key mới — chỉ hiện 1 lần duy nhất:</strong></p>
              <code className="mono break">{newKey}</code>
              <div className="btn-row"><button className="btn btn-sm btn-primary" onClick={() => void copy()}>Copy key</button><button className="btn btn-sm" onClick={() => setNewKey('')}>Đã lưu, ẩn đi</button></div>
            </div>
          )}
          <StateBox loading={keys.loading} error={keys.error} empty={!keys.loading && !(keys.data?.items || []).length ? 'Chưa có API key nào.' : undefined} />
          {(keys.data?.items || []).map((k) => (
            <div key={k.id} className="mini-row wrap">
              <strong>{k.name}</strong><code className="mono muted">{k.prefix}…</code>
              <span className="muted small">{k.created_at ? `tạo ${fmtDate(k.created_at)}` : ''}</span>
              <span className="spacer" />
              <button className="btn btn-sm btn-danger-ghost" onClick={() => void deleteKey(k)}>Xoá</button>
            </div>
          ))}
          <div className="inline-form">
            <input value={keyName} onChange={(e) => setKeyName(e.target.value)} placeholder="Tên key, VD: ci-pipeline" aria-label="Tên API key" onKeyDown={(e) => { if (e.key === 'Enter') void createKey(); }} />
            <button className="btn btn-primary" onClick={() => void createKey()}>Tạo key</button>
          </div>
        </section>
      </div>
      <section className="card table-card">
        <h2 className="pad">Audit log</h2>
        <StateBox loading={audit.loading} error={audit.error} empty={!audit.loading && !(audit.data?.items || []).length ? 'Chưa có hoạt động nào được ghi lại.' : undefined} />
        {(audit.data?.items || []).length > 0 && (
          <div className="table-wrap"><table>
            <thead><tr><th>Thời gian</th><th>Actor</th><th>Action</th><th>Entity</th><th>Chi tiết</th></tr></thead>
            <tbody>
              {(audit.data?.items || []).map((a) => (
                <tr key={a.id}>
                  <td className="muted nowrap">{fmtDate(a.created_at)}</td>
                  <td>{a.actor}</td>
                  <td><code className="mono small">{a.action}</code></td>
                  <td className="muted">{a.entity}{a.entity_id ? ` #${shortId(a.entity_id)}` : ''}</td>
                  <td className="muted small">{truncate(a.detail, 160)}</td>
                </tr>
              ))}
            </tbody>
          </table></div>
        )}
      </section>
    </div>
  );
}

export { ApiError };
