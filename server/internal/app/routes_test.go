package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// Five clients reading one update from the same server.
func BenchmarkEventFanout(b *testing.B) {
	setup(b)
	for i := range 500 {
		must(b, os.WriteFile(fmt.Sprintf("media/%d.mp4", i), nil, 0600))
	}
	ctx, cancel := context.WithCancel(b.Context())
	cancel()
	req := httptest.NewRequestWithContext(ctx, "GET", "/events", nil)
	b.ReportAllocs()
	for b.Loop() {
		handler := routes(os.DirFS("."))
		for range 5 {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Body.Len() == 0 {
				b.Fatal("missing initial event")
			}
		}
	}
}

func TestSharedEvents(t *testing.T) {
	setup(t)
	jobs = []*Job{{Title: "First", Source: "hidden-source", password: "hidden-password", Telegram: &telegramReply{Session: "hidden-session"}}}
	var stream eventStream
	initial := stream.snapshot()
	if bytes.Contains(initial.frame, []byte("hidden-")) || !bytes.Contains(initial.frame, []byte("First")) {
		t.Fatal("unexpected public event")
	}
	jobs[0].Title = "Second"
	if next := stream.snapshot(); next.digest != initial.digest {
		t.Fatal("snapshot not shared")
	}
	stream.latest.expires = time.Time{}
	refreshed := stream.snapshot()
	if refreshed.digest == initial.digest || !bytes.Contains(refreshed.frame, []byte("Second")) || bytes.Contains(initial.frame, []byte("Second")) {
		t.Fatal("snapshot refresh failed")
	}
}
func TestPrivateResponseHeaders(t *testing.T) {
	w := request("POST", "/api/telegram", `{"action":"status"}`)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("missing response protections")
	}
}

func BenchmarkProgressUpdate(b *testing.B) {
	setup(b)
	for i := range 500 {
		must(b, os.WriteFile(fmt.Sprintf("media/%d.mp4", i), nil, 0600))
	}
	jobs = []*Job{{ID: "job", Status: "downloading"}}
	var stream eventStream
	first := stream.snapshot()
	b.ReportAllocs()
	for b.Loop() {
		jobs[0].Done++
		stream.latest.expires = time.Time{}
		stream.snapshot()
	}
	b.ReportMetric(float64(len(first.frame)), "bytes/event")
}

func TestCompactEvents(t *testing.T) {
	setup(t)
	var stream eventStream
	jobs = []*Job{{ID: "one", Status: "downloading"}}
	must(t, os.WriteFile("media/song.mp3", nil, 0600))
	read := func(compact bool, previous uint64) (uint64, []File) {
		t.Helper()
		stream.latest.expires = time.Time{}
		snap := stream.snapshot()
		w := httptest.NewRecorder()
		must(t, snap.writeTo(w, compact, previous))
		data := w.Body.Bytes()
		if !bytes.HasPrefix(data, []byte("data: ")) || !bytes.HasSuffix(data, []byte("\n\n")) {
			t.Fatal("invalid SSE framing")
		}
		var event struct {
			Files []File
			Jobs  []Job
		}
		must(t, json.Unmarshal(data[6:], &event))
		if len(event.Jobs) != 1 || event.Jobs[0].Done != jobs[0].Done {
			t.Fatal("stale job progress")
		}
		return snap.revision, event.Files
	}
	rev, files := read(true, 0)
	if len(files) != 1 {
		t.Fatal("missing initial Library")
	}
	jobs[0].Done = 10
	if _, files = read(true, rev); files != nil {
		t.Fatal("resent unchanged Library")
	}
	if _, files = read(false, rev); len(files) != 1 {
		t.Fatal("legacy client missing Library")
	}
	if _, files = read(true, 0); len(files) != 1 {
		t.Fatal("reconnect missing Library")
	}
	must(t, renameTitle(files[0].ID, "Updated"))
	rev, files = read(true, rev)
	if len(files) != 1 || files[0].Title != "Updated" {
		t.Fatal("rename not delivered")
	}
	must(t, os.Remove("media/song.mp3"))
	stream.rescan = time.Time{} // external modifications are discovered by the periodic scan
	_, files = read(true, rev)
	if files == nil || len(files) != 0 {
		t.Fatal("empty Library must be sent explicitly")
	}
}
