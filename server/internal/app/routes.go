package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"time"
)

func events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	var previous [32]byte
	var sent time.Time
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		mu.Lock()
		list := []Job{}
		for _, j := range jobs {
			v := *j
			v.Source = ""
			v.Telegram = nil
			v.password = ""
			list = append(list, v)
		}
		mu.Unlock()
		b, _ := json.Marshal(map[string]any{"jobs": list, "files": library(), "free": free(), "reserve": reserve, "cookies": cookiesConfigured(), "aria": ariaAvailable(), "subscriptions": subscriptions()})
		digest := sha256.Sum256(b)
		if digest != previous || time.Since(sent) >= 15*time.Second {
			previous = digest
			sent = time.Now()
			if _, e := fmt.Fprintf(w, "data: %s\n\n", b); e != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}

func routes(static fs.FS) http.Handler {
	m := http.NewServeMux()
	m.Handle("GET /", http.FileServerFS(static))
	m.HandleFunc("GET /events", events)
	m.HandleFunc("GET /api/preview/{id}/{index}", itemPreview)
	m.HandleFunc("GET /api/cover/{id}", cover)
	m.HandleFunc("GET /files/{id}", files)
	m.HandleFunc("POST /files/{id}", files)
	m.HandleFunc("POST /api/cookies", uploadCookies)
	m.HandleFunc("POST /api/remove-cookies", removeCookies)
	m.HandleFunc("POST /api/telegram", telegramSettings)
	m.HandleFunc("POST /api/{op}", action)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		if r.Method == "POST" && r.Header.Get("X-Stash") != "1" {
			http.Error(w, "Forbidden", 403)
			return
		}
		m.ServeHTTP(w, r)
	})
	return http.NewCrossOriginProtection().Handler(handler)
}
