import type { NodeDef } from './types';

export const TYPE_COLORS: Record<string, string> = {
  delay: '#8b9dc3', compute_hash: '#a78bfa', transform_json: '#38bdf8', flaky: '#fbbf24',
  always_fail: '#f87171', http_probe: '#34d399', webhook_mock: '#f472b6', echo: '#94a3b8',
};
export const STATUS_COLORS: Record<string, string> = {
  pending: '#64748b', ready: '#38bdf8', running: '#facc15', retry_wait: '#fb923c',
  succeeded: '#4ade80', dead_letter: '#f87171', skipped: '#475569', cancelled: '#475569',
  discarded: '#475569', failed: '#f87171', online: '#4ade80', offline: '#f87171',
};
export const STATUS_LABEL: Record<string, string> = {
  pending: 'Pending', ready: 'Ready', running: 'Running', retry_wait: 'Retry wait',
  succeeded: 'Succeeded', dead_letter: 'Dead letter', skipped: 'Skipped', cancelled: 'Cancelled',
  discarded: 'Discarded', failed: 'Failed', online: 'Online', offline: 'Offline',
};

export function Badge({ status }: { status?: string | null }) {
  if (!status) return <span className="badge badge-dim">chưa chạy</span>;
  const c = STATUS_COLORS[status] || '#94a3b8';
  return <span className="badge" style={{ color: c, borderColor: c + '55', background: c + '14' }}><span className="dot" style={{ background: c }} />{STATUS_LABEL[status] || status}</span>;
}

export function DagGraph({ nodes, statusByNode }: { nodes: NodeDef[]; statusByNode?: Record<string, string> }) {
  if (!nodes.length) return <p className="muted">Workflow chưa có node nào.</p>;
  const ids = new Set(nodes.map((n) => n.id));
  const layer = new Map<string, number>();
  const visiting = new Set<string>();
  const compute = (n: NodeDef): number => {
    if (layer.has(n.id)) return layer.get(n.id)!;
    if (visiting.has(n.id)) return 0;
    visiting.add(n.id);
    const deps = (n.depends_on || []).filter((d) => ids.has(d));
    const v = deps.length ? Math.max(...deps.map((d) => compute(nodes.find((x) => x.id === d)!))) + 1 : 0;
    visiting.delete(n.id);
    layer.set(n.id, v);
    return v;
  };
  nodes.forEach(compute);
  const layers = new Map<number, NodeDef[]>();
  nodes.forEach((n) => { const l = layer.get(n.id) || 0; layers.set(l, [...(layers.get(l) || []), n]); });
  const maxLayer = Math.max(...layers.keys());
  const maxRows = Math.max(...[...layers.values()].map((a) => a.length));
  const W = 196, H = 68, GX = 56, GY = 30, PAD = 16;
  const width = PAD * 2 + (maxLayer + 1) * W + maxLayer * GX;
  const height = PAD * 2 + maxRows * H + (maxRows - 1) * GY;
  const pos = new Map<string, { x: number; y: number }>();
  layers.forEach((arr, l) => {
    const totalH = arr.length * H + (arr.length - 1) * GY;
    const startY = (height - totalH) / 2;
    arr.forEach((n, i) => pos.set(n.id, { x: PAD + l * (W + GX), y: startY + i * (H + GY) }));
  });
  return (
    <div className="dag-wrap">
      <svg className="dag" viewBox={`0 0 ${width} ${height}`} width={width} height={height} role="img" aria-label="Đồ thị DAG của workflow">
        <defs>
          <marker id="arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">
            <path d="M0,0 L10,5 L0,10 z" fill="#5b6b8c" />
          </marker>
        </defs>
        {nodes.flatMap((n) => (n.depends_on || []).filter((d) => pos.has(d)).map((d) => {
          const a = pos.get(d)!; const b = pos.get(n.id)!;
          const x1 = a.x + W, y1 = a.y + H / 2, x2 = b.x - 4, y2 = b.y + H / 2;
          const mx = (x1 + x2) / 2;
          const st = statusByNode?.[n.id];
          return <path key={`${d}-${n.id}`} d={`M${x1},${y1} C${mx},${y1} ${mx},${y2} ${x2},${y2}`} fill="none" stroke={st === 'succeeded' ? '#2f7d4f' : '#3d4a68'} strokeWidth="2" markerEnd="url(#arrow)" />;
        }))}
        {nodes.map((n) => {
          const p = pos.get(n.id)!;
          const st = statusByNode?.[n.id];
          const color = st ? (STATUS_COLORS[st] || '#94a3b8') : (TYPE_COLORS[n.type] || '#94a3b8');
          return (
            <g key={n.id} className={st === 'running' ? 'dag-node-running' : undefined}>
              <rect x={p.x} y={p.y} width={W} height={H} rx="12" fill="#131b2e" stroke={color} strokeWidth={st ? 2 : 1.4} />
              <rect x={p.x} y={p.y} width="5" height={H} rx="2.5" fill={color} />
              <text x={p.x + 16} y={p.y + 27} fill="#e8eefc" fontSize="13.5" fontWeight="600">{(n.label || n.id).slice(0, 24)}</text>
              <text x={p.x + 16} y={p.y + 48} fill="#8b9dc3" fontSize="11.5">{n.id} · {n.type}{st ? ` · ${st}` : ''}</text>
            </g>
          );
        })}
      </svg>
    </div>
  );
}

export function ThroughputChart({ series }: { series: { hour: string; succeeded: number; failed: number }[] }) {
  if (!series.length) return <p className="muted">Chưa có dữ liệu 24 giờ qua. Trigger một workflow để bắt đầu.</p>;
  const max = Math.max(1, ...series.map((s) => s.succeeded + s.failed));
  const W = 720, H = 190, PADB = 26, PADT = 12;
  const bw = W / series.length;
  return (
    <div className="chart-wrap">
      <svg viewBox={`0 0 ${W} ${H}`} className="chart" role="img" aria-label="Biểu đồ throughput 24 giờ">
        {[0.25, 0.5, 0.75, 1].map((f) => (
          <g key={f}>
            <line x1="0" x2={W} y1={PADT + (H - PADB - PADT) * (1 - f)} y2={PADT + (H - PADB - PADT) * (1 - f)} stroke="#1e2a45" strokeDasharray="3 4" />
            <text x="2" y={PADT + (H - PADB - PADT) * (1 - f) - 3} fill="#64748b" fontSize="10">{Math.round(max * f)}</text>
          </g>
        ))}
        {series.map((s, i) => {
          const totalH = H - PADB - PADT;
          const hs = (s.succeeded / max) * totalH;
          const hf = (s.failed / max) * totalH;
          const x = i * bw + bw * 0.22, w = Math.max(3, bw * 0.56);
          const hourLabel = (() => { const d = new Date(s.hour); return Number.isNaN(d.getTime()) ? s.hour.slice(11, 16) : `${String(d.getHours()).padStart(2, '0')}:00`; })();
          return (
            <g key={i}>
              <title>{`${hourLabel} — succeeded ${s.succeeded}, failed ${s.failed}`}</title>
              {hs > 0 && <rect x={x} y={H - PADB - hs} width={w} height={hs} rx="2" fill="#4ade80" opacity="0.85" />}
              {hf > 0 && <rect x={x} y={H - PADB - hs - hf} width={w} height={hf} rx="2" fill="#f87171" opacity="0.9" />}
              {i % Math.ceil(series.length / 8 || 1) === 0 && <text x={x + w / 2} y={H - 8} fill="#64748b" fontSize="10" textAnchor="middle">{hourLabel}</text>}
            </g>
          );
        })}
      </svg>
      <div className="legend"><span><i style={{ background: '#4ade80' }} />Succeeded</span><span><i style={{ background: '#f87171' }} />Failed</span></div>
    </div>
  );
}

export function Icon({ name }: { name: string }) {
  const paths: Record<string, React.ReactNode> = {
    overview: <><rect x="3" y="3" width="8" height="8" rx="2" /><rect x="13" y="3" width="8" height="5" rx="2" /><rect x="13" y="10" width="8" height="11" rx="2" /><rect x="3" y="13" width="8" height="8" rx="2" /></>,
    workflows: <><circle cx="5" cy="6" r="2.5" /><circle cx="19" cy="6" r="2.5" /><circle cx="12" cy="18" r="2.5" /><path d="M7.5 6h9M6 8.5l4 7M18 8.5l-4 7" /></>,
    runs: <><path d="M6 4l14 8-14 8z" /></>,
    workers: <><rect x="3" y="4" width="18" height="7" rx="2" /><rect x="3" y="13" width="18" height="7" rx="2" /><path d="M7 7.5h.01M7 16.5h.01" strokeWidth="2.6" /></>,
    queues: <><path d="M4 6h16M4 12h16M4 18h10" /></>,
    settings: <><circle cx="12" cy="12" r="3.2" /><path d="M12 2.8v3M12 18.2v3M2.8 12h3M18.2 12h3M5.5 5.5l2.1 2.1M16.4 16.4l2.1 2.1M18.5 5.5l-2.1 2.1M7.6 16.4l-2.1 2.1" /></>,
    refresh: <><path d="M20 12a8 8 0 1 1-2.3-5.6M20 3v4h-4" /></>,
    logout: <><path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9" /></>,
    menu: <><path d="M4 7h16M4 12h16M4 17h16" /></>,
    orbit: <><circle cx="12" cy="12" r="3" fill="currentColor" stroke="none" /><ellipse cx="12" cy="12" rx="10" ry="4.2" transform="rotate(-24 12 12)" /><circle cx="20.4" cy="7.6" r="1.6" fill="currentColor" stroke="none" /></>,
  };
  return <svg className="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">{paths[name] || paths.overview}</svg>;
}
