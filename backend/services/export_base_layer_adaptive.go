package services

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

var (
	primaryLANIPOnce sync.Once
	primaryLANIP     string
)

func detectPrimaryLANIPv4() string {
	primaryLANIPOnce.Do(func() {
		if envHost := strings.TrimSpace(os.Getenv("NETWORK_HOST")); envHost != "" {
			primaryLANIP = envHost
			return
		}
		if conn, err := net.DialTimeout("udp", "8.8.8.8:80", 500*time.Millisecond); err == nil {
			if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil && addr.IP.To4() != nil && !addr.IP.IsLoopback() {
				primaryLANIP = addr.IP.To4().String()
			}
			_ = conn.Close()
		}
		if primaryLANIP != "" {
			return
		}
		ifaces, err := net.Interfaces()
		if err != nil {
			return
		}
		for _, iface := range ifaces {
			if (iface.Flags&net.FlagUp) == 0 || (iface.Flags&net.FlagLoopback) != 0 {
				continue
			}
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, a := range addrs {
				ipNet, ok := a.(*net.IPNet)
				if !ok || ipNet.IP == nil {
					continue
				}
				ip4 := ipNet.IP.To4()
				if ip4 != nil && !ip4.IsLoopback() && !ip4.IsLinkLocalUnicast() {
					primaryLANIP = ip4.String()
					return
				}
			}
		}
	})
	return primaryLANIP
}

// ResolveNetworkHost replaces loopback hosts (localhost/127.0.0.1/::1) with the machine's
// primary LAN IPv4 address while preserving the port.
func ResolveNetworkHost(rHost string) string {
	trimmed := strings.TrimSpace(rHost)
	if trimmed == "" {
		return ""
	}
	host := trimmed
	port := ""
	if h, p, err := net.SplitHostPort(trimmed); err == nil {
		host = h
		port = p
	}
	low := strings.ToLower(strings.Trim(host, "[]"))
	if low == "localhost" || low == "127.0.0.1" || low == "::1" || low == "0.0.0.0" {
		if lan := detectPrimaryLANIPv4(); lan != "" {
			if port != "" {
				return net.JoinHostPort(lan, port)
			}
			return lan
		}
	}
	return trimmed
}

func newProviderHTTPClient(maxIdlePerHost int, timeout time.Duration) *http.Client {
	if maxIdlePerHost < 8 {
		maxIdlePerHost = 8
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   10 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ForceAttemptHTTP2:     false,
			TLSNextProto:          make(map[string]func(authority string, c *tls.Conn) http.RoundTripper),
			MaxIdleConns:          maxIdlePerHost * 2,
			MaxIdleConnsPerHost:   maxIdlePerHost,
			MaxConnsPerHost:       maxIdlePerHost * 2,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 25 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
			DisableKeepAlives:     false,
		},
	}
}

var (
	mapplsTileHTTPClient = newProviderHTTPClient(16, 45*time.Second)
	wmsTileHTTPClient    = newProviderHTTPClient(16, 45*time.Second)
	sgiWMTSHTTPClient    = newProviderHTTPClient(24, 45*time.Second)
)

// adaptiveProviderLimiter implements per-provider AIMD concurrency control based on
// observed response latency, HTTP 429/5xx rate limits, and transient errors.
type adaptiveProviderLimiter struct {
	name          string
	mu            sync.Mutex
	notifyCh      chan struct{}
	minLimit      int
	maxLimit      int
	limit         int
	active        int
	ewmaLatencyMs float64
	consecutiveOK int
	cooldownUntil time.Time
	totalReqs     int64
	rateLimits    int64
	errors        int64
}

func newAdaptiveProviderLimiter(name string, initLimit, minLimit, maxLimit int) *adaptiveProviderLimiter {
	if minLimit < 1 {
		minLimit = 1
	}
	if maxLimit < minLimit {
		maxLimit = minLimit
	}
	if initLimit < minLimit {
		initLimit = minLimit
	}
	if initLimit > maxLimit {
		initLimit = maxLimit
	}
	return &adaptiveProviderLimiter{
		name:     name,
		notifyCh: make(chan struct{}),
		minLimit: minLimit,
		maxLimit: maxLimit,
		limit:    initLimit,
	}
}

func (l *adaptiveProviderLimiter) broadcastLocked() {
	close(l.notifyCh)
	l.notifyCh = make(chan struct{})
}

func (l *adaptiveProviderLimiter) Acquire(ctx context.Context) error {
	for {
		l.mu.Lock()
		if l.active < l.limit {
			l.active++
			l.mu.Unlock()
			return nil
		}
		ch := l.notifyCh
		l.mu.Unlock()

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
		}
	}
}

func (l *adaptiveProviderLimiter) Release(latency time.Duration, statusCode int, err error, permanent bool) {
	latMs := float64(latency.Microseconds()) / 1000.0
	now := time.Now()

	l.mu.Lock()
	if l.active > 0 {
		l.active--
	}
	l.totalReqs++
	if latMs > 0 && !permanent {
		if l.ewmaLatencyMs == 0 {
			l.ewmaLatencyMs = latMs
		} else {
			l.ewmaLatencyMs = 0.8*l.ewmaLatencyMs + 0.2*latMs
		}
	}

	prevLimit := l.limit
	isRateLimit := statusCode == http.StatusTooManyRequests || statusCode == http.StatusServiceUnavailable
	isOverload := !permanent && ((err != nil) || statusCode == http.StatusBadGateway || statusCode == http.StatusGatewayTimeout || statusCode >= 500)

	if isRateLimit {
		l.rateLimits++
		l.consecutiveOK = 0
		l.cooldownUntil = now.Add(3 * time.Second)
		next := int(float64(l.limit) * 0.65)
		if next >= l.limit {
			next = l.limit - 1
		}
		if next < l.minLimit {
			next = l.minLimit
		}
		l.limit = next
	} else if isOverload {
		l.errors++
		l.consecutiveOK = 0
		l.cooldownUntil = now.Add(1500 * time.Millisecond)
		if l.limit > l.minLimit {
			l.limit--
		}
	} else if permanent {
		// Permanent configuration/auth/404/proxy errors are not provider throttling; do not slash concurrency cap.
		l.errors++
		l.consecutiveOK = 0
	} else {
		l.consecutiveOK++
		// Gently ramp up when provider is healthy and responsive
		if now.After(l.cooldownUntil) && l.limit < l.maxLimit {
			threshold := 6
			if l.ewmaLatencyMs > 1500 {
				threshold = 12
			}
			if l.consecutiveOK >= threshold && l.ewmaLatencyMs < 3500 {
				l.limit++
				l.consecutiveOK = 0
			}
		}
	}

	if l.active < l.limit || l.limit != prevLimit {
		l.broadcastLocked()
	}
	l.mu.Unlock()
}

type providerLimiterSnapshot struct {
	Limit        int     `json:"limit"`
	Active       int     `json:"active"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	TotalReqs    int64   `json:"total_requests"`
	RateLimits   int64   `json:"rate_limits"`
}

func (l *adaptiveProviderLimiter) Snapshot() providerLimiterSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	return providerLimiterSnapshot{
		Limit:        l.limit,
		Active:       l.active,
		AvgLatencyMs: mathRound1(l.ewmaLatencyMs),
		TotalReqs:    l.totalReqs,
		RateLimits:   l.rateLimits,
	}
}

func mathRound1(v float64) float64 {
	return float64(int64(v*10+0.5)) / 10.0
}
