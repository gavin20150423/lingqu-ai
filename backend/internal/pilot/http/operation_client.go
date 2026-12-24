package httpapi

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Configured upstreams and webhooks can carry credentials. Dial the exact
// address that was checked and never replay a request on a redirect.
func operationClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext:            operationDial,
			DisableKeepAlives:      true,
			ForceAttemptHTTP2:      true,
			TLSHandshakeTimeout:    10 * time.Second,
			MaxResponseHeaderBytes: 1 << 20,
		},
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

var restrictedOperationsNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
}

func operationAddressAllowed(addr netip.Addr, host string) bool {
	addr = addr.Unmap()
	if !addr.IsValid() || addr.Zone() != "" {
		return false
	}
	if addr.IsPrivate() || addr.IsLoopback() {
		// Private legacy installations opt in by exact hostname, never by suffix.
		for _, name := range strings.Split(os.Getenv("SUBPILOT_OPERATIONS_HOSTS"), ",") {
			if host != "" && strings.EqualFold(strings.TrimSpace(name), host) {
				return true
			}
		}
		return false
	}
	if !addr.IsGlobalUnicast() {
		return false
	}
	for _, prefix := range restrictedOperationsNetworks {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// PublicBalanceHTTPURL permits direct, literal public IPs only. In particular,
// never apply a legacy private-host exception to the cleartext balance path.
func PublicBalanceHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || strings.ContainsAny(raw, "?#\\ \t\r\n") ||
		strings.ContainsAny(u.Path, "\x00\r\n\\") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	addr, err := netip.ParseAddr(u.Hostname())
	if err != nil || addr.Is4In6() || addr.Zone() != "" || addr.Is6() != strings.HasPrefix(u.Host, "[") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	return operationAddressAllowed(addr, "")
}

func operationDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return nil, errors.New("invalid upstream address")
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(addresses) == 0 {
		return nil, errors.New("upstream name unavailable")
	}
	dialer := net.Dialer{Timeout: 10 * time.Second}
	for _, addr := range addresses {
		if !operationAddressAllowed(addr, host) {
			continue
		}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(addr.Unmap().String(), port))
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, errors.New("upstream unavailable or restricted")
}
