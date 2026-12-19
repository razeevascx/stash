package app

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"

	"stash/internal/outbound"
)

const shortcutsPath = "state/shortcuts.enabled"

func shortcutsEnabled() bool {
	info, err := os.Lstat(shortcutsPath)
	return err == nil && info.Mode().IsRegular()
}

func shortcutSettings(w http.ResponseWriter, r *http.Request) {
	var input struct{ Enabled *bool }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&input) != nil {
		http.Error(w, "Invalid settings.", 400)
		return
	}
	if input.Enabled != nil {
		mu.Lock()
		defer mu.Unlock()
		var err error
		if *input.Enabled {
			err = writePrivateFile(shortcutsPath, []byte("1"))
		} else {
			err = os.Remove(shortcutsPath)
			if os.IsNotExist(err) {
				err = nil
			}
		}
		if err != nil {
			http.Error(w, "Could not update Apple Shortcuts.", 500)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]bool{"enabled": shortcutsEnabled()})
}

func shortcutDownload(w http.ResponseWriter, r *http.Request) {
	if !shortcutsEnabled() {
		http.Error(w, "Enable Apple Shortcuts in Stash settings.", 403)
		return
	}
	var input struct{ URL string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&input) != nil {
		http.Error(w, "Expected a JSON object with a URL.", 400)
		return
	}
	link := strings.TrimSpace(input.URL)
	if _, ok := outbound.MediaURL(link); !ok {
		http.Error(w, outbound.Denied, 400)
		return
	}
	entries, notice := resolveEntries(r.Context(), []string{link}, inspectPost(false), "best", shortcutLimit)
	if r.Context().Err() != nil {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if !shortcutsEnabled() {
		http.Error(w, "Apple Shortcuts is disabled.", 403)
		return
	}
	active := activeSources("best")
	if active[link] {
		notice = "Already queued."
	} else if len(entries) == 0 {
		http.Error(w, notice, 422)
		return
	}
	now := time.Now()
	var batch []*Job
	for _, e := range entries {
		if active[e.link] || existingMedia(e.link, e.mode) {
			continue
		}
		batch = append(batch, newJob(now, len(batch), e.link, clean(e.title), e.mode, DownloadOptions{Folder: "Shortcuts"}))
	}
	if len(batch) > 0 {
		if free() < reserve {
			http.Error(w, low, 409)
			return
		}
		if err := enqueueBatch(batch); err != nil {
			http.Error(w, "Could not save download.", 500)
			return
		}
	} else if notice == "" {
		notice = "Already downloaded or queued."
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"Added": len(batch), "Notice": notice})
}
