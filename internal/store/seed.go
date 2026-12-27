package store

import (
	"context"
	"encoding/json"
	"time"

	"golang.org/x/crypto/bcrypt"

	"orbitflow/internal/domain"
)

// Seed creates the demo tenant/user/workflows/schedule on an empty DB.
func (s *Store) Seed(ctx context.Context) error {
	// Serialize seeding across processes starting at the same time.
	lockConn, err := s.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer lockConn.Release()
	if _, err := lockConn.Exec(ctx, `SELECT pg_advisory_lock(727272001)`); err != nil {
		return err
	}
	defer lockConn.Exec(ctx, `SELECT pg_advisory_unlock(727272001)`)
	var n int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("demo1234"), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var tenantID, userID string
	if err := tx.QueryRow(ctx, `INSERT INTO tenants(name) VALUES ('Demo Workspace') RETURNING id::text`).Scan(&tenantID); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx,
		`INSERT INTO users(tenant_id,email,name,password_hash,role)
		 VALUES ($1::uuid,'demo@orbitflow.local','Demo User',$2,'admin') RETURNING id::text`,
		tenantID, string(hash)).Scan(&userID); err != nil {
		return err
	}

	etl := domain.Definition{Nodes: []domain.Node{
		{ID: "extract_orders", Type: "transform_json", Label: "Extract orders",
			Config:      json.RawMessage(`{"input":{"source":"orders_api","rows":1280,"region":"ap-southeast"},"pick":["source","rows"]}`),
			MaxAttempts: 3, TimeoutSeconds: 30, Priority: 5},
		{ID: "extract_users", Type: "delay", Label: "Extract users",
			Config: json.RawMessage(`{"ms":600}`), MaxAttempts: 3, TimeoutSeconds: 30, Priority: 5},
		{ID: "checksum", Type: "compute_hash", Label: "Checksum batch",
			Config:    json.RawMessage(`{"input":"orders+users batch","iterations":20000}`),
			DependsOn: []string{"extract_orders", "extract_users"}, MaxAttempts: 3, TimeoutSeconds: 30},
		{ID: "transform", Type: "transform_json", Label: "Transform & enrich",
			Config:    json.RawMessage(`{"input":{"rows":1280},"set":{"currency":"VND","enriched":true}}`),
			DependsOn: []string{"checksum"}, MaxAttempts: 3, TimeoutSeconds: 30},
		{ID: "load_warehouse", Type: "delay", Label: "Load warehouse",
			Config: json.RawMessage(`{"ms":800}`), DependsOn: []string{"transform"},
			MaxAttempts: 3, TimeoutSeconds: 60},
		{ID: "notify", Type: "webhook_mock", Label: "Notify Slack (mock)",
			Config:    json.RawMessage(`{"payload":{"text":"ETL pipeline finished","channel":"#data"}}`),
			DependsOn: []string{"load_warehouse"}, MaxAttempts: 3, TimeoutSeconds: 30},
	}}
	health := domain.Definition{Nodes: []domain.Node{
		{ID: "probe", Type: "http_probe", Label: "Probe example.com",
			Config:      json.RawMessage(`{"url":"https://example.com"}`),
			MaxAttempts: 3, TimeoutSeconds: 10, Priority: 10},
		{ID: "report", Type: "echo", Label: "Record result",
			Config:    json.RawMessage(`{"message":"health check ok"}`),
			DependsOn: []string{"probe"}, MaxAttempts: 1, TimeoutSeconds: 10},
	}}
	retryDemo := domain.Definition{Nodes: []domain.Node{
		{ID: "flaky_step", Type: "flaky", Label: "Flaky API call (fails twice)",
			Config: json.RawMessage(`{"fail_times":2}`), MaxAttempts: 3, TimeoutSeconds: 30, Priority: 5},
		{ID: "after_flaky", Type: "echo", Label: "Recovered",
			Config:    json.RawMessage(`{"message":"flaky step eventually succeeded"}`),
			DependsOn: []string{"flaky_step"}, MaxAttempts: 1, TimeoutSeconds: 10},
		{ID: "broken_step", Type: "always_fail", Label: "Always fails (goes to DLQ)",
			Config:      json.RawMessage(`{"message":"upstream permanently broken"}`),
			MaxAttempts: 2, TimeoutSeconds: 10},
		{ID: "after_broken", Type: "echo", Label: "Never runs (skipped)",
			Config:    json.RawMessage(`{"message":"unreachable"}`),
			DependsOn: []string{"broken_step"}, MaxAttempts: 1, TimeoutSeconds: 10},
	}}

	ids := map[string]string{}
	for _, wf := range []struct {
		key, name, desc string
		def             domain.Definition
	}{
		{"etl", "ETL Pipeline", "Extract orders + users in parallel, checksum, transform, load, notify.", etl},
		{"health", "Website Health Check", "Probes a public URL on a cron schedule and records the result.", health},
		{"retry", "Retry & DLQ Demo", "One flaky step that recovers, one broken step that lands in the dead-letter queue.", retryDemo},
	} {
		normalized, err := domain.ValidateDefinition(wf.def)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(normalized)
		var id string
		if err := tx.QueryRow(ctx,
			`INSERT INTO workflows(tenant_id,name,description,definition)
			 VALUES ($1::uuid,$2,$3,$4::jsonb) RETURNING id::text`,
			tenantID, wf.name, wf.desc, string(raw)).Scan(&id); err != nil {
			return err
		}
		ids[wf.key] = id
	}

	// One enabled schedule: health check every 15 minutes.
	cronExpr := "*/15 * * * *"
	parsed, err := domain.ParseCron(cronExpr)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO schedules(tenant_id,workflow_id,cron_expr,enabled,next_run_at)
		 VALUES ($1::uuid,$2::uuid,$3,true,$4)`,
		tenantID, ids["health"], cronExpr, parsed.Next(time.Now())); err != nil {
		return err
	}

	// One starter run so the dashboard has live data immediately.
	if _, _, err := createRunTx(ctx, tx, tenantID, ids["etl"], "seed", nil, nil, nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
