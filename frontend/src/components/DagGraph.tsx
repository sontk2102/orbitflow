import { STATUS_COLORS, TYPE_COLORS } from './status';
import type { NodeDef } from '../lib/types';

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
