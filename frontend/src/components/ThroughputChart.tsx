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
