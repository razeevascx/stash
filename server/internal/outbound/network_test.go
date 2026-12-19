package outbound

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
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
