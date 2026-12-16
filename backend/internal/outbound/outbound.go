package outbound

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"
)

// CheckShape accepts http(s) URLs whose host is a name or a loopback address.
// Literal private, link-local, and metadata addresses are rejected here.
// Hostnames are resolved later, when the connection is dialed.
func CheckShape(raw string) error {
	u, err := parse(raw)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		return classify(ip)
	}
	return nil
}

// Client dials only after the target resolves to allowed addresses, and it
// does not follow redirects.
func Client(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := allowedIPs(ctx, host)
			if err != nil {
				return nil, err
			}
			var last error
			for _, ip := range ips {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
				last = err
			}
			if last == nil {
				last = fmt.Errorf("outbound: no address for %s", host)
			}
			return nil, last
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func parse(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("outbound: url must be http(s) with a host and no user info")
	}
	return u, nil
}

func allowedIPs(ctx context.Context, host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		if err := classify(ip); err != nil {
			return nil, err
		}
		return []net.IP{ip}, nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("outbound: %s did not resolve", host)
	}
	out := make([]net.IP, 0, len(addrs))
	for _, addr := range addrs {
		if err := classify(addr.IP); err != nil {
			return nil, fmt.Errorf("outbound: %s: %w", host, err)
		}
		out = append(out, addr.IP)
	}
	return out, nil
}

func classify(ip net.IP) error {
	if ip.IsLoopback() {
		return nil
	}
	switch {
	case ip.IsPrivate(), ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast(), ip.IsMulticast(), ip.IsUnspecified(), ip.IsInterfaceLocalMulticast():
		return fmt.Errorf("outbound: %s is not a public address", ip)
	}
	return nil
}
