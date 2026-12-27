import { useState } from 'react';
import { DagGraph } from '../../components/DagGraph';
import { api } from '../../lib/api';
import { TEMPLATES, TASK_TYPE_HINTS } from '../../lib/templates';
import type { Workflow, Definition } from '../../lib/types';
import type { Ctx } from '../context';

export function WorkflowEditor({ ctx, initial, onClose, onSaved }: { ctx: Ctx; initial: Workflow | null; onClose: () => void; onSaved: (w: Workflow) => void }) {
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
