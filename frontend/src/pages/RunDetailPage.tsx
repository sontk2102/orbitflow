import { useState } from 'react';
import { Badge } from '../components/Badge';
import { DagGraph } from '../components/DagGraph';
import { StateBox } from '../components/StateBox';
import { STATUS_COLORS } from '../components/status';
import { useData } from '../hooks/useData';
import { api } from '../lib/api';
import { fmtDate, fmtTime, shortId, truncate } from '../lib/format';
import type { RunDetail } from '../lib/types';
import type { Ctx } from './context';

export function RunDetailPage({ ctx, id, onBack }: { ctx: Ctx; id: string; onBack: () => void }) {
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
