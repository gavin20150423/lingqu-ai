package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// PriceSource identifies a public, anonymous model catalog. Only New API sites
// have a configurable origin. The endpoint path is determined by Kind.
type PriceSource struct {
	Kind string `json:"kind"`
	URL  string `json:"url,omitempty"`
}

// SourceQuote retains the full source model ID. A non-empty Issue means the
// quote cannot be applied. The target channel supplies Platform separately.
type SourceQuote struct {
	Provider string              `json:"provider"`
	Currency string              `json:"currency"`
	Model    string              `json:"model"`
	Price    ChannelModelPricing `json:"price"`
	Issue    string              `json:"issue,omitempty"`
}

var fixedPriceSources = map[string]string{
	"basellm":    "https://basellm.github.io/llm-metadata/api/all.json",
	"models":     "https://models.dev/api.json",
	"openrouter": "https://openrouter.ai/api/v1/models",
}

var priceSourceHost = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

// ValidatePriceSource checks the stored configuration without causing a DNS
// lookup. Every actual fetch independently validates and pins all DNS answers.
func ValidatePriceSource(src PriceSource) error {
	_, err := priceSourceEndpoint(src)
	return err
}

func priceSourceEndpoint(src PriceSource) (*url.URL, error) {
	if endpoint, ok := fixedPriceSources[src.Kind]; ok {
		if src.URL != "" && src.URL != endpoint {
			return nil, errors.New("built-in price source URL cannot be overridden")
		}
		return url.Parse(endpoint)
	}
	var path string
	switch src.Kind {
	case "newapi":
		path = "/api/pricing"
	case "ratio":
		path = "/api/ratio_config"
	default:
		return nil, errors.New("unknown price source")
	}
	invalid := errors.New("expected a public HTTPS domain or its " + path + " URL without credentials, query or fragment")
	if len(src.URL) > 320 || strings.ContainsAny(src.URL, "%?#") {
		return nil, invalid
	}
	u, err := url.Parse(src.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" ||
		(u.Path != "" && u.Path != "/" && u.Path != path) {
		return nil, invalid
	}
	host := strings.ToLower(u.Hostname())
	if len(host) > 253 || !priceSourceHost.MatchString(host) || isBlockedHostname(host) ||
		(strings.ToLower(u.Host) != host && strings.ToLower(u.Host) != host+":443") {
		return nil, invalid
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".home.arpa", ".onion"} {
		if strings.HasSuffix(host, suffix) {
			return nil, invalid
		}
	}
	return &url.URL{Scheme: "https", Host: host, Path: path}, nil
}

// In addition to the monitor's local/private/CGNAT rules, exclude non-public
// special-use addresses, translation/tunnel prefixes and Azure's platform IP.
var priceSourceReserved = mustParseCIDRs([]string{
	"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24",
	"203.0.113.0/24", "240.0.0.0/4", "168.63.129.16/32",
	"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20",
})

func publicPriceAddresses(addrs []net.IPAddr) bool {
	for _, a := range addrs {
		ip := a.IP
		if a.Zone != "" || !ip.IsGlobalUnicast() || isPrivateIP(ip) || (ip.To4() == nil && ip[0]&0xe0 != 0x20) {
			return false
		}
		for _, network := range priceSourceReserved {
			if network.Contains(ip) {
				return false
			}
		}
	}
	return len(addrs) > 0
}

// FetchPriceCatalog accepts no request headers, credentials, or custom proxy.
// Pin the IPs while retaining the original hostname for TLS and the Host header.
func FetchPriceCatalog(ctx context.Context, src PriceSource) ([]SourceQuote, error) {
	endpoint, err := priceSourceEndpoint(src)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, endpoint.Hostname()+".")
	if err != nil || !publicPriceAddresses(addrs) {
		return nil, errors.New("price source must resolve to public addresses only")
	}
	dialer := net.Dialer{Timeout: 4 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != net.JoinHostPort(endpoint.Hostname(), "443") {
				return nil, errors.New("unexpected price source destination")
			}
			for _, a := range addrs {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(a.IP.String(), "443"))
				if err == nil {
					return conn, nil
				}
			}
			return nil, errors.New("unable to connect to price source")
		},
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  10 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
		DisableKeepAlives:      true,
	}
	// Limit the decompressed response too. models.dev contains thousands of
	// models. Custom hosts only need space for the two New API pricing formats.
	limit := int64(4 << 20)
	if _, builtin := fixedPriceSources[src.Kind]; builtin {
		limit = 16 << 20
	}
	body, err := readPriceSource(ctx, transport, endpoint.String(), limit)
	if err != nil {
		return nil, err
	}
	return parsePriceCatalog(src.Kind, endpoint.Hostname(), body)
}

func readPriceSource(ctx context.Context, transport http.RoundTripper, endpoint string, limit int64) ([]byte, error) {
	client := http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("invalid price source URL")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("price source request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("price source returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return nil, errors.New("price source response too large")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(body)) > limit {
		return nil, errors.New("invalid or oversized price source response")
	}
	return body, nil
}
