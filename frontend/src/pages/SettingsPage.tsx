import { useState } from 'react';
import { StateBox } from '../components/StateBox';
import { useData } from '../hooks/useData';
import { api } from '../lib/api';
import { fmtDate, shortId, truncate } from '../lib/format';
import type { Audit, ApiKey } from '../lib/types';
import type { Ctx } from './context';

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
