package app

import (
	"fmt"
	"net/http/httptest"
	"os"
	"testing"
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
	entries := make([]telegramEntry, maxBatch)
	for i := range entries {
		entries[i] = telegramEntry{fmt.Sprintf("https://example.com/%d", i), "Example", "best"}
	}
	b.ReportAllocs()
	for b.Loop() {
		if queueTelegram(b.Context(), entries, telegramReply{}) != queued || len(jobs) != maxBatch {
			b.Fatal("queue failed")
		}
		b.StopTimer()
		jobs = nil
		_, err := db.Exec("DELETE FROM jobs")
		must(b, err)
		b.StartTimer()
	}
}
