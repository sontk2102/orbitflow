import type { User } from '../lib/types';

export interface Ctx {
  tick: number;
  toast: (msg: string, kind?: 'ok' | 'err') => void;
  openRun: (id: string) => void;
  openWorkflow: (id: string) => void;
  user: User;
}
