package engine

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

type fakeResolver map[string][]net.IP

func (f fakeResolver) LookupIP(_ context.Context, host string) ([]net.IP, error) {
	ips, ok := f[host]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	return ips, nil
}

func TestSSRFGuardBlocksPrivateAndMetadata(t *testing.T) {
	ctx := context.Background()
	resolver := fakeResolver{
		"public.example":  {net.ParseIP("93.184.216.34")},
		"sneaky.example":  {net.ParseIP("93.184.216.34"), net.ParseIP("10.0.0.5")},
		"meta.example":    {net.ParseIP("169.254.169.254")},
		"v6local.example": {net.ParseIP("::1")},
	}
	blocked := []string{
		"http://127.0.0.1/admin",
		"http://127.0.0.1:2379/v2/keys",
		"https://10.0.0.5/",
		"http://172.16.3.4/",
		"http://192.168.1.1/",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::1]/",
		"http://[fe80::1]/",
		"http://0.0.0.0/",
		"http://100.64.1.1/", // CGNAT
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://sneaky.example/", // one public + one private answer
		"http://meta.example/",
		"http://v6local.example/",
		"ftp://public.example/file",
		"file:///etc/passwd",
		"gopher://public.example/",
		"http://",
		"not a url",
	}
	for _, raw := range blocked {
		if _, _, err := ValidateProbeURL(ctx, raw, resolver); err == nil {
			t.Errorf("SSRF guard allowed %q", raw)
		}
	}
	allowed := []string{
		"https://public.example/health",
		"http://93.184.216.34/",
		"https://8.8.8.8/dns-query",
	}
	for _, raw := range allowed {
		if _, _, err := ValidateProbeURL(ctx, raw, resolver); err != nil {
			t.Errorf("SSRF guard blocked legitimate %q: %v", raw, err)
		}
	}
}

func TestIsPublicIP(t *testing.T) {
	for ip, want := range map[string]bool{
		"8.8.8.8": true, "93.184.216.34": true, "1.1.1.1": true,
		"127.0.0.1": false, "10.1.2.3": false, "172.31.255.255": false,
		"192.168.0.1": false, "169.254.169.254": false, "::1": false,
		"fd00::1": false, "fe80::1": false, "224.0.0.1": false,
		"192.0.2.1": false, "198.18.0.1": false,
	} {
		if got := IsPublicIP(net.ParseIP(ip)); got != want {
			t.Errorf("IsPublicIP(%s)=%v want %v", ip, got, want)
		}
	}
}

func TestHandlers(t *testing.T) {
	ctx := context.Background()

	out, err := Execute(ctx, "flaky", json.RawMessage(`{"fail_times":2}`), 1)
	if err == nil || out != nil {
		t.Errorf("flaky attempt 1 should fail, got out=%v err=%v", out, err)
	}
	if _, err := Execute(ctx, "flaky", json.RawMessage(`{"fail_times":2}`), 3); err != nil {
		t.Errorf("flaky attempt 3 should succeed: %v", err)
	}
	if _, err := Execute(ctx, "always_fail", json.RawMessage(`{"message":"boom"}`), 1); err == nil ||
		!strings.Contains(err.Error(), "boom") {
		t.Errorf("always_fail: %v", err)
	}
	out, err = Execute(ctx, "transform_json",
		json.RawMessage(`{"input":{"a":1,"b":2},"pick":["a"],"set":{"c":3}}`), 1)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(out)
	if string(raw) != `{"result":{"a":1,"c":3}}` {
		t.Errorf("transform_json = %s", raw)
	}
	out, err = Execute(ctx, "compute_hash", json.RawMessage(`{"input":"orbit","iterations":100}`), 1)
	if err != nil {
		t.Fatal(err)
	}
	if h := out.(map[string]any)["sha256"].(string); len(h) != 64 {
		t.Errorf("hash length %d", len(h))
	}
	if _, err := Execute(ctx, "shell", json.RawMessage(`{"cmd":"rm -rf /"}`), 1); err == nil {
		t.Error("shell handler must not exist")
	}
	// Delay respects context cancellation (task timeout path).
	cancelCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := Execute(cancelCtx, "delay", json.RawMessage(`{"ms":5000}`), 1); err == nil {
		t.Error("delay should abort on ctx cancel")
	}
	if time.Since(start) > time.Second {
		t.Error("delay did not abort promptly")
	}
	// http_probe to loopback is refused before any dial.
	if _, err := Execute(ctx, "http_probe", json.RawMessage(`{"url":"http://127.0.0.1:8080/"}`), 1); err == nil {
		t.Error("http_probe to loopback must be blocked")
	}
}
