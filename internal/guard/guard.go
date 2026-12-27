// Package guard keeps fetches of user-supplied addresses away from private
// networks: it resolves a name itself, refuses it if any answer is private and
// connects to the address it checked, so there is no second lookup.
package guard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"
)

// Refused is the reason phrase the proxy sends for a blocked address.
const Refused = "Blocked by KeepIt"

var ErrBlocked = errors.New(Refused + ": private network address")

type Guard struct {
	lookup  func(context.Context, string) ([]netip.Addr, error)
	allowed map[netip.AddrPort]bool
	dialer  net.Dialer
}

type Option func(*Guard)

// AllowForTest lets tests reach a server on this machine. It is only reachable
// from Go code; no setting or environment variable leads to it.
func AllowForTest(address string) Option {
	return func(g *Guard) { g.allowed[netip.MustParseAddrPort(address)] = true }
}

// ResolverForTest replaces name lookup.
func ResolverForTest(lookup func(context.Context, string) ([]netip.Addr, error)) Option {
	return func(g *Guard) { g.lookup = lookup }
}

func New(options ...Option) *Guard {
	g := &Guard{
		lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
		allowed: map[netip.AddrPort]bool{},
		dialer:  net.Dialer{Timeout: 15 * time.Second},
	}
	for _, option := range options {
		option(g)
	}
	return g
}

var blockedPrefixes = prefixes(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
	"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15",
	"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
	// IPv6: unspecified, loopback and IPv4-compatible; translated; NAT64; discard; Teredo and other
	// protocol assignments; documentation; 6to4; segment routing; unique local; link local; site local; multicast.
	"::/96", "::ffff:0:0:0/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23",
	"2001:db8::/32", "2002::/16", "3fff::/20", "5f00::/16", "fc00::/7", "fe80::/10", "fec0::/10", "ff00::/8",
)

func prefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(list))
	for i, s := range list {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

// Blocked reports whether an address belongs to a private or special network.
func Blocked(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.Zone() != "" {
		return true
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// localNetworks are this machine's own subnets: home devices can have public IPv6 addresses.
func localNetworks() []netip.Prefix {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []netip.Prefix
	for _, a := range addresses {
		p, err := netip.ParsePrefix(a.String())
		if err != nil || (p.Addr().Is6() && p.Bits() < 48) || (p.Addr().Is4() && p.Bits() < 16) {
			continue
		}
		out = append(out, p.Masked())
	}
	return out
}

func (g *Guard) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip}, nil
	}
	return g.lookup(ctx, host)
}

// Dial connects to host:port only if every address of the host is public.
func (g *Guard) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	port, err := net.LookupPort("tcp", portText)
	if err != nil {
		return nil, err
	}
	ips, err := g.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no such host %s", host)
	}
	local := localNetworks()
	for _, ip := range ips {
		if g.allowed[netip.AddrPortFrom(ip.Unmap(), uint16(port))] {
			continue
		}
		if Blocked(ip) || inside(local, ip.Unmap()) {
			return nil, ErrBlocked
		}
	}
	for _, ip := range ips {
		var conn net.Conn
		conn, err = g.dialer.DialContext(ctx, network, netip.AddrPortFrom(ip.Unmap(), uint16(port)).String())
		if err == nil {
			return conn, nil
		}
	}
	return nil, err
}

func inside(networks []netip.Prefix, ip netip.Addr) bool {
	for _, p := range networks {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
