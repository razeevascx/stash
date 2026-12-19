package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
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

type imageTransport func(*http.Request) (*http.Response, error)

func (f imageTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDeferredArtwork(t *testing.T) {
	original := outbound.Transport
	defer func() { outbound.Transport = original }()
	for _, kind := range []string{"single", "gallery", "playlist"} {
		t.Run(kind, func(t *testing.T) {
			calls := 0
			transport := new(http.Transport)
			transport.RegisterProtocol("http", imageTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				w := httptest.NewRecorder()
				w.Write([]byte("\x89PNG\r\n\x1a\n"))
				return w.Result(), nil
			}))
			outbound.Transport = transport
			p := Preview{art: &artwork{link: "http://8.8.8.8/private.jpg"}, expires: time.Now().Add(time.Minute)}
			if kind != "single" {
				p.Playlist = "group"
				p.Gallery = kind == "gallery"
			}
			w := httptest.NewRecorder()
			sendPreview(w, p.Playlist, p)
			if calls != 0 || strings.Contains(w.Body.String(), "private.jpg") {
				t.Fatal("artwork fetched or exposed during inspection")
			}
			must(t, json.Unmarshal(w.Body.Bytes(), &p))
			id := p.Playlist + p.Inspection
			defer delete(cache, id)
			if p.Thumb != "api/preview/"+id+"/cover" {
				t.Fatal(p.Thumb)
			}
			for range 2 {
				res := request("GET", "/"+p.Thumb, "")
				if res.Code != 200 || res.Header().Get("Content-Type") != "image/png" || res.Header().Get("Cache-Control") != "private, no-store" {
					t.Fatal("preview unavailable")
				}
			}
			if calls != 1 {
				t.Fatal("repeated cover fetch")
			}
			p.expires = time.Now().Add(-time.Second)
			cache[id] = p
			if request("GET", "/"+p.Thumb, "").Code != 404 {
				t.Fatal("expired cover returned")
			}
		})
	}
}

func TestCoverAfterPublication(t *testing.T) {
	setup(t)
	must(t, os.Mkdir("state", 0700))
	j := &Job{ID: "late", Status: "complete", File: "clip.mp4", Source: "test", Mode: "best"}
	must(t, os.WriteFile(filepath.Join(media, j.File), []byte("clip"), 0600))
	must(t, finishJob(j))
	a := &artwork{image: []byte("image")}
	a.attach(j)
	if files := library(); len(files) != 1 || files[0].Cover != j.ID {
		t.Fatal("late cover missing")
	}
	a.attach(&Job{ID: "removed", Status: "cancelled"})
	if _, err := os.Stat("state/cover-removed"); !os.IsNotExist(err) {
		t.Fatal("orphan cover")
	}
}

func TestArtworkLimits(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	a := &artwork{link: "http://8.8.8.8/example"}
	if a.load(ctx) != nil {
		t.Fatal("cancelled preview")
	}
	original := outbound.Transport
	defer func() { outbound.Transport = original }()
	outbound.Transport = new(http.Transport)
	calls := 0
	outbound.Transport.RegisterProtocol("http", imageTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		w := httptest.NewRecorder()
		w.Write([]byte("\x89PNG\r\n\x1a\n"))
		w.Write(bytes.Repeat([]byte{0}, 512000))
		return w.Result(), nil
	}))
	if a.load(t.Context()) != nil || calls != 1 {
		t.Fatal("oversized preview")
	}
	a.link = "http://127.0.0.1/"
	if a.load(t.Context()) != nil || calls != 1 {
		t.Fatal("private destination requested")
	}
}

// Compare the old eager cover step with serializing the deferred preview.
// A deterministic transport keeps extractor and public-network noise out.
func BenchmarkInspectionArtwork(b *testing.B) {
	for _, kind := range []string{"single", "playlist", "gallery"} {
		for _, condition := range []string{"fast", "slow", "missing"} {
			for _, eager := range []bool{true, false} {
				b.Run(fmt.Sprintf("%s/%s/eager=%t", kind, condition, eager), func(b *testing.B) {
					original := outbound.Transport
					defer func() { outbound.Transport = original }()
					outbound.Transport = new(http.Transport)
					var calls, downloaded int
					payload := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 128*1024-8)...)
					outbound.Transport.RegisterProtocol("http", imageTransport(func(r *http.Request) (*http.Response, error) {
						calls++
						if condition == "slow" {
							time.Sleep(100 * time.Millisecond)
						}
						w := httptest.NewRecorder()
						if condition == "missing" {
							w.WriteHeader(404)
						} else {
							w.Write(payload)
							downloaded += len(payload)
						}
						return w.Result(), nil
					}))
					p := Preview{Title: "clip"}
					if kind != "single" {
						p.Playlist = "group"
						p.Gallery = kind == "gallery"
					}
					cpu := func() float64 {
						var u syscall.Rusage
						must(b, syscall.Getrusage(syscall.RUSAGE_SELF, &u))
						return float64(u.Utime.Nano()+u.Stime.Nano()) / 1e6
					}
					before := cpu()
					for b.Loop() {
						p.art = &artwork{link: "http://8.8.8.8/art"}
						p.Thumb = "api/preview/id/cover"
						if eager {
							image := p.art.load(b.Context())
							p.Thumb = ""
							if image != nil {
								p.Thumb = "data:image/png;base64," + base64.StdEncoding.EncodeToString(image)
							}
						}
						must(b, json.NewEncoder(io.Discard).Encode(p))
					}
					b.ReportMetric((cpu()-before)/float64(b.N), "cpu-ms/op")
					b.ReportMetric(float64(calls)/float64(b.N), "requests/op")
					b.ReportMetric(float64(downloaded)/float64(b.N), "body-bytes/op")
				})
			}
		}
	}
}
