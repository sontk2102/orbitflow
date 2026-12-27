import { useCallback, useEffect, useRef, useState } from 'react';
import { api, getToken, setToken, clearToken } from './api';
import type { Page, User } from './types';
import { Icon } from './components';
import { OverviewPage, WorkflowsPage, RunsPage, WorkersPage, QueuesPage, SettingsPage, type Ctx } from './pages';

const NAV: { page: Page; label: string; icon: string }[] = [
  { page: 'overview', label: 'Overview', icon: 'overview' },
  { page: 'workflows', label: 'Workflows', icon: 'workflows' },
  { page: 'runs', label: 'Runs', icon: 'runs' },
  { page: 'workers', label: 'Workers', icon: 'workers' },
  { page: 'queues', label: 'Queues & DLQ', icon: 'queues' },
  { page: 'settings', label: 'Settings', icon: 'settings' },
];

interface Toast { id: number; msg: string; kind: 'ok' | 'err'; }

export default function App() {
  const [user, setUser] = useState<User | null>(null);
  const [checking, setChecking] = useState(!!getToken());
  const [page, setPage] = useState<Page>(() => {
    const h = window.location.hash.replace('#/', '') as Page;
    return NAV.some((n) => n.page === h) ? h : 'overview';
  });
  const [workflowId, setWorkflowId] = useState<string | null>(null);
  const [runId, setRunId] = useState<string | null>(null);
  const [tick, setTick] = useState(0);
  const [toasts, setToasts] = useState<Toast[]>([]);
  const [apiOk, setApiOk] = useState<boolean | null>(null);
  const [menuOpen, setMenuOpen] = useState(false);
  const lastSse = useRef(0);

  const toast = useCallback((msg: string, kind: 'ok' | 'err' = 'ok') => {
    const id = Date.now() + Math.random();
    setToasts((t) => [...t.slice(-3), { id, msg, kind }]);
    window.setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), 4500);
  }, []);

  const go = useCallback((p: Page) => {
    setPage(p); setMenuOpen(false);
    window.location.hash = `/${p}`;
    if (p !== 'workflows') setWorkflowId(null);
    if (p !== 'runs') setRunId(null);
  }, []);

  // Khôi phục phiên đăng nhập
  useEffect(() => {
    if (!getToken()) { setChecking(false); return; }
    api<User>('/me').then((u) => { setUser(u); setApiOk(true); })
      .catch(() => { clearToken(); setUser(null); })
      .finally(() => setChecking(false));
  }, []);

  // Polling 3 giây + SSE refresh sớm
  useEffect(() => {
    if (!user) return;
    const iv = window.setInterval(() => {
      if (document.visibilityState === 'visible') setTick((t) => t + 1);
    }, 3000);
    let es: EventSource | null = null;
    try {
      es = new EventSource(`/api/events?token=${encodeURIComponent(getToken())}`);
      es.addEventListener('overview', () => {
        setApiOk(true);
        const now = Date.now();
        if (now - lastSse.current > 1200) { lastSse.current = now; setTick((t) => t + 1); }
      });
      es.onerror = () => { /* im lặng, polling vẫn chạy */ };
    } catch { /* SSE không khả dụng, dùng polling */ }
    return () => { window.clearInterval(iv); es?.close(); };
  }, [user]);

  // Trạng thái kết nối API (kiểm tra nhẹ mỗi 15 giây)
  useEffect(() => {
    if (!user) return;
    const check = () => { api<User>('/me').then(() => setApiOk(true)).catch(() => setApiOk(false)); };
    const iv = window.setInterval(check, 15000);
    return () => window.clearInterval(iv);
  }, [user]);

  const logout = () => { clearToken(); setUser(null); setApiOk(null); };

  if (checking) return <div className="login-shell"><div className="skeleton login-skel"><div /><div /><div /></div></div>;
  if (!user) return <Login onLogin={(u) => { setUser(u); setApiOk(true); }} toast={toast} toasts={toasts} />;

  const ctx: Ctx = {
    tick, toast, user,
    openRun: (id) => { setRunId(id); setPage('runs'); window.location.hash = '/runs'; },
    openWorkflow: (id) => { setWorkflowId(id); setPage('workflows'); window.location.hash = '/workflows'; },
  };

  return (
    <div className="shell">
      <aside className={`sidebar${menuOpen ? ' open' : ''}`}>
        <div className="brand"><span className="brand-icon"><Icon name="orbit" /></span><div><strong>OrbitFlow</strong><span>workflow engine</span></div></div>
        <nav aria-label="Điều hướng chính">
          {NAV.map((n) => (
            <button key={n.page} className={`nav-item${page === n.page ? ' active' : ''}`} onClick={() => go(n.page)} aria-current={page === n.page ? 'page' : undefined}>
              <Icon name={n.icon} />{n.label}
            </button>
          ))}
        </nav>
        <div className="sidebar-foot">
          <div className="user-chip"><span className="avatar">{(user.name || user.email).slice(0, 1).toUpperCase()}</span><div><strong>{user.name}</strong><span>{user.role} · {user.tenant_name}</span></div></div>
          <button className="nav-item" onClick={logout}><Icon name="logout" />Đăng xuất</button>
        </div>
      </aside>
      {menuOpen && <button className="scrim" aria-label="Đóng menu" onClick={() => setMenuOpen(false)} />}
      <div className="main">
        <header className="topbar">
          <button className="icon-btn hamburger" aria-label="Mở menu" onClick={() => setMenuOpen(true)}><Icon name="menu" /></button>
          <div className="topbar-title">{NAV.find((n) => n.page === page)?.label}<span className="muted"> · {user.tenant_name}</span></div>
          <span className="spacer" />
          <span className={`conn${apiOk === false ? ' conn-bad' : ''}`} title={apiOk === false ? 'Không gọi được API' : 'API đang phản hồi'}>
            <span className="dot" style={{ background: apiOk === false ? '#f87171' : '#4ade80' }} />
            {apiOk === false ? 'API mất kết nối' : 'API connected'}
          </span>
          <button className="btn btn-sm" onClick={() => setTick((t) => t + 1)}><Icon name="refresh" />Refresh</button>
        </header>
        <main className="content">
          {page === 'overview' && <OverviewPage ctx={ctx} />}
          {page === 'workflows' && <WorkflowsPage ctx={ctx} selectedId={workflowId} setSelectedId={setWorkflowId} />}
          {page === 'runs' && <RunsPage ctx={ctx} selectedId={runId} setSelectedId={setRunId} />}
          {page === 'workers' && <WorkersPage ctx={ctx} />}
          {page === 'queues' && <QueuesPage ctx={ctx} />}
          {page === 'settings' && <SettingsPage ctx={ctx} />}
        </main>
      </div>
      <ToastStack toasts={toasts} />
    </div>
  );
}

function ToastStack({ toasts }: { toasts: Toast[] }) {
  return (
    <div className="toasts" aria-live="polite">
      {toasts.map((t) => <div key={t.id} className={`toast toast-${t.kind}`}>{t.msg}</div>)}
    </div>
  );
}

function Login({ onLogin, toast, toasts }: { onLogin: (u: User) => void; toast: (m: string, k?: 'ok' | 'err') => void; toasts: Toast[] }) {
  const [email, setEmail] = useState('demo@orbitflow.local');
  const [password, setPassword] = useState('demo1234');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true); setErr('');
    try {
      const res = await api<{ token: string; user: User }>('/auth/login', { method: 'POST', body: JSON.stringify({ email: email.trim(), password }) });
      setToken(res.token);
      toast(`Chào ${res.user.name} — đăng nhập thành công`);
      onLogin(res.user);
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : 'Đăng nhập thất bại');
    } finally { setBusy(false); }
  };
  return (
    <div className="login-shell">
      <div className="login-grid">
        <section className="login-intro">
          <div className="brand big"><span className="brand-icon"><Icon name="orbit" /></span><div><strong>OrbitFlow</strong><span>distributed job scheduler</span></div></div>
          <h1>Điều phối workflow như Temporal, gọn như một binary Go.</h1>
          <p>Định nghĩa DAG bằng JSON, worker nhận task qua lease + fencing token, retry với backoff, dead-letter queue, lịch cron và audit log — tất cả theo tenant, quan sát realtime ngay trên dashboard này.</p>
          <ul className="feature-list">
            <li><strong>DAG engine</strong> — node phụ thuộc, chạy song song, priority & timeout</li>
            <li><strong>At-least-once</strong> — lease hết hạn thì thu hồi, fencing chống zombie worker</li>
            <li><strong>Retry & DLQ</strong> — backoff, replay/discard từng task chết</li>
            <li><strong>Cron + API keys</strong> — đặt lịch, tích hợp CI qua REST</li>
          </ul>
        </section>
        <form className="card login-card" onSubmit={submit}>
          <h2>Đăng nhập</h2>
          <p className="muted">Tài khoản demo đã điền sẵn — bấm đăng nhập để vào dashboard.</p>
          <label>Email<input type="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoComplete="username" /></label>
          <label>Mật khẩu<input type="password" value={password} onChange={(e) => setPassword(e.target.value)} required autoComplete="current-password" /></label>
          {err && <div className="banner banner-err" role="alert">{err}</div>}
          <button className="btn btn-primary btn-block" disabled={busy}>{busy ? 'Đang đăng nhập…' : 'Đăng nhập vào OrbitFlow'}</button>
          <p className="muted small center">demo@orbitflow.local / demo1234</p>
        </form>
      </div>
      <ToastStack toasts={toasts} />
    </div>
  );
}
