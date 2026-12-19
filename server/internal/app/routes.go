package app

import (
	"crypto/sha256"
	"encoding/json"
	"io/fs"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

type eventSnapshot struct {
	frame     []byte
	filesJSON []byte
	revision  uint64
	digest    [32]byte
	expires   time.Time
}

var libraryRevision atomic.Uint64

type eventStream struct {
	scanned uint64
	rescan  time.Time
	lock    sync.Mutex
	latest  eventSnapshot
	files   []File
}

// Build at most one immutable frame per second, only while clients are connected.
func (stream *eventStream) snapshot() eventSnapshot {
	stream.lock.Lock()
	defer stream.lock.Unlock()
	if time.Now().Before(stream.latest.expires) {
		return stream.latest
	}

	aria := ariaAvailable()
	mu.Lock()
	list := make([]Job, len(jobs))
	for i, j := range jobs {
		list[i] = *j
		list[i].Source = ""
		list[i].Telegram = nil
		list[i].password = ""
	}
	metrics := performance(time.Now(), aria)
	mu.Unlock()

	next := stream.latest
	if rev := libraryRevision.Load(); next.filesJSON == nil || stream.scanned != rev || !time.Now().Before(stream.rescan) {
		stream.scanned = rev
		files := library()
		stream.rescan = time.Now().Add(30 * time.Second)
		if next.filesJSON == nil || !slices.Equal(stream.files, files) {
			stream.files = files
			next.filesJSON, _ = json.Marshal(files)
			next.revision++
		}
	}

	data, _ := json.Marshal(map[string]any{
		"performance": metrics, "jobs": list, "free": free(), "reserve": reserve,
		"cookies": cookiesConfigured(), "aria": aria, "subscriptions": subscriptions(),
	})
	frame := make([]byte, 0, len(data)+8)
	frame = append(frame, "data: "...)
	frame = append(frame, data...)
	frame = append(frame, '\n', '\n')
	next.frame = frame
	next.digest = sha256.Sum256(data)
	next.expires = time.Now().Add(time.Second)
	stream.latest = next
	return next
}

// Each connection starts with a full snapshot. Only opted-in clients can
// reuse an unchanged Library. Write the cached array without copying it.
func (s eventSnapshot) writeTo(w http.ResponseWriter, compact bool, previousRevision uint64) error {
	if compact && previousRevision == s.revision {
		_, err := w.Write(s.frame)
		return err
	}
	// Insert the files field before the closing brace and SSE delimiter.
	end := len(s.frame) - len("}\n\n")
	for _, part := range [][]byte{s.frame[:end], []byte(`,"files":`), s.filesJSON, s.frame[end:]} {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	return nil
}

func (stream *eventStream) events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	compact := r.URL.Query().Get("compact") == "1"
	var revision uint64
	var previous [32]byte
	var sent time.Time
	for {
		snapshot := stream.snapshot()
		if snapshot.revision != revision || snapshot.digest != previous || time.Since(sent) >= 15*time.Second {
			if err := snapshot.writeTo(w, compact, revision); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			revision = snapshot.revision
			previous = snapshot.digest
			sent = time.Now()
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(time.Until(snapshot.expires)):
		}
	}
}

func routes(static fs.FS) http.Handler {
	m := http.NewServeMux()
	m.Handle("GET /", http.FileServerFS(static))
	stream := new(eventStream)
	m.HandleFunc("GET /events", stream.events)
	m.HandleFunc("GET /api/preview/{id}/{index}", itemPreview)
	m.HandleFunc("GET /api/cover/{id}", cover)
	m.HandleFunc("GET /files/{id}", files)
	m.HandleFunc("POST /files/{id}", files)
	m.HandleFunc("POST /api/cookies", uploadCookies)
	m.HandleFunc("POST /api/remove-cookies", removeCookies)
	m.HandleFunc("POST /api/telegram", telegramSettings)
	m.HandleFunc("POST /api/shortcuts/settings", shortcutSettings)
	m.HandleFunc("POST /api/shortcuts", shortcutDownload)
	m.HandleFunc("POST /api/{op}", action)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			w.Header().Set("Cache-Control", "no-store")
		}
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'")
		if r.Method == "POST" && r.Header.Get("X-Stash") != "1" {
			http.Error(w, "Forbidden", 403)
			return
		}
		m.ServeHTTP(w, r)
	})
	return http.NewCrossOriginProtection().Handler(handler)
}
