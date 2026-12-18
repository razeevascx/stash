package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A flat extraction supplies page links, not the formats of each video.
// Only the server retains these links. The client selects positions in a snapshot.
type rawEntry struct {
	Title, URL, Availability string
	Type                     string `json:"_type"`
	Webpage                  string `json:"webpage_url"`
	Duration                 float64
}

type playlistItem struct {
	Format      string `json:",omitempty"`
	MembersOnly bool
	Title       string
	Duration    float64
	Unavailable bool
	source      string
}

func playlistPreview(parent string, p *Preview, entries []rawEntry) bool {
	available := false
	for _, entry := range entries {
		source := entry.Webpage
		if entry.Type == "url" || entry.Type == "url_transparent" || source == "" || source == parent {
			source = entry.URL
		}
		_, ok := mediaURL(source)
		item := playlistItem{MembersOnly: entry.Availability == "subscriber_only" || entry.Availability == "premium_only", Title: clean(entry.Title), Duration: entry.Duration}
		if entry.Title == "" {
			item.Title = "Untitled video"
		}
		if !ok || source == parent || entry.Type == "playlist" || entry.Availability == "private" || entry.Availability == "needs_auth" || strings.EqualFold(entry.Title, "[Deleted video]") || strings.EqualFold(entry.Title, "[Private video]") {
			item.Unavailable = true
		} else {
			item.source = source
			available = true
		}
		p.Items = append(p.Items, item)
	}
	if !available {
		return false
	}
	p.Playlist = rand.Text()
	p.Heights = []int{2160, 1440, 1080, 720, 480, 360}
	p.Audio = true
	p.Video = true
	p.Estimates = map[string]float64{}
	p.Size = 0
	return true
}

func addPlaylist(w http.ResponseWriter, r *http.Request, id, mode string, indices []int, titles map[int]string, options DownloadOptions, password string, confirm bool) {
	fail := func(msg string) { http.Error(w, msg, http.StatusConflict) }
	p, ok := lookup(id)
	if !ok || p.Playlist != id || !p.valid(mode) {
		fail("Playlist preview expired. Paste the link again.")
		return
	}
	if err := options.outputError(mode, 0); err != nil {
		fail(err.Error())
		return
	}
	if p.protected != (password != "") || !options.valid(p, mode) {
		fail("Invalid playlist download options.")
		return
	}
	if len(indices) == 0 || len(indices) > len(p.Items) {
		fail("Choose at least one available item.")
		return
	}
	selected := make(map[int]bool, len(indices))
	for _, i := range indices {
		if i < 0 || i >= len(p.Items) || p.Items[i].Unavailable {
			fail("Invalid item selection.")
			return
		}
		if title, ok := titles[i]; ok {
			titles[i] = strings.TrimSpace(title)
			if err := validateTitle(titles[i]); err != nil {
				fail(err.Error())
				return
			}
		}
		selected[i] = true
	}
	// Resolve outside the queue lock. Every proxy connection checks DNS again.
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	checked := map[string]bool{}
	for i := range selected {
		u, ok := mediaURL(p.Items[i].source)
		if !ok {
			fail(denied)
			return
		}
		if !checked[u.Hostname()] {
			if _, err := resolve(ctx, u.Hostname()); err != nil {
				fail("A selected item has an unreachable or non-public address.")
				return
			}
			checked[u.Hostname()] = true
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if free() < reserve {
		fail(low)
		return
	}
	active := map[string]bool{}
	completed := map[string]bool{}
	for _, j := range jobs {
		if standalone(j.Mode) {
			continue
		}
		switch j.Status {
		case "complete":
			if _, e := os.Lstat(filepath.Join(media, j.File)); e == nil {
				completed[j.Source] = true
			}
		case "cancelled", "failed":
		default:
			active[j.Source] = true
		}
	}
	var batch []*Job
	now := time.Now()
	duplicates := 0
	for i, item := range p.Items {
		if options.Limit > 0 && len(batch) >= options.Limit {
			break
		}
		if !selected[i] || active[item.source] {
			continue
		}
		if completed[item.source] {
			duplicates++
		}
		active[item.source] = true
		if title, ok := titles[i]; ok {
			item.Title = title
		}
		batch = append(batch, &Job{password: password, Protected: p.protected, Options: options, ID: rand.Text(), Title: options.title(item.Title), Mode: mode, Source: item.source, Status: options.initialStatus(), Created: now.Unix(), Submitted: now.UnixNano() + int64(i)})
	}
	if len(batch) == 0 {
		fail("These items are already in the queue.")
		return
	}
	if duplicates > 0 && !confirm {
		fail("Already downloaded one or more selected items. Download another copy?")
		return
	}
	if err := persistBatch(batch); err != nil {
		http.Error(w, "Could not save the playlist. Check storage and retry.", 500)
		return
	}
	jobs = append(jobs, batch...)
	signal()
	json.NewEncoder(w).Encode(map[string]int{"Added": len(batch), "Skipped": len(indices) - len(batch)})
}
