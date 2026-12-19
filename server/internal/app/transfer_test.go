package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"stash/internal/outbound"
)

// Benchmark-only prototype. Accept only a preselected public MP4 or PNG,
// with a known size, no request credentials and no postprocessing.
type directFixture struct {
	link, mime, validator string
	size, rate            int64
	expires               time.Time
}

var unsupportedFixture = errors.New("requires original downloader")

func (f *directFixture) transfer(ctx context.Context, j *Job) error {
	if j.password != "" || strings.ContainsAny(f.link, "?#") || j.Protected || j.Options != (DownloadOptions{}) || time.Now().After(f.expires) || f.size <= 0 ||
		!(j.Mode == "best" && f.mime == "video/mp4" || j.Mode == "gallery" && f.mime == "image/png") ||
		!outbound.ValidURL(ctx, f.link) {
		return unsupportedFixture
	}
	if free()-reserve < f.size {
		return errors.New(low)
	}
	path := filepath.Join(stage, j.ID, "item"+filepath.Ext(j.File))
	req, err := http.NewRequestWithContext(ctx, "GET", f.link, nil)
	if err != nil {
		return err
	}
	var offset int64
	if info, err := os.Stat(path); err == nil {
		offset = info.Size()
		if offset > 0 {
			if f.validator == "" || offset >= f.size {
				return errors.New("unsafe restart")
			}
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
			req.Header.Set("If-Range", f.validator)
		}
	}
	client := http.Client{Transport: outbound.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if offset != 0 {
		if res.StatusCode != 206 || res.Header.Get("ETag") != f.validator || res.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", offset, f.size-1, f.size) {
			return errors.New("resource changed")
		}
	} else if res.StatusCode != 200 {
		return unsupportedFixture
	}
	if res.ContentLength != f.size-offset || res.Header.Get("Content-Type") != f.mime {
		if offset > 0 {
			return errors.New("inconsistent resume response")
		}
		return unsupportedFixture
	}
	if tag := res.Header.Get("ETag"); strings.HasPrefix(tag, "\"") && strings.HasSuffix(tag, "\"") {
		f.validator = tag
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	start := time.Now()
	buf := make([]byte, 64<<10)
	done := offset
	for done < f.size {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := io.ReadFull(res.Body, buf[:min(int64(len(buf)), f.size-done)])
		if err != nil {
			return err
		}
		if done == 0 && http.DetectContentType(buf[:n]) != f.mime {
			return unsupportedFixture
		}
		if _, err = file.Write(buf[:n]); err != nil {
			return err
		}
		done += int64(n)
		j.Done, j.Size = float64(done), float64(f.size)
		if f.rate > 0 {
			wait := time.Duration(float64(done-offset)/float64(f.rate)*float64(time.Second)) - time.Since(start)
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return publish(j, path)
}

func TestDirectFixture(t *testing.T) {
	setup(t)
	original := outbound.Transport
	defer func() { outbound.Transport = original }()
	payload := "\x89PNG\r\n\x1a\n" + strings.Repeat("a", 100000)
	j := &Job{ID: "fixture", Mode: "gallery", File: "output.png"}
	must(t, os.Mkdir(filepath.Join(stage, j.ID), 0700))
	f := directFixture{link: "http://8.8.8.8/file", mime: "image/png", size: int64(len(payload)), expires: time.Now().Add(time.Minute)}
	var changed, invalid bool
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	outbound.Transport = new(http.Transport)
	outbound.Transport.RegisterProtocol("http", imageTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		w.Header().Set("Content-Type", f.mime)
		w.Header().Set("ETag", `"version1"`)
		if invalid {
			w.Write([]byte(strings.Repeat("x", len(payload))))
		} else if r.Header.Get("Range") == "" {
			w.Write([]byte(payload))
		} else {
			if r.Header.Get("If-Range") != `"version1"` || r.Header.Get("Range") != "bytes=65536-" {
				t.Fatal("invalid range")
			}
			if changed {
				w.Header().Set("ETag", `"version2"`)
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 65536-%d/%d", len(payload)-1, len(payload)))
			w.WriteHeader(206)
			w.Write([]byte(payload[65536:]))
		}
		res := w.Result()
		res.ContentLength = int64(w.Body.Len())
		return res, nil
	}))
	invalid = true
	if !errors.Is(f.transfer(ctx, j), unsupportedFixture) {
		t.Fatal("invalid image")
	}
	invalid = false
	f.rate = 1
	time.AfterFunc(100*time.Millisecond, cancel)
	if !errors.Is(f.transfer(ctx, j), context.Canceled) || j.Done != 65536 {
		t.Fatal("missing checkpoint")
	}
	f.rate = 0
	changed = true
	if f.transfer(t.Context(), j) == nil {
		t.Fatal("accepted changed resource")
	}
	changed = false
	must(t, f.transfer(t.Context(), j))
	got, err := os.ReadFile(filepath.Join(media, j.File))
	must(t, err)
	if string(got) != payload {
		t.Fatal("resume corrupted file")
	}
}

func TestPublicDirectFixtures(t *testing.T) {
	if os.Getenv("STASH_NETWORK_BENCH") != "1" {
		t.Skip("public network benchmark")
	}
	setup(t)
	if os.Getenv("STASH_UNIX_PROXY") == "1" {
		t.Fatal("run standalone on host only")
	}
	outbound.StartProxy()
	if os.Getenv("BENCH_ARCHIVE") == "1" {
		const page = "https://archive.org/details/BigBuckBunny_328"
		start := time.Now()
		var u, v syscall.Rusage
		must(t, syscall.Getrusage(syscall.RUSAGE_CHILDREN, &u))
		preview, msg := inspectSource(t.Context(), page, "", false, false, false)
		must(t, syscall.Getrusage(syscall.RUSAGE_CHILDREN, &v))
		if msg != "" || preview.direct {
			t.Fatal("expected ordinary site inspection", msg)
		}
		t.Logf("site inspection wall=%.3f child_cpu=%.3f", time.Since(start).Seconds(), float64(v.Utime.Nano()+v.Stime.Nano()-u.Utime.Nano()-u.Stime.Nano())/1e9)
		return
	}
	measure := func(name string, run func()) {
		var before, after [2]syscall.Rusage
		read := func(target *[2]syscall.Rusage) {
			must(t, syscall.Getrusage(syscall.RUSAGE_SELF, &target[0]))
			must(t, syscall.Getrusage(syscall.RUSAGE_CHILDREN, &target[1]))
		}
		cpu := func(u syscall.Rusage) float64 { return float64(u.Utime.Nano()+u.Stime.Nano()) / 1e9 }
		read(&before)
		start := time.Now()
		run()
		elapsed := time.Since(start)
		read(&after)
		t.Logf("%s wall=%.3f self_cpu=%.3f child_cpu=%.3f self_maxrss=%d child_maxrss=%d", name, elapsed.Seconds(), cpu(after[0])-cpu(before[0]), cpu(after[1])-cpu(before[1]), after[0].Maxrss, after[1].Maxrss)
	}
	for _, v := range []struct {
		mode, name, link, mime, hash string
		size                         int64
	}{
		{"best", "clip.mp4", "https://media.w3.org/2010/05/sintel/trailer.mp4", "video/mp4", "b670602fa00934ca27c4351bb0efe7ea7a07fae57284e44226025eeed7c51254", 4372373},
		{"gallery", "image.png", "https://www.w3.org/assets/logos/w3c-2025-transitional/w3c-72x48.png", "image/png", "590608bf256237f22d84bbab2a0a1afc0d4f20db6350bbac2c6841f1f3e13b01", 1848},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		engines := []string{"go", "native", "aria2c", "generic"}
		if v.mode == "gallery" {
			engines = []string{"go", "gallery-dl"}
		}
		measure(v.mode+" inspection", func() {
			p, msg := inspectSource(ctx, v.link, "", false, v.mode == "gallery", false)
			if msg != "" || !p.valid(v.mode) {
				t.Fatalf("inspection failed: %s", msg)
			}
			if v.mode == "best" {
				t.Logf("direct reuse eligible=%t", p.direct)
			}
		})
		for _, engine := range engines {
			j := &Job{ID: v.mode + engine, File: engine + v.name, Mode: v.mode, Source: v.link}
			dir := filepath.Join(stage, j.ID)
			must(t, os.Mkdir(dir, 0700))
			measure(v.mode+" "+engine, func() {
				if engine == "go" {
					f := directFixture{link: v.link, mime: v.mime, size: v.size, expires: time.Now().Add(time.Minute)}
					must(t, f.transfer(ctx, j))
					return
				}
				if engine == "gallery-dl" {
					name, msg := downloadGallery(ctx, j, dir)
					if msg != "" {
						t.Fatal(msg)
					}
					must(t, publish(j, filepath.Join(dir, name)))
					return
				}
				args := []string{"--verbose", "--no-mtime", "-f", "best", "-o", "item.mp4"}
				if engine == "generic" {
					args = append(args, "--ies", "generic")
				}
				if engine == "aria2c" {
					args = append(args, "--downloader", "http:aria2c", "--downloader-args", "aria2c:--no-conf=true --no-netrc=true --follow-metalink=false --follow-torrent=false")
				}
				cmd := tool(ctx, append(args, "--", v.link)...)
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				must(t, err)
				if bytes.Contains(out, []byte("Invoking aria2c downloader")) != (engine == "aria2c") {
					t.Fatal("engine mismatch")
				}
				must(t, publish(j, filepath.Join(dir, "item.mp4")))
			})
			b, err := os.ReadFile(filepath.Join(media, j.File))
			must(t, err)
			if fmt.Sprintf("%x", sha256.Sum256(b)) != v.hash {
				t.Fatal("hash mismatch")
			}
		}
	}
}

func TestDirectFixtureFallback(t *testing.T) {
	original := outbound.Transport
	defer func() { outbound.Transport = original }()
	outbound.Transport = new(http.Transport)
	outbound.Transport.RegisterProtocol("http", imageTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatal("unsupported option reached transfer")
		return nil, nil
	}))
	f := directFixture{link: "http://8.8.8.8/test.mp4", mime: "video/mp4", size: 1000, expires: time.Now().Add(time.Minute)}
	for _, j := range []Job{
		{Mode: "audio"}, {Mode: "720"}, {Mode: "best", Protected: true}, {Mode: "best", Options: DownloadOptions{Cookies: true}},
		{Mode: "best", Options: DownloadOptions{Metadata: true}}, {Mode: "gallery"},
	} {
		if !errors.Is(f.transfer(t.Context(), &j), unsupportedFixture) {
			t.Fatal("expected original downloader")
		}
	}
	j := &Job{Mode: "best"}
	f.expires = time.Now().Add(-time.Second)
	if !errors.Is(f.transfer(t.Context(), j), unsupportedFixture) {
		t.Fatal("expired URL")
	}
	f.expires = time.Now().Add(time.Minute)
	f.link += "?fixture=expired"
	if !errors.Is(f.transfer(t.Context(), j), unsupportedFixture) {
		t.Fatal("query string accepted")
	}
}

// TestLoopbackTransfer is invoked by media.py in a new empty directory.
// Only this test substitutes a loopback fixture for the fixed test address.
func TestLoopbackTransfer(t *testing.T) {
	port := setting("STASH_FIXTURE_PORT", 0)
	if port == 0 {
		t.Skip("requires the controlled media benchmark")
	}
	size := int64(setting("STASH_FIXTURE_BYTES", 0))
	if port < 1024 || port > 65535 || size <= 0 || size > 5_000_000_000 {
		t.Fatal("invalid fixture")
	}
	must(t, os.Mkdir(media, 0700))
	must(t, os.MkdirAll(filepath.Join(stage, "test"), 0700))
	original := outbound.Transport
	defer func() { outbound.Transport.CloseIdleConnections(); outbound.Transport = original }()
	outbound.Transport = &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	}}
	f := directFixture{link: "http://8.8.8.8/source.mp4", mime: "video/mp4", size: size, expires: time.Now().Add(time.Minute)}
	ctx, cancel := context.WithTimeout(t.Context(), 210*time.Second)
	defer cancel()
	must(t, f.transfer(ctx, &Job{ID: "test", Mode: "best", File: "0.mp4"}))
}
