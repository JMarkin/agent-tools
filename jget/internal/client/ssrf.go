package client

import (
	"context"
	"net"
	"net/url"
	"syscall"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Guard blocks requests to loopback, private, link-local, metadata and other
// non-public ranges, at dial time and after every redirect.
type Guard struct {
	AllowPrivate bool
	allow        []*net.IPNet
}

// blockedCIDRs are the ranges a plain fetch must never reach.
var blockedCIDRs = []string{
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8",
	"169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.168.0.0/16",
	"198.18.0.0/15", "224.0.0.0/4", "240.0.0.0/4",
	"::/128", "::1/128", "fc00::/7", "fe80::/10", "ff00::/8",
}

// blocked nets, parsed once.
var blockedNets = parseCIDRs(blockedCIDRs)

// parseCIDRs parses a CIDR list, dropping entries that do not parse.
func parseCIDRs(list []string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(list))
	for _, c := range list {
		if _, n, err := net.ParseCIDR(c); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// NewGuard builds the guard from configuration.
func NewGuard(allowPrivate bool, allowlist []string) (*Guard, error) {
	g := &Guard{AllowPrivate: allowPrivate}
	for _, c := range allowlist {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			return nil, errs.Wrap(errs.Usage, err, "bad JGET_SSRF_ALLOWLIST entry %q", c)
		}
		g.allow = append(g.allow, n)
	}
	return g, nil
}

// Check rejects one address.
func (g *Guard) Check(ip net.IP) error {
	if g == nil || g.AllowPrivate {
		return nil
	}
	for _, n := range g.allow {
		if n.Contains(ip) {
			return nil
		}
	}
	for _, n := range blockedNets {
		if n.Contains(ip) {
			return errs.New(errs.Blocked, "blocked non-public address %s", ip).
				WithHint("set JGET_SSRF_ALLOW_PRIVATE=1 or add a CIDR to JGET_SSRF_ALLOWLIST")
		}
	}
	return nil
}

// CheckURL rejects a URL whose host resolves to a blocked address. A literal
// address is checked without a lookup.
func (g *Guard) CheckURL(ctx context.Context, u *url.URL) error {
	host := u.Hostname()
	if host == "" {
		return errs.New(errs.Usage, "no host in %q", u.String())
	}
	if ip := net.ParseIP(host); ip != nil {
		return g.Check(ip)
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return errs.Wrap(errs.Network, err, "resolve %s", host)
	}
	for _, ip := range ips {
		if err := g.Check(ip.IP); err != nil {
			return err
		}
	}
	return nil
}

// DialContext resolves the host, validates every address and dials a checked
// one, so a DNS answer cannot swap a public address for a private one.
func (g *Guard) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, errs.Wrap(errs.Network, err, "bad address %q", addr)
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, errs.Wrap(errs.Network, err, "resolve %s", host)
	}
	if len(ips) == 0 {
		return nil, errs.New(errs.Network, "no address for %s", host)
	}
	for _, ip := range ips {
		if err := g.Check(ip.IP); err != nil {
			return nil, err
		}
	}
	d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	return d.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
}

// Control validates the peer address inside the dialer, which is what the
// impersonated transport can reach.
func (g *Guard) Control(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errs.Wrap(errs.Network, err, "bad address %q", address)
	}
	return g.Check(net.ParseIP(host))
}
