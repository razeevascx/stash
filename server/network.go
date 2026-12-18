package main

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

const proxyAddr = "127.0.0.1:18493"
const denied = "Use a public HTTP or HTTPS media link."

var blocked = errors.New(denied)

func public(ip netip.Addr) bool {
	if !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, s := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "168.63.129.16/32"} {
		if netip.MustParsePrefix(s).Contains(ip) {
			return false
		}
	}
	return true
}
func resolve(ctx context.Context, host string) (string, error) {
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if e != nil || len(ips) == 0 {
		return "", blocked
	}
	for _, ip := range ips {
		if !public(ip.Unmap()) {
			return "", blocked
		}
	}
	return ips[0].Unmap().String(), nil
}
func mediaURL(s string) (*url.URL, bool) {
	u, e := url.Parse(s)
	if e != nil || u.User != nil || u.Hostname() == "" || strings.ContainsAny(s, "\r\n\\") || !(u.Scheme == "http" && (u.Port() == "" || u.Port() == "80") || u.Scheme == "https" && (u.Port() == "" || u.Port() == "443")) {
		return nil, false
	}
	return u, true
}
func validURL(ctx context.Context, s string) bool {
	u, ok := mediaURL(s)
	if !ok {
		return false
	}
	_, e := resolve(ctx, u.Hostname())
	return e == nil
}
func dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, e := net.SplitHostPort(address)
	if e != nil || port != "80" && port != "443" {
		return nil, blocked
	}
	ip, e := resolve(ctx, host)
	if e != nil {
		return nil, e
	}
	return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp4", net.JoinHostPort(ip, port))
}

var transport = &http.Transport{DialContext: dial, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 30 * time.Second}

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
	res, e := transport.RoundTrip(r)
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
func startProxy() {
	network, address := "tcp4", proxyAddr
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
