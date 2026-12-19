package outbound

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

const ProxyAddr = "127.0.0.1:18493"
const Denied = "Use a public HTTP or HTTPS media link."

var ErrBlocked = errors.New(Denied)

var reservedNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("168.63.129.16/32"),
}

func public(ip netip.Addr) bool {
	if !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, prefix := range reservedNetworks {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}
func Resolve(ctx context.Context, host string) (string, error) {
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if e != nil || len(ips) == 0 {
		return "", ErrBlocked
	}
	for _, ip := range ips {
		if !public(ip.Unmap()) {
			return "", ErrBlocked
		}
	}
	return ips[0].Unmap().String(), nil
}
func MediaURL(s string) (*url.URL, bool) {
	u, e := url.Parse(s)
	if e != nil || u.User != nil || u.Hostname() == "" || strings.ContainsAny(s, "\r\n\\") || !(u.Scheme == "http" && (u.Port() == "" || u.Port() == "80") || u.Scheme == "https" && (u.Port() == "" || u.Port() == "443")) {
		return nil, false
	}
	return u, true
}

// CheckedHosts reuses successful DNS checks within one batch only.
// The proxy still resolves and validates every new connection.
type CheckedHosts map[string]bool

func (hosts CheckedHosts) Check(ctx context.Context, s string) error {
	u, ok := MediaURL(s)
	if !ok {
		return ErrBlocked
	}
	host := strings.ToLower(u.Hostname())
	if hosts[host] {
		return nil
	}
	_, err := Resolve(ctx, host)
	if err == nil && hosts != nil {
		hosts[host] = true
	}
	return err
}

func ValidURL(ctx context.Context, s string) bool {
	return CheckedHosts(nil).Check(ctx, s) == nil
}
func dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, e := net.SplitHostPort(address)
	if e != nil || port != "80" && port != "443" {
		return nil, ErrBlocked
	}
	ip, e := Resolve(ctx, host)
	if e != nil {
		return nil, e
	}
	return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp4", net.JoinHostPort(ip, port))
}

var Transport = &http.Transport{DialContext: dial, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 30 * time.Second}

func proxy(w http.ResponseWriter, r *http.Request) {
	if r.Method == "CONNECT" {
		upstream, e := dial(r.Context(), "tcp", r.Host)
		if e != nil {
			w.WriteHeader(403)
			return
		}
		defer upstream.Close()
		client, b, e := w.(http.Hijacker).Hijack()
		if e != nil {
			return
		}
		defer client.Close()
		client.Write([]byte("HTTP/1.1 200 OK\r\n\r\n"))
		go func() { io.Copy(upstream, b.Reader); upstream.Close() }()
		io.Copy(client, upstream)
		return
	}
	if r.URL.Scheme != "http" || r.URL.User != nil {
		w.WriteHeader(403)
		return
	}
	r.RequestURI = ""
	r.Header.Del("Proxy-Authorization")
	r.Header.Del("Proxy-Connection")
	res, e := Transport.RoundTrip(r)
	if e != nil {
		w.WriteHeader(502)
		return
	}
	defer res.Body.Close()
	for k, v := range res.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(res.StatusCode)
	io.Copy(w, res.Body)
}
func StartProxy() {
	network, address := "tcp4", ProxyAddr
	if os.Getenv("STASH_UNIX_PROXY") == "1" {
		network, address = "unix", "/tmp/stash.sock"
		os.Remove(address)
	}
	l, e := net.Listen(network, address)
	if e != nil {
		log.Fatal("Proxy port unavailable")
	}
	go func() { log.Fatal(http.Serve(l, http.HandlerFunc(proxy))) }()
}
