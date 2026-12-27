-- OrbitFlow schema. Idempotent: safe to run on every process start.
-- All tenant-owned rows carry tenant_id; queries always scope by it.

CREATE TABLE IF NOT EXISTS tenants (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    email         text NOT NULL UNIQUE,
    name          text NOT NULL,
    password_hash text NOT NULL,
    role          text NOT NULL DEFAULT 'admin',
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS workflows (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    version     int  NOT NULL DEFAULT 1,
    definition  jsonb NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_workflows_tenant ON workflows(tenant_id, created_at DESC);

CREATE TABLE IF NOT EXISTS schedules (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    workflow_id   uuid NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
    cron_expr     text NOT NULL,
    enabled       boolean NOT NULL DEFAULT true,
    next_run_at   timestamptz,
    last_fired_at timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_schedules_due ON schedules(enabled, next_run_at);

-- Deleting a workflow cascades to its schedules, runs and tasks. That is a
-- deliberate, consistent choice for this system (no orphan run history
-- pointing at a workflow that no longer exists).
CREATE TABLE IF NOT EXISTS runs (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    workflow_id     uuid NOT NULL REFERENCES workflows(id) ON DELETE CASCADE,
    workflow_name   text NOT NULL,
    status          text NOT NULL DEFAULT 'running',
    trigger_source  text NOT NULL DEFAULT 'manual',
    idempotency_key text,
    schedule_id     uuid REFERENCES schedules(id) ON DELETE SET NULL,
    fire_time       timestamptz,
    definition      jsonb NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    started_at      timestamptz,
    finished_at     timestamptz
);
-- One run per (tenant, idempotency key): retried trigger requests return
-- the original run instead of creating a duplicate.
CREATE UNIQUE INDEX IF NOT EXISTS uq_runs_idempotency
    ON runs(tenant_id, idempotency_key) WHERE idempotency_key IS NOT NULL;
-- One run per (schedule, fire time): even if two schedulers race, a given
-- cron tick can only ever create one run.
CREATE UNIQUE INDEX IF NOT EXISTS uq_runs_schedule_fire
    ON runs(schedule_id, fire_time) WHERE schedule_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_runs_tenant ON runs(tenant_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_runs_status ON runs(status);

CREATE TABLE IF NOT EXISTS tasks (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    run_id           uuid NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    node_id          text NOT NULL,
    type             text NOT NULL,
    label            text NOT NULL,
    config           jsonb NOT NULL DEFAULT '{}'::jsonb,
    depends_on       text[] NOT NULL DEFAULT '{}',
    status           text NOT NULL DEFAULT 'pending',
    attempt          int NOT NULL DEFAULT 0,
    max_attempts     int NOT NULL DEFAULT 3,
    priority         int NOT NULL DEFAULT 0,
    timeout_seconds  int NOT NULL DEFAULT 30,
    available_at     timestamptz NOT NULL DEFAULT now(),
    lease_owner      text,
    lease_expires_at timestamptz,
    fencing_token    bigint NOT NULL DEFAULT 0,
    started_at       timestamptz,
    finished_at      timestamptz,
    output           jsonb,
    error            text,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE(run_id, node_id)
);
-- Claim index: ready/retry_wait tasks ordered by priority then availability.
CREATE INDEX IF NOT EXISTS idx_tasks_claim ON tasks(status, available_at, priority DESC);
CREATE INDEX IF NOT EXISTS idx_tasks_run ON tasks(run_id);
CREATE INDEX IF NOT EXISTS idx_tasks_tenant_status ON tasks(tenant_id, status);

CREATE TABLE IF NOT EXISTS task_logs (
    id         bigserial PRIMARY KEY,
    tenant_id  uuid NOT NULL,
    run_id     uuid NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    task_id    uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    level      text NOT NULL DEFAULT 'info',
    message    text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_task_logs_run ON task_logs(run_id, id);

-- Workers are global infrastructure, not tenant-owned.
CREATE TABLE IF NOT EXISTS workers (
    id                text PRIMARY KEY,
    name              text NOT NULL,
    hostname          text NOT NULL DEFAULT '',
    status            text NOT NULL DEFAULT 'online',
    concurrency       int NOT NULL DEFAULT 1,
    running_tasks     int NOT NULL DEFAULT 0,
    last_heartbeat_at timestamptz NOT NULL DEFAULT now(),
    started_at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS api_keys (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         text NOT NULL,
    prefix       text NOT NULL,
    key_hash     text NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_api_keys_tenant ON api_keys(tenant_id, created_at DESC);

CREATE TABLE IF NOT EXISTS audit_logs (
    id         bigserial PRIMARY KEY,
    tenant_id  uuid NOT NULL,
    actor      text NOT NULL,
    action     text NOT NULL,
    entity     text NOT NULL,
    entity_id  text NOT NULL DEFAULT '',
    detail     text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_audit_tenant ON audit_logs(tenant_id, id DESC);
