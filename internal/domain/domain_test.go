package domain

import (
	"encoding/json"
	"testing"
	"time"
)

func node(id, typ string, deps ...string) Node {
	return Node{ID: id, Type: typ, DependsOn: deps}
}

func TestValidateDefinitionOKAndDefaults(t *testing.T) {
	def, err := ValidateDefinition(Definition{Nodes: []Node{
		node("a", "echo"),
		node("b", "delay", "a"),
		node("c", "echo", "a"),
		node("d", "webhook_mock", "b", "c"),
	}})
	if err != nil {
		t.Fatalf("valid DAG rejected: %v", err)
	}
	for _, n := range def.Nodes {
		if n.MaxAttempts != DefaultAttempts || n.TimeoutSeconds != DefaultTimeout {
			t.Errorf("node %s defaults not filled: %+v", n.ID, n)
		}
		if n.DependsOn == nil || len(n.Config) == 0 {
			t.Errorf("node %s nil depends_on/config after normalize", n.ID)
		}
		if n.Label == "" {
			t.Errorf("node %s label not defaulted", n.ID)
		}
	}
}

func TestValidateDefinitionRejects(t *testing.T) {
	cases := map[string]Definition{
		"empty":          {Nodes: nil},
		"duplicate node": {Nodes: []Node{node("a", "echo"), node("a", "delay")}},
		"missing dep":    {Nodes: []Node{node("a", "echo", "ghost")}},
		"self dep":       {Nodes: []Node{node("a", "echo", "a")}},
		"cycle": {Nodes: []Node{
			node("a", "echo", "c"), node("b", "echo", "a"), node("c", "echo", "b")}},
		"unknown type":   {Nodes: []Node{node("a", "shell")}},
		"bad id":         {Nodes: []Node{node("a b!", "echo")}},
		"dup dep":        {Nodes: []Node{node("a", "echo"), node("b", "echo", "a", "a")}},
		"attempts high":  {Nodes: []Node{{ID: "a", Type: "echo", MaxAttempts: 99}}},
		"attempts neg":   {Nodes: []Node{{ID: "a", Type: "echo", MaxAttempts: -1}}},
		"timeout high":   {Nodes: []Node{{ID: "a", Type: "echo", TimeoutSeconds: 99999}}},
		"priority range": {Nodes: []Node{{ID: "a", Type: "echo", Priority: 500}}},
		"config not obj": {Nodes: []Node{{ID: "a", Type: "echo", Config: json.RawMessage(`[1,2]`)}}},
	}
	for name, def := range cases {
		if _, err := ValidateDefinition(def); err == nil {
			t.Errorf("%s: expected error, got nil", name)
		}
	}
}

func TestCronNext(t *testing.T) {
	cases := []struct {
		expr string
		from string
		want string
	}{
		{"*/15 * * * *", "2026-12-27T10:07:30Z", "2026-12-27T10:15:00Z"},
		{"*/15 * * * *", "2026-12-27T10:15:00Z", "2026-12-27T10:30:00Z"}, // strictly after
		{"0 9 * * *", "2026-12-27T08:59:00Z", "2026-12-27T09:00:00Z"},
		{"0 9 * * *", "2026-12-27T09:00:00Z", "2026-12-28T09:00:00Z"}, // next day
		{"30 23 * * *", "2026-12-27T23:31:00Z", "2026-12-28T23:30:00Z"},
		{"0 0 1 * *", "2026-12-27T12:00:00Z", "2027-01-01T00:00:00Z"},      // month rollover
		{"0 9-17/2 * * *", "2026-12-27T10:00:00Z", "2026-12-27T11:00:00Z"}, // range+step
		{"0,30 9 * * *", "2026-12-27T09:05:00Z", "2026-12-27T09:30:00Z"},   // list
		{"0 9 * * 1", "2026-12-27T10:00:00Z", "2026-12-28T09:00:00Z"},      // 2026-12-27 is Sunday; next Monday
		{"0 0 29 2 *", "2027-03-01T00:00:00Z", "2028-02-29T00:00:00Z"},     // leap day
	}
	for _, tc := range cases {
		c, err := ParseCron(tc.expr)
		if err != nil {
			t.Fatalf("ParseCron(%q): %v", tc.expr, err)
		}
		from, _ := time.Parse(time.RFC3339, tc.from)
		got := c.Next(from).Format(time.RFC3339)
		if got != tc.want {
			t.Errorf("cron %q from %s: got %s want %s", tc.expr, tc.from, got, tc.want)
		}
	}
}

func TestCronInvalid(t *testing.T) {
	for _, expr := range []string{
		"", "* * * *", "* * * * * *", "61 * * * *", "* 24 * * *",
		"*/0 * * * *", "a b c d e", "5-2 * * * *", "0 9 32 * *", "0 9 * 13 *",
	} {
		if _, err := ParseCron(expr); err == nil {
			t.Errorf("ParseCron(%q): expected error", expr)
		}
	}
	// Impossible date parses but never fires.
	c, err := ParseCron("0 0 31 2 *")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Next(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); !got.IsZero() {
		t.Errorf("Feb 31 should never fire, got %v", got)
	}
}

func TestBackoffGrowsAndStaysInBounds(t *testing.T) {
	prevMax := time.Duration(0)
	for attempt := 1; attempt <= 8; attempt++ {
		lo := Backoff(attempt, 0)
		hi := Backoff(attempt, 0.999999)
		if lo > hi {
			t.Fatalf("attempt %d: lo %v > hi %v", attempt, lo, hi)
		}
		if hi > BackoffCap {
			t.Errorf("attempt %d: backoff %v exceeds cap %v", attempt, hi, BackoffCap)
		}
		if lo*2 < hi && attempt < 6 { // equal jitter: [d/2, d]
			t.Errorf("attempt %d: jitter band too wide lo=%v hi=%v", attempt, lo, hi)
		}
		if attempt <= 5 && hi <= prevMax {
			t.Errorf("attempt %d: max backoff %v did not grow past %v", attempt, hi, prevMax)
		}
		prevMax = hi
	}
	if got := Backoff(1, 0); got != BackoffBase/2 {
		t.Errorf("first retry min backoff = %v, want %v", got, BackoffBase/2)
	}
}

func TestFencingDecision(t *testing.T) {
	// Current owner with current token may write.
	if !CanWriteResult(TaskRunning, "worker-a", 7, "worker-a", 7) {
		t.Error("legitimate owner rejected")
	}
	// Zombie worker with an old token (task reclaimed, token bumped).
	if CanWriteResult(TaskRunning, "worker-b", 8, "worker-a", 7) {
		t.Error("stale fencing token accepted")
	}
	// Same token value but different owner.
	if CanWriteResult(TaskRunning, "worker-b", 7, "worker-a", 7) {
		t.Error("wrong lease owner accepted")
	}
	// Task no longer running (already completed / reclaimed to ready).
	if CanWriteResult(TaskReady, "", 8, "worker-a", 7) {
		t.Error("write to non-running task accepted")
	}
	if CanWriteResult(TaskSucceeded, "worker-a", 7, "worker-a", 7) {
		t.Error("double completion accepted")
	}
}
