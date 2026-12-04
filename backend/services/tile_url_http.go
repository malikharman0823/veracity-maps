package services

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// These address ranges must never be used as public tile servers.
var blockedTileIPRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:2::/48"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff00::/8"),
	netip.MustParsePrefix("2001:db8::/32"),
}

func isPublicTileIP(ip netip.Addr) bool {
	if !ip.IsValid() {
		return false
	}

	ip = ip.Unmap()

	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}

	for _, blocked := range blockedTileIPRanges {
		if blocked.Contains(ip) {
			return false
		}
	}

	return true
}

// Creates an HTTP client that only connects to public IP addresses.
func NewSafeTileHTTPClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	transport := &http.Transport{
		Proxy: nil,

		DialContext: func(
			ctx context.Context,
			network string,
			address string,
		) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, fmt.Errorf("invalid tile server address")
			}

			var ips []netip.Addr

			// Handle IP addresses directly.
			if ip, err := netip.ParseAddr(host); err == nil {
				ips = []netip.Addr{ip}
			} else {
				ips, err = net.DefaultResolver.LookupNetIP(ctx, "ip", host)
				if err != nil {
					return nil, fmt.Errorf("could not resolve tile server")
				}
			}

			if len(ips) == 0 {
				return nil, fmt.Errorf("tile server has no IP addresses")
			}

			// Reject the entire hostname if any resolved address is unsafe.
			for _, ip := range ips {
				if !isPublicTileIP(ip) {
					return nil, fmt.Errorf("tile server resolves to a restricted IP address")
				}
			}

			var lastErr error

			// Connect directly to a validated IP.
			// This prevents DNS rebinding between validation and connection.
			for _, ip := range ips {
				target := net.JoinHostPort(ip.String(), port)

				conn, err := dialer.DialContext(ctx, network, target)
				if err == nil {
					return conn, nil
				}

				lastErr = err
			}

			return nil, fmt.Errorf("could not connect to tile server: %w", lastErr)
		},

		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		MaxIdleConns:          20,
		MaxIdleConnsPerHost:   5,
		MaxConnsPerHost:       16,
		IdleConnTimeout:       60 * time.Second,
	}

	return &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,

		// Only allow redirects to the same hostname.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("too many redirects")
			}

			if !strings.EqualFold(
				req.URL.Hostname(),
				via[0].URL.Hostname(),
			) {
				return fmt.Errorf("cross-host redirects are not allowed")
			}

			if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
				return fmt.Errorf("unsupported redirect protocol")
			}

			if err := ValidateTileServerURL(req.URL.String()); err != nil {
				return fmt.Errorf("invalid redirect target: %w", err)
			}

			return nil
		},
	}
}

// Performs basic URL checks before making a request.
// The dialer performs the actual IP-address security checks.
func ValidateTileServerURL(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid tile server URL")
	}

	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("only HTTP and HTTPS tile URLs are supported")
	}

	if parsed.Hostname() == "" {
		return fmt.Errorf("tile server hostname is required")
	}

	if parsed.User != nil {
		return fmt.Errorf("embedded URL credentials are not allowed")
	}

	if parsed.Fragment != "" {
		return fmt.Errorf("URL fragments are not supported")
	}

	return nil
}
