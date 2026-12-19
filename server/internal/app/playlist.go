package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"stash/internal/outbound"
)

// A flat extraction supplies page links, not the formats of each video.
// Only the server retains these links. The client selects positions in a snapshot.
type rawEntry struct {
	Entries                             []rawEntry
	Title, URL, Availability, Thumbnail string
	Thumbnails                          []struct{ URL string }
	Type                                string `json:"_type"`
	Webpage                             string `json:"webpage_url"`
	Duration                            float64
}

type playlistItem struct {
	Audio       bool   `json:",omitempty"`
	Format      string `json:",omitempty"`
	MembersOnly bool
	Title       string
	Duration    float64
	Unavailable bool
	photoParent string
	source      string
	thumbnail   string
}

func (item playlistItem) downloadMode(mode string) string {
	if item.Audio {
		return "audio"
	}
	if item.photoParent != "" {
		return "gallery"
	}
	return mode
}

type sourceInspector func(context.Context, string) (Preview, string)

// Resolve only nested photo posts. Never recurse into another playlist.
func photoItems(ctx context.Context, item playlistItem, inspect sourceInspector) ([]playlistItem, string) {
	p, msg := inspect(ctx, item.source)
	if msg != "" {
		return nil, msg
	}
	if !p.Gallery || p.Truncated || len(p.Items) == 0 || len(p.Items) > maxGalleryItems {
		return nil, "Could not resolve the full photo post."
	}
	out := make([]playlistItem, 0, len(p.Items))
	for _, child := range p.Items {
		child.photoParent = item.source
		if item.Title != "" {
			child.Title = clean(item.Title + " - " + child.Title)
		}
		out = append(out, child)
	}
	return out, ""
}

func inspectPost(cookies bool) sourceInspector {
	return func(ctx context.Context, link string) (Preview, string) {
		return inspectSource(ctx, link, "", cookies, false, false)
	}
}

func (item playlistItem) options(o DownloadOptions) DownloadOptions {
	if item.photoParent != "" {
		return DownloadOptions{Cookies: o.Cookies, Folder: o.Folder, Prefix: o.Prefix, Paused: o.Paused, Rate: o.Rate}
	}
	if item.Audio {
		o.ImageFormat = ""
		o.ImageSize = 0
	}
	return o
}

func playlistPreview(parent string, p *Preview, entries []rawEntry) bool {
	available := false
	// Channel extractors can return one nested playlist per tab.
	for len(entries) > 0 {
		entry := entries[0]
		entries = entries[1:]
		if len(entry.Entries) > 0 {
			entries = append(entry.Entries[:len(entry.Entries):len(entry.Entries)], entries...)
			continue
		}
		source := entry.Webpage
		if entry.Type == "url" || entry.Type == "url_transparent" || source == "" || source == parent {
			source = entry.URL
		}
		_, ok := outbound.MediaURL(source)
		item := playlistItem{MembersOnly: entry.Availability == "subscriber_only" || entry.Availability == "premium_only", Title: clean(entry.Title), Duration: entry.Duration}
		if entry.Title == "" {
			item.Title = "Untitled video"
		}
		if !ok || source == parent || entry.Type == "playlist" || entry.Availability == "private" || entry.Availability == "needs_auth" || strings.EqualFold(entry.Title, "[Deleted video]") || strings.EqualFold(entry.Title, "[Private video]") {
			item.Unavailable = true
		} else {
			item.source = source
			item.thumbnail = entry.Thumbnail
			if item.thumbnail == "" && len(entry.Thumbnails) > 0 {
				item.thumbnail = entry.Thumbnails[len(entry.Thumbnails)/2].URL
			}
			available = true
		}
		p.Items = append(p.Items, item)
	}
	if !available {
		return false
	}
	p.Playlist = rand.Text()
	p.Heights = []int{2160, 1440, 1080, 720, 480, 360, 240}
	p.Audio = true
	p.Video = true
	p.HasThumbnail = true
	p.Estimates = map[string]float64{}
	p.Size = 0
	return true
}

func addPlaylist(w http.ResponseWriter, r *http.Request, id, mode string, indices []int, titles map[int]string, options DownloadOptions, password string, confirm, skipExisting bool) {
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
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	checked := outbound.CheckedHosts{}
	var items []playlistItem
	seen := map[string]bool{}
	for i, item := range p.Items {
		if !selected[i] || seen[item.source] {
			continue
		}
		seen[item.source] = true
		if title, ok := titles[i]; ok {
			item.Title = title
		}
		group := []playlistItem{item}
		if !p.Gallery && tiktokPhoto(item.source) {
			var msg string
			group, msg = photoItems(ctx, item, inspectPost(options.Cookies))
			if msg != "" {
				fail(msg)
				return
			}
		}
		for _, child := range group {
			if checked.Check(ctx, child.source) != nil {
				fail(outbound.Denied)
				return
			}
			items = append(items, child)
			if len(items) > 10000 {
				fail("Choose fewer items.")
				return
			}
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if free() < reserve {
		fail(low)
		return
	}
	active := activeSources(mode)
	var batch []*Job
	now := time.Now()
	skipped := len(indices) - len(seen)
	for i, item := range items {
		if options.Limit > 0 && len(batch) >= options.Limit {
			skipped += len(items) - i
			break
		}
		if active[item.source] {
			skipped++
			continue
		}
		itemMode := item.downloadMode(mode)
		if !confirm && existingMedia(item.source, itemMode) {
			if skipExisting {
				skipped++
				continue
			}
			fail("Already downloaded one or more selected items. Download another copy?")
			return
		}
		active[item.source] = true
		j := newJob(now, i, item.source, item.Title, itemMode, item.options(options))
		if item.photoParent == "" {
			j.password, j.Protected = password, p.protected
		}
		batch = append(batch, j)
	}
	if len(batch) == 0 {
		if skipExisting {
			json.NewEncoder(w).Encode(map[string]int{"Added": 0, "Skipped": skipped})
			return
		}
		fail("These items are already in the queue.")
		return
	}
	if err := enqueueBatch(batch); err != nil {
		http.Error(w, "Could not save the playlist. Check storage and retry.", 500)
		return
	}
	json.NewEncoder(w).Encode(map[string]int{"Added": len(batch), "Skipped": skipped})
}

// Resolve only cached entries. Never expose the remote URL to the browser.
var previewSlots = make(chan struct{}, 6)

func itemPreview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, ok := lookup(id)
	if ok && (p.Inspection == id || p.Playlist == id) && p.art != nil && r.PathValue("index") == "cover" {
		sendImage(w, r, p.art.load(r.Context()))
		return
	}
	i, err := strconv.Atoi(r.PathValue("index"))
	if !ok || id != p.Playlist || err != nil || i < 0 || i >= len(p.Items) || p.Items[i].Unavailable {
		http.NotFound(w, r)
		return
	}
	item := p.Items[i]
	link := item.thumbnail
	if link == "" && p.Gallery && !item.Audio {
		link = item.source
	}
	if link == "" {
		http.NotFound(w, r)
		return
	}
	select {
	case previewSlots <- struct{}{}:
		defer func() { <-previewSlots }()
	case <-r.Context().Done():
		return
	}
	sendImage(w, r, previewImage(r.Context(), link, 4<<20))
}
func sendImage(w http.ResponseWriter, r *http.Request, b []byte) {
	if b == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(b))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Write(b)
}
