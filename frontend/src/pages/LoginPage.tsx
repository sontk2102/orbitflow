import { useState } from 'react';
import { Icon } from '../components/Icon';
import { ToastStack } from '../components/ToastStack';
import type { Toast } from '../components/ToastStack';
import { api, setToken } from '../lib/api';
import type { User } from '../lib/types';

export function LoginPage({ onLogin, toast, toasts }: { onLogin: (u: User) => void; toast: (m: string, k?: 'ok' | 'err') => void; toasts: Toast[] }) {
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
