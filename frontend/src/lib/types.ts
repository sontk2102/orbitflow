export interface User { id: string; email: string; name: string; tenant_id: string; tenant_name: string; role: string; }
export interface NodeDef { id: string; type: string; label?: string; config?: Record<string, unknown>; depends_on?: string[]; max_attempts?: number; timeout_seconds?: number; priority?: number; }
export interface Definition { nodes: NodeDef[]; }
export interface Workflow { id: string; name: string; description?: string; version: number; definition: Definition; created_at: string; updated_at: string; last_run_status?: string | null; last_run_at?: string | null; }
export interface Schedule { id: string; workflow_id: string; workflow_name?: string; cron_expr: string; next_run_at?: string | null; last_fired_at?: string | null; enabled: boolean; created_at: string; }
export interface Run { id: string; workflow_id: string; workflow_name?: string; status: string; trigger_source?: string; created_at: string; started_at?: string | null; finished_at?: string | null; }
export interface Task { id: string; run_id: string; node_id: string; type: string; label?: string; status: string; attempt: number; max_attempts: number; priority?: number; depends_on?: string[]; config?: Record<string, unknown>; available_at?: string | null; lease_owner?: string | null; lease_expires_at?: string | null; fencing_token?: number; started_at?: string | null; finished_at?: string | null; output?: unknown; error?: string | null; workflow_name?: string; }
export interface LogEntry { id: string; task_id?: string | null; level: string; message: string; created_at: string; }
export interface RunDetail { run: Run; definition: Definition; tasks: Task[]; logs: LogEntry[]; }
export interface Worker { id: string; name: string; hostname?: string; status: string; concurrency: number; running_tasks: number; last_heartbeat_at?: string | null; started_at?: string | null; }
export interface Overview { counts: { workflows: number; runs_total: number; runs_running: number; runs_succeeded: number; runs_failed: number; tasks_ready: number; tasks_running: number; dlq: number; workers_online: number; workers_total: number; }; success_rate: number; avg_run_seconds: number; series: { hour: string; succeeded: number; failed: number }[]; recent_failures: Run[]; queue: { status: string; count: number }[]; }
export interface Audit { id: string; actor: string; action: string; entity: string; entity_id?: string; detail?: string; created_at: string; }
export interface ApiKey { id: string; name: string; prefix: string; created_at?: string; last_used_at?: string | null; }
export type Page = 'overview' | 'workflows' | 'runs' | 'workers' | 'queues' | 'settings';
