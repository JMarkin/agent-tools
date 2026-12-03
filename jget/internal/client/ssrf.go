package client

import (
	"context"
	"net"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"git.jmarkin.ru/jmarkin/agent-tools/jget/internal/errs"
)

// Guard blocks requests to loopback, private, link-local, metadata and other
// non-public ranges, at dial time and after every redirect.
type Guard struct {
	AllowPrivate bool
	allow        []*net.IPNet
	// origins are the code hosts the owner declared: writing one down is the
	// explicit statement that its address may be private.
	origins []origin
	// peers records the address a declared origin answered on, so Control trusts a
	// peer only after the guard asked for that declared name itself.
	mu    sync.Mutex
	peers map[string]struct{}
	// lookup resolves a host name; nil means the system resolver.
	lookup func(ctx context.Context, host string) ([]net.IPAddr, error)
	// dial connects to one checked literal; nil means a plain net.Dialer.
	dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// origin is one declared code-host origin, split so a check stays a compare.
type origin struct {
	host string
	port string
}

// httpsPort is the port a declared origin answers on when its base names none.
const httpsPort = "443"

// AllowOrigins exempts the origins of the declared code hosts. Every address
// those origins do not answer on keeps the private-range refusal.
func (g *Guard) AllowOrigins(bases []string) {
	for _, base := range bases {
		u, err := url.Parse(strings.TrimSpace(base))
		if err != nil || u.Hostname() == "" {
			continue
		}
		g.origins = append(g.origins, origin{host: strings.ToLower(u.Hostname()), port: portOf(u.Port())})
	}
}

// portOf returns the port an origin answers on, defaulting to the https one.
func portOf(port string) string {
	if port == "" {
		return httpsPort
	}
	return port
}

// isDeclared reports whether host:port is one of the declared origins.
func (g *Guard) isDeclared(host, port string) bool {
	if g == nil || len(g.origins) == 0 {
		return false
	}
	host = strings.ToLower(host)
	for _, o := range g.origins {
		if o.port == port && o.host == host {
			return true
		}
	}
	return false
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

// transitionNets are the IPv6 forms that carry an IPv4 address inside them.
var (
	nat64Nets     = parseCIDRs([]string{"64:ff9b::/96", "64:ff9b:1::/48"})
	sixToFourNets = parseCIDRs([]string{"2002::/16"})
	teredoNets    = parseCIDRs([]string{"2001::/32"})
)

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

// Check rejects one address, judging the address an IPv6 transition form
// carries rather than the wrapper that hides it.
func (g *Guard) Check(ip net.IP) error {
	if g == nil || g.AllowPrivate {
		return nil
	}
	inner := ip
	if embedded := embeddedIPv4(ip); embedded != nil {
		inner = embedded
	}
	for _, n := range g.allow {
		if n.Contains(ip) || n.Contains(inner) {
			return nil
		}
	}
	for _, n := range blockedNets {
		if n.Contains(inner) {
			return errs.New(errs.Blocked, "blocked non-public address %s", ip).
				WithHint("set JGET_SSRF_ALLOW_PRIVATE=1 or add a CIDR to JGET_SSRF_ALLOWLIST")
		}
	}
	return nil
}

// embeddedIPv4 returns the IPv4 address an IPv6 transition form carries, or nil
// for an address the policy can judge as it stands.
func embeddedIPv4(ip net.IP) net.IP {
	if v4 := ip.To4(); v4 != nil {
		return v4
	}
	v6 := ip.To16()
	if v6 == nil {
		return nil
	}
	switch {
	case inAnyNet(nat64Nets, v6):
		return v6[12:16]
	case inAnyNet(sixToFourNets, v6):
		return v6[2:6]
	case inAnyNet(teredoNets, v6):
		// Teredo stores the client address with every bit inverted.
		return net.IP{^v6[12], ^v6[13], ^v6[14], ^v6[15]}
	}
	return nil
}

// inAnyNet reports whether ip falls inside one of the given nets.
func inAnyNet(nets []*net.IPNet, ip net.IP) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// CheckURL rejects a URL whose host resolves to a blocked address. A literal
// address is checked without a lookup.
func (g *Guard) CheckURL(ctx context.Context, u *url.URL) error {
	host := u.Hostname()
	if host == "" {
		return errs.New(errs.Usage, "no host in %q", u.String())
	}
	port := portOf(u.Port())
	if ip := net.ParseIP(host); ip != nil {
		if g.isDeclared(host, port) {
			return nil
		}
		return g.Check(ip)
	}
	ips, err := g.resolve(ctx, host)
	if err != nil {
		return errs.Wrap(errs.Network, err, "resolve %s", host)
	}
	if g.isDeclared(host, port) {
		// The impersonated transport dials on its own, so this lookup is the only
		// place the guard sees the declared name; Control later matches its answer.
		g.record(ips, port)
		return nil
	}
	for _, ip := range ips {
		if err := g.Check(ip.IP); err != nil {
			return err
		}
	}
	return nil
}

// DialContext resolves the host, validates every address and dials the checked
// literals in order, so a DNS answer cannot swap a public address for a private
// one and one unreachable answer does not end the fetch. A declared origin skips
// the range check: the owner already vouched for its address.
func (g *Guard) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, errs.Wrap(errs.Network, err, "bad address %q", addr)
	}
	ips, err := g.resolve(ctx, host)
	if err != nil {
		return nil, errs.Wrap(errs.Network, err, "resolve %s", host)
	}
	if len(ips) == 0 {
		return nil, errs.New(errs.Network, "no address for %s", host)
	}
	targets, err := g.dialTargets(ips, host, port)
	if err != nil {
		return nil, err
	}
	dial := g.dial
	if dial == nil {
		d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
		dial = d.DialContext
	}
	var first error
	for _, target := range targets {
		conn, err := dial(ctx, network, target)
		if err == nil {
			return conn, nil
		}
		if first == nil {
			first = err
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, errs.Wrap(errs.Network, first, "connect to %s", host)
}

// dialTargets validates the whole resolved set before rendering the literals to
// dial, so an address the guard refuses is never reached even as a fallback.
func (g *Guard) dialTargets(ips []net.IPAddr, host, port string) ([]string, error) {
	declared := g.isDeclared(host, port)
	if declared {
		g.record(ips, port)
	}
	targets := make([]string, 0, len(ips))
	for _, ip := range ips {
		if !declared {
			if err := g.Check(ip.IP); err != nil {
				return nil, err
			}
		}
		targets = append(targets, net.JoinHostPort(ip.IP.String(), port))
	}
	return targets, nil
}

// Control validates the peer address inside the dialer, which is what the
// impersonated transport can reach.
func (g *Guard) Control(_, address string, _ syscall.RawConn) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return errs.Wrap(errs.Network, err, "bad address %q", address)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return errs.New(errs.Network, "bad address %q", address)
	}
	if g.isDeclared(host, port) || g.recorded(net.JoinHostPort(ip.String(), port)) {
		return nil
	}
	return g.Check(ip)
}

// resolve looks a name up through the injected resolver, or the system one.
func (g *Guard) resolve(ctx context.Context, host string) ([]net.IPAddr, error) {
	if g != nil && g.lookup != nil {
		return g.lookup(ctx, host)
	}
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

// record keeps the answers a declared origin gave, so Control can compare a peer
// against them without resolving a name of its own.
func (g *Guard) record(ips []net.IPAddr, port string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.peers == nil {
		g.peers = make(map[string]struct{}, len(ips))
	}
	for _, ip := range ips {
		if ip.IP != nil {
			g.peers[net.JoinHostPort(ip.IP.String(), port)] = struct{}{}
		}
	}
}

// recorded reports whether the guard itself resolved a declared origin to address.
func (g *Guard) recorded(address string) bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	_, ok := g.peers[address]
	return ok
}
