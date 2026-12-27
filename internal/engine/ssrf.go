package engine

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

// SSRF guard for http_probe.
//
// Defence in depth, because a workflow author must not be able to make a
// worker call cloud metadata endpoints or internal services:
//  1. scheme allow-list (http/https only),
//  2. every resolved IP must be a public address (loopback, RFC1918,
//     link-local incl. 169.254.169.254, CGNAT, multicast, reserved and
//     documentation ranges are rejected),
//  3. the dialer re-resolves and dials the *validated* IP directly, so a
//     DNS answer that changes between check and connect (rebinding) still
//     cannot reach a private address,
//  4. redirects are re-validated hop by hop (and the dialer check applies
//     to the redirect target too).

var blockedNets []*net.IPNet

func init() {
	for _, cidr := range []string{
		"0.0.0.0/8",       // "this host"
		"100.64.0.0/10",   // CGNAT shared address space
		"192.0.0.0/24",    // IETF special registry
		"192.0.2.0/24",    // TEST-NET-1
		"198.51.100.0/24", // TEST-NET-2
		"203.0.113.0/24",  // TEST-NET-3
		"198.18.0.0/15",   // benchmarking
		"240.0.0.0/4",     // reserved
		"255.255.255.255/32",
		"64:ff9b::/96",  // NAT64 (can embed private v4)
		"100::/64",      // discard-only
		"2001:db8::/32", // documentation
		"fc00::/7",      // unique local
		"fe80::/10",     // link local
	} {
		_, n, err := net.ParseCIDR(cidr)
		if err == nil {
			blockedNets = append(blockedNets, n)
		}
	}
}

// IsPublicIP reports whether ip is a routable public address.
func IsPublicIP(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() ||
		ip.IsInterfaceLocalMulticast() {
		return false
	}
	for _, n := range blockedNets {
		if n.Contains(ip) {
			return false
		}
	}
	return true
}

// Resolver abstracts DNS so tests can inject answers.
type Resolver interface {
	LookupIP(ctx context.Context, host string) ([]net.IP, error)
}

type systemResolver struct{}

func (systemResolver) LookupIP(ctx context.Context, host string) ([]net.IP, error) {
	return net.DefaultResolver.LookupIP(ctx, "ip", host)
}

var defaultResolver Resolver = systemResolver{}

// ValidateProbeURL checks scheme and that every address the host resolves
// to is public. It returns the parsed URL and the validated IPs.
func ValidateProbeURL(ctx context.Context, raw string, resolver Resolver) (*url.URL, []net.IP, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, nil, fmt.Errorf("invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, nil, fmt.Errorf("url scheme %q is not allowed (http/https only)", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return nil, nil, fmt.Errorf("url has no host")
	}
	if strings.EqualFold(host, "metadata.google.internal") {
		return nil, nil, fmt.Errorf("host %q is blocked", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if !IsPublicIP(ip) {
			return nil, nil, fmt.Errorf("url host %s is not a public IP address", host)
		}
		return u, []net.IP{ip}, nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ips, err := resolver.LookupIP(lookupCtx, host)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve %s: %w", host, err)
	}
	if len(ips) == 0 {
		return nil, nil, fmt.Errorf("resolve %s: no addresses", host)
	}
	for _, ip := range ips {
		if !IsPublicIP(ip) {
			return nil, nil, fmt.Errorf("host %s resolves to non-public address %s", host, ip)
		}
	}
	return u, ips, nil
}

// guardedDialContext returns a DialContext that only ever dials validated
// public IPs. addr is "host:port" as chosen by the HTTP transport
// (including redirect targets); the host is re-resolved and re-checked
// here, then the validated IP is dialed directly.
func guardedDialContext(resolver Resolver) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		var ips []net.IP
		if ip := net.ParseIP(host); ip != nil {
			ips = []net.IP{ip}
		} else {
			ips, err = resolver.LookupIP(ctx, host)
			if err != nil {
				return nil, err
			}
		}
		var lastErr error
		for _, ip := range ips {
			if !IsPublicIP(ip) {
				return nil, fmt.Errorf("blocked dial to non-public address %s (%s)", ip, host)
			}
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("no addresses for %s", host)
		}
		return nil, lastErr
	}
}
