package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"stash/internal/outbound"
)

func TestDirectSelection(t *testing.T) {
	var info sourceInfo
	const source = "https://example.org/clip"
	must(t, json.Unmarshal([]byte(`{"extractor":"generic","direct":true,"ext":"mp4","url":"https://example.org/clip","webpage_url":"https://example.org/clip","original_url":"https://example.org/clip","formats":[{"url":"https://example.org/clip","protocol":"https","ext":"mp4"}]}`), &info))
	if !info.directMP4(source) {
		t.Fatal("confirmed direct link missed")
	}
	for _, change := range []func(*sourceInfo){
		func(i *sourceInfo) { i.Type = "playlist" },
		func(i *sourceInfo) { i.Extractor = "site" },
		func(i *sourceInfo) { i.URL += "/redirect" },
		func(i *sourceInfo) { i.Original += "?expired" },
		func(i *sourceInfo) { i.Direct = false },
		func(i *sourceInfo) { i.Headers = map[string]json.RawMessage{"Authorization": nil} },
		func(i *sourceInfo) { i.Cookies = "test" },
		func(i *sourceInfo) {
			i.URL = source + "?signed=expired"
			i.Webpage = i.URL
			i.Original = i.URL
			i.Formats[0].URL = i.URL
		},
		func(i *sourceInfo) { i.Formats = nil },
		func(i *sourceInfo) { i.Formats[0].Cookies = "test" },
	} {
		copy := info
		copy.Formats = slices.Clone(info.Formats)
		change(&copy)
		if copy.directMP4(copy.Original) {
			t.Fatal("unconfirmed media optimized")
		}
	}
	now := time.Now()
	j := Job{Mode: "best", DirectMP4: true, genericUntil: now.Add(time.Minute)}
	if !j.genericOnly(now) || j.genericOnly(j.genericUntil) {
		t.Fatal("freshness")
	}
	j.Options.Cookies = true
	if j.genericOnly(now) {
		t.Fatal("cookie change")
	}
	j.Options.Cookies = false
	j.Mode = "audio"
	if j.genericOnly(now) {
		t.Fatal("format change")
	}
	data, err := json.Marshal(j)
	must(t, err)
	var restored Job
	must(t, json.Unmarshal(data, &restored))
	if !restored.DirectMP4 || !restored.genericUntil.IsZero() {
		t.Fatal("restart must refresh extraction and retain checkpoint checks")
	}
}

func TestResumeVersion(t *testing.T) {
	original := outbound.Transport
	defer func() { outbound.Transport = original }()
	outbound.Transport = new(http.Transport)
	tag := `"initial"`
	outbound.Transport.RegisterProtocol("http", imageTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		w.Header().Set("ETag", tag)
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", "12345")
		return w.Result(), nil
	}))
	dir := t.TempDir()
	const source = "http://8.8.8.8/fixture"
	check := func() { _, err := checkCheckpoint(t.Context(), dir, source); must(t, err) }
	check()
	for _, name := range []string{"item.mp4.part", "item.mp4.part.aria2", "item.mp4.ytdl"} {
		path := filepath.Join(dir, name)
		must(t, os.WriteFile(path, []byte("stale"), 0600))
		check()
		if _, err := os.Stat(path); err != nil {
			t.Fatal("unchanged checkpoint lost")
		}
		tag = `"new"`
		check()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("changed checkpoint retained")
		}
		tag = `"initial"`
		check()
	}
	for _, weak := range []string{"", `W/"weak"`} {
		tag = weak
		path := filepath.Join(dir, "item.mp4.part")
		must(t, os.WriteFile(path, nil, 0600))
		check()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("unverifiable checkpoint retained")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := checkCheckpoint(ctx, dir, source); err == nil {
		t.Fatal("cancelled verification succeeded")
	}
}

func TestAnonymousTransfer(t *testing.T) {
	original := outbound.Transport
	defer func() { outbound.Transport = original }()
	outbound.Transport = new(http.Transport)
	const clip = "\x00\x00\x00\x14ftypisom\x00\x00\x00\x00mp42"
	var scenario string
	var calls int
	var cancel context.CancelFunc
	outbound.Transport.RegisterProtocol("http", imageTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.Header.Get("Accept-Encoding") != "identity" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected request")
		}
		w := httptest.NewRecorder()
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", "20")
		data := clip
		switch scenario {
		case "cookie":
			w.Header().Add("Set-Cookie", "session=test")
		case "vary":
			w.Header().Set("Vary", "Accept-Encoding")
		case "private":
			w.Header().Set("Vary", "Cookie")
		case "redirect":
			w.Header().Set("Location", "http://127.0.0.1/")
			w.WriteHeader(302)
		case "changed":
			w.Header().Set("ETag", `W/"v1"`)
		case "short-body":
			w.Header().Set("Content-Length", "1024")
			data += string(make([]byte, 512))
		case "truncated":
			data = clip[:16]
		case "invalid":
			data = "01234567890123456789"
		case "cancel":
			cancel()
		}
		w.Write([]byte(data))
		return w.Result(), nil
	}))
	j := Job{Mode: "best", Source: "http://8.8.8.8/test.mp4", genericUntil: time.Now().Add(time.Minute), Options: DownloadOptions{Downloader: "native"}}
	if j.directInput(directVersion{key: "abc"}, time.Now()) != nil {
		t.Fatal("anonymous selection reused in yt-dlp")
	}
	for _, change := range []func(*Job){
		func(j *Job) { j.Options.Downloader = "aria2c" }, func(j *Job) { j.Options.Downloader = "" }, func(j *Job) { j.Options.Rate = "2M" },
		func(j *Job) { j.Options.Cookies = true }, func(j *Job) { j.password = "test" }, func(j *Job) { j.Mode = "audio" },
		func(j *Job) { j.Source = "http://127.0.0.1/private" }, func(j *Job) { j.genericUntil = time.Time{} },
	} {
		x := j
		change(&x)
		if ok, err := x.transferNative(t.Context(), t.TempDir()); ok || err != nil || calls != 0 {
			t.Fatal("ineligible job transferred")
		}
	}
	for _, scenario = range []string{"anonymous", "stable", "cookie", "vary", "redirect", "private", "changed", "short-body", "truncated", "invalid", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			cancel = stop
			j.DirectMP4 = scenario != "anonymous"
			calls = 0
			ok, err := j.transferNative(ctx, dir)
			want := scenario == "stable" || scenario == "anonymous" || scenario == "cookie" || scenario == "vary"
			failed := scenario == "cancel" || scenario == "short-body"
			if ok != want || calls != 1 || (err != nil) != failed {
				t.Fatalf("ok=%t requests=%d err=%v", ok, calls, err)
			}
			b, err := os.ReadFile(filepath.Join(dir, "item.mp4"))
			if want {
				if err != nil || string(b) != clip || j.Done != 20 {
					t.Fatal("wrong output")
				}
				_, err = os.Stat(filepath.Join(dir, ".version"))
				if (err == nil) != (scenario == "stable") {
					t.Fatal("unsafe checkpoint")
				}
			} else if !os.IsNotExist(err) {
				t.Fatal("unexpected output")
			}
		})
	}
}

func TestISOAVCHeader(t *testing.T) {
	const fixture = "\x00\x00\x00\x18ftypisom\x00\x00\x00\x01isomavc1"
	if !mp4Header([]byte(fixture)) {
		t.Fatal("missing ISO AVC video")
	}
	for _, bad := range []string{fixture[:23], fixture[:20] + "avif", "\x00\x00\x00\x14" + fixture[4:], "\x00\x00\x00\x17" + fixture[4:]} {
		if mp4Header([]byte(bad)) {
			t.Fatal("accepted invalid or unrelated box")
		}
	}
}
