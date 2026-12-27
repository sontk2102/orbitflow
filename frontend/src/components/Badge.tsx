import { STATUS_COLORS, STATUS_LABEL } from './status';

export function Badge({ status }: { status?: string | null }) {
  if (!status) return <span className="badge badge-dim">chưa chạy</span>;
  const c = STATUS_COLORS[status] || '#94a3b8';
  return <span className="badge" style={{ color: c, borderColor: c + '55', background: c + '14' }}><span className="dot" style={{ background: c }} />{STATUS_LABEL[status] || status}</span>;
}
