package outbound

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// This opt-in test only contacts fixed public fixtures. Never accept user
// links or credentials in a profile. Both paths retain destination checks.
func TestPublicTransportProfile(t *testing.T) {
	if os.Getenv("STASH_NETWORK_BENCH") != "1" {
		t.Skip("public network benchmark")
	}
	cpu := func() float64 {
		var u syscall.Rusage
		if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
			t.Fatal(err)
		}
		return float64(u.Utime.Nano()+u.Stime.Nano()) / 1e9
	}
	for _, scheme := range []string{"https", "http"} {
		for _, proxied := range []bool{false, true} {
			t.Run(scheme+map[bool]string{true: "-proxy", false: "-direct"}[proxied], func(t *testing.T) {
				var dns, tunnels, handshakes, reused, dials atomic.Int64
				trace := &httptrace.ClientTrace{
					DNSStart: func(httptrace.DNSStartInfo) { dns.Add(1) },
					TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
						if err == nil {
							handshakes.Add(1)
						}
					},
					GotConn: func(c httptrace.GotConnInfo) {
						if c.Reused {
							reused.Add(1)
						}
					},
				}
				tr := Transport.Clone()
				defer tr.CloseIdleConnections()
				if proxied {
					Transport.CloseIdleConnections()
					defer Transport.CloseIdleConnections()
					srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						if r.Method == "CONNECT" {
							tunnels.Add(1)
						}
						proxy(w, r.WithContext(httptrace.WithClientTrace(r.Context(), trace)))
					}))
					defer srv.Close()
					u, _ := url.Parse(srv.URL)
					tr.Proxy = http.ProxyURL(u)
					tr.DialContext = nil
				}
				client := http.Client{Transport: tr, Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
				for i, name := range []string{"media.w3.org/2010/05/sintel/trailer.mp4", "media.w3.org/2010/05/sintel/trailer.mp4", "www.w3.org/assets/logos/w3c-2025-transitional/w3c-72x48.png", "www.w3.org/assets/logos/w3c-2025-transitional/w3c-72x48.png"} {
					start := time.Now()
					before := cpu()
					var first atomic.Int64
					local := *trace
					local.GotFirstResponseByte = func() { first.Store(time.Since(start).Microseconds()) }
					local.ConnectDone = func(_, _ string, err error) {
						if err == nil {
							dials.Add(1)
						}
					}
					ctx := httptrace.WithClientTrace(context.Background(), &local)
					req, err := http.NewRequestWithContext(ctx, "GET", scheme+"://"+name, nil)
					if err != nil {
						t.Fatal(err)
					}
					res, err := client.Do(req)
					if err != nil {
						t.Errorf("fixture %d transport failed", i)
						continue
					}
					n, err := io.Copy(io.Discard, res.Body)
					res.Body.Close()
					if err != nil {
						t.Fatal("short response")
					}
					elapsed := time.Since(start).Seconds()
					t.Logf("fixture=%d status=%d bytes=%d ttfb_us=%d elapsed_s=%.4f cpu_s=%.4f MBps=%.2f dns=%d client_dials=%d tunnels=%d tls=%d reuse=%d", i, res.StatusCode, n, first.Load(), elapsed, cpu()-before, float64(n)/1e6/elapsed, dns.Swap(0), dials.Swap(0), tunnels.Swap(0), handshakes.Swap(0), reused.Swap(0))
				}
			})
		}
	}
}
