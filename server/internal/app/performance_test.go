package app

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"
)

func BenchmarkPlaybackSeek(b *testing.B) {
	setup(b)
	for i := range 500 {
		must(b, os.WriteFile(fmt.Sprintf("media/%03d.mp4", i), []byte("abc"), 0600))
	}
	h := routes(os.DirFS("."))
	r := httptest.NewRequest("GET", "/files/"+entryKey("250.mp4"), nil)
	r.Header.Set("Range", "bytes=1-2")
	b.ReportAllocs()
	for b.Loop() {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 206 || w.Body.String() != "bc" {
			b.Fatal("seek failed")
		}
	}
}

func BenchmarkTelegramQueue(b *testing.B) {
	setup(b)
	entries := make([]mediaEntry, 50)
	for i := range entries {
		entries[i] = mediaEntry{fmt.Sprintf("https://example.com/%d", i), "Example", "best"}
	}
	b.ReportAllocs()
	for b.Loop() {
		if queueTelegram(b.Context(), entries, telegramReply{}) != queued || len(jobs) != 50 {
			b.Fatal("queue failed")
		}
		b.StopTimer()
		jobs = nil
		_, err := db.Exec("DELETE FROM jobs")
		must(b, err)
		b.StartTimer()
	}
}

func TestPerformanceSnapshot(t *testing.T) {
	setup(t)
	now := time.Now()
	jobs = []*Job{{Status: "queued"}, {Status: "paused", Speed: 10}, {Status: "downloading", Speed: 42, phaseStart: now.Add(-time.Second)}, {Status: "processing", Speed: 80, phaseStart: now.Add(-2 * time.Second), inProcessing: true}}
	running["one"] = nil
	running["two"] = nil
	defer func() { jobs = nil; running = map[string]context.CancelFunc{} }()
	p := performance(now, true)
	if p.Active != 2 || p.Workers != 4 || p.Queued != 1 || p.Speed != 42 || p.DownloadMS != downloadTime.Milliseconds()+1000 || p.ProcessMS != processingTime.Milliseconds()+2000 {
		t.Fatal(p)
	}
	if !reflect.DeepEqual(performance(now, true), p) || !slices.Equal(p.Engines, []string{"aria2c"}) {
		t.Fatal("reading metrics changed totals")
	}
}

func BenchmarkPerformance(b *testing.B) {
	for _, count := range []int{0, 4, 100} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			setup(b)
			defer func() { jobs = nil }()
			now := time.Now()
			for range count {
				jobs = append(jobs, &Job{Status: "downloading", phaseStart: now, Speed: 100})
			}
			b.ReportAllocs()
			for b.Loop() {
				performance(now, true)
			}
		})
	}
}
