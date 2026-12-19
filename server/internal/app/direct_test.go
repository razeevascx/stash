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
