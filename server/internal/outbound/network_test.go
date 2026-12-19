package outbound

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestNetwork(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "169.254.169.254", "100.64.1.1", "192.168.1.1", "172.16.1.1", "::1", "::ffff:127.0.0.1", "0.0.0.0"} {
		if public(netip.MustParseAddr(ip).Unmap()) {
			t.Fatal(ip)
		}
	}
	if !public(netip.MustParseAddr("8.8.8.8")) {
		t.Fatal("public address rejected")
	}
	for _, s := range []string{"file:///tmp/test", "http://user@example.com", "http://localhost:8080", "https://127.0.0.1"} {
		if ValidURL(t.Context(), s) {
			t.Fatal("bad URL admitted")
		}
	}
	for _, method := range []string{http.MethodGet, http.MethodConnect} {
		r := httptest.NewRequest(method, "http://127.0.0.1:80/", nil)
		r.Host = "127.0.0.1:80"
		w := httptest.NewRecorder()
		proxy(w, r)
		if w.Code < 400 {
			t.Fatal("internal connection allowed")
		}
	}
}

func TestBatchChecks(t *testing.T) {
	hosts := CheckedHosts{}
	if hosts.Check(t.Context(), "https://8.8.8.8/a") != nil || hosts.Check(t.Context(), "https://8.8.8.8/b") != nil || len(hosts) != 1 {
		t.Fatal("expected one checked host")
	}
	if hosts.Check(t.Context(), "https://8.8.8.8:9000/c") == nil || hosts.Check(t.Context(), "https://127.0.0.1/c") == nil || len(hosts) != 1 {
		t.Fatal("invalid URL accepted")
	}
}

func TestProxyRequestIsolation(t *testing.T) {
	// Send both requests over a reusable connection to a synthetic origin.
	seen := make(chan bool, 2)
	stopped := make(chan struct{})
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wait" {
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			close(stopped)
			return
		}
		seen <- r.Header.Get("Authorization") != "" && r.Header.Get("Cookie") != ""
		w.Write([]byte("ok"))
	}))
	defer origin.Close()
	original := Transport
	Transport = &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, origin.Listener.Addr().String())
	}}
	defer func() { Transport.CloseIdleConnections(); Transport = original }()
	for _, authenticated := range []bool{true, false} {
		r := httptest.NewRequest("GET", "http://fixture.invalid/", nil)
		if authenticated {
			r.Header.Set("Authorization", "fixture")
			r.Header.Set("Cookie", "fixture=one")
		}
		w := httptest.NewRecorder()
		proxy(w, r)
		if w.Code != 200 || <-seen != authenticated {
			t.Fatal("request state shared")
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, "GET", "http://fixture.invalid/wait", nil)
	proxy(httptest.NewRecorder(), r)
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("upstream did not stop")
	}
}
