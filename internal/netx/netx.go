// Package netx has the HTTP client every request goes through.
package netx

import (
	"context"
	"net"
	"net/http"
	"time"
)

var dialer = &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}

// dial connects, retrying over IPv4: some networks resolve IPv6 addresses
// they can't reach, and Go would give up there.
func dial(ctx context.Context, network, addr string) (net.Conn, error) {
	conn, err := dialer.DialContext(ctx, network, addr)
	if err != nil && network == "tcp" {
		if c4, err4 := dialer.DialContext(ctx, "tcp4", addr); err4 == nil {
			return c4, nil
		}
	}
	return conn, err
}

// Client is the shared HTTP client.
var Client = &http.Client{Transport: &http.Transport{
	Proxy:               http.ProxyFromEnvironment,
	DialContext:         dial,
	ForceAttemptHTTP2:   true,
	MaxIdleConnsPerHost: 4,
	IdleConnTimeout:     90 * time.Second,
	TLSHandshakeTimeout: 10 * time.Second,
}}
