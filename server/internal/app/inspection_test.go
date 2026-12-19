package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"stash/internal/outbound"
)

func mockMP4(t *testing.T, handler func(*http.Request, http.ResponseWriter)) {
	t.Helper()
	original := outbound.Transport
	t.Cleanup(func() { outbound.Transport = original })
	outbound.Transport = new(http.Transport)
	outbound.Transport.RegisterProtocol("http", imageTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		handler(r, w)
		return w.Result(), nil
	}))
}

func sampleRange(w http.ResponseWriter, code int, corrupt bool) {
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("ETag", `"one"`)
	w.Header().Set("Content-Length", "512")
	if code == 206 {
		w.Header().Set("Content-Range", "bytes 0-511/12345")
	}
	w.WriteHeader(code)
	var b [512]byte
	if !corrupt {
		copy(b[:], "\x00\x00\x00\x14ftypisom\x00\x00\x00\x00mp42")
	}
	w.Write(b[:])
}

func TestProbeMP4(t *testing.T) {
	const link = "http://8.8.8.8/public/video.MP4"
	var calls int
	mockMP4(t, func(r *http.Request, w http.ResponseWriter) {
		calls++
		if r.Header.Get("Range") != "bytes=0-511" || r.Header.Get("Accept-Encoding") != "identity" {
			t.Error("unbounded probe")
		}
		switch r.URL.Path {
		case "/redirect.mp4":
			w.Header().Set("Location", link)
			w.WriteHeader(302)
		case "/bad.mp4":
			sampleRange(w, 206, true)
		case "/vary.mp4":
			w.Header().Set("Vary", "Cookie")
			sampleRange(w, 206, false)
		case "/wrong.mp4":
			w.Header().Set("Content-Range", "bytes 1-512/1000")
			sampleRange(w, 200, false)
		case "/cookie.mp4":
			w.Header().Set("Set-Cookie", "session=value")
			sampleRange(w, 200, false)
		default:
			sampleRange(w, 206, false)
		}
	})
	for _, s := range []string{link + "?sig=private", link + "#frag", "http://8.8.8.8/post"} {
		if _, ok := probeMP4(t.Context(), s); ok {
			t.Fatal("ineligible URL accepted")
		}
	}
	if calls != 0 {
		t.Fatal("unexpected HTTP probe")
	}
	p, ok := probeMP4(t.Context(), link)
	if !ok || p.Size != 12345 || p.Title != "video" || !p.Video || !p.direct {
		t.Fatal(p)
	}
	for _, name := range []string{"redirect", "bad", "vary", "wrong"} {
		if _, ok := probeMP4(t.Context(), "http://8.8.8.8/"+name+".mp4"); ok {
			t.Fatal(name)
		}
	}
	if p, ok := probeMP4(t.Context(), "http://8.8.8.8/cookie.mp4"); !ok || p.direct || p.Size != 512 {
		t.Fatal("unsafe checkpoint")
	}
}

func TestInspectionReuse(t *testing.T) {
	setup(t)
	t.Setenv("PATH", t.TempDir())
	const link = "http://8.8.8.8/reuse.mp4"
	const body = `{"URL":"` + link + `"}`
	var calls atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	mockMP4(t, func(r *http.Request, w http.ResponseWriter) {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		sampleRange(w, 206, false)
	})
	result := make(chan *httptest.ResponseRecorder, 3)
	get := func() { result <- request("POST", "/api/inspect", body) }
	go get()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("no probe")
	}
	go get()
	close(release)
	get()
	var id string
	for range 3 {
		w := <-result
		var p Preview
		must(t, json.Unmarshal(w.Body.Bytes(), &p))
		if p.Inspection == "" || id != "" && p.Inspection != id {
			t.Fatal("duplicate preview")
		}
		id = p.Inspection
	}
	if calls.Load() != 1 {
		t.Fatal("duplicate fetch")
	}
	for _, extra := range []string{`"Password":"example"`, `"Options":{"Cookies":true}`, `"Mode":"gallery"`} {
		if request("POST", "/api/inspect", strings.TrimSuffix(body, "}")+","+extra+"}").Code == 200 {
			t.Fatal("shared authenticated or gallery result")
		}
	}
	if calls.Load() != 1 {
		t.Fatal("authenticated request probed")
	}
	cacheMu.Lock()
	p := cache[id]
	p.reuseUntil = time.Now().Add(-time.Second)
	cache[id] = p
	cacheMu.Unlock()
	get()
	if (<-result).Code != 200 || calls.Load() != 2 {
		t.Fatal("expired preview was reused")
	}
	cacheMu.Lock()
	for k, p := range cache {
		if p.parent == link {
			delete(cache, k)
		}
	}
	cacheMu.Unlock()
}

func TestRepeatedSiteAndCaptionInspection(t *testing.T) {
	setup(t)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	const link = "http://8.8.8.8/lesson"
	must(t, os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(`#!/bin/sh
echo call >> count
echo '{"title":"Lesson","subtitles":{"en":[{"name":"English"}]},"automatic_captions":{"en":[{"name":"English"}]}}'
`), 0700))
	var p Preview
	for range 2 {
		w := request("POST", "/api/inspect", `{"URL":"`+link+`"}`)
		must(t, json.Unmarshal(w.Body.Bytes(), &p))
	}
	defer delete(cache, p.Inspection)
	b, err := os.ReadFile("count")
	must(t, err)
	if string(b) != "call\n" {
		t.Fatal("repeated CLI invocation")
	}
	body := `{"URL":"` + link + `","Inspection":"` + p.Inspection + `","Mode":"srt:en","Options":{"CaptionSource":"prefer-auto"}}`
	if request("POST", "/api/add", body).Code != 200 || jobs[0].Options.CaptionSource != "auto" {
		t.Fatal("caption selection needs another probe")
	}
}

func TestInspectionQueueCancellation(t *testing.T) {
	if cap(inspection) != 2 {
		t.Fatal("expected two inspection slots")
	}
	inspection <- true
	inspection <- true
	defer func() { <-inspection; <-inspection }()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if _, msg := inspectSource(ctx, "http://8.8.8.8/queued.mp4", "", false, false, false); msg == "" || ctx.Err() == nil || len(admission) != 0 {
		t.Fatal("blocked inspection did not cancel cleanly")
	}
}

func TestInvalidMP4FallsBackToCLI(t *testing.T) {
	setup(t)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	must(t, os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(`#!/bin/sh
echo '{"title":"From CLI","duration":15}'
`), 0700))
	mockMP4(t, func(r *http.Request, w http.ResponseWriter) { sampleRange(w, 206, true) })
	p, msg := inspectSource(t.Context(), "http://8.8.8.8/fallback.mp4", "", false, false, true)
	if msg != "" || p.Title != "From CLI" || p.direct || !p.genericUntil.IsZero() {
		t.Fatalf("fallback failed: %+v %s", p, msg)
	}
}
