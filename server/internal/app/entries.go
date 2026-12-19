package app

import (
	"context"
	"time"

	"stash/internal/outbound"
)

const shortcutLimit = 50

type mediaEntry struct{ link, title, mode string }

// Expand only photo posts inside playlists. Ordinary video items already have
// a download URL and must not trigger recursive playlist inspection.
func resolveEntries(parent context.Context, links []string, inspect sourceInspector, mode string, maxFiles int) ([]mediaEntry, string) {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	var entries []mediaEntry
	var notice string
	seen := map[string]bool{}
	checked := outbound.CheckedHosts{}
	const limit = "Reached the 50-file limit. Send remaining posts separately."
	const skipped = "Some items were unavailable and were skipped."
	mu.Lock()
	used := activeSources(mode)
	mu.Unlock()
	add := func(group []playlistItem, mode string) bool {
		var fresh []mediaEntry
		for _, item := range group {
			if item.Unavailable || item.source == "" {
				notice = skipped
				continue
			}
			if used[item.source] {
				continue
			}
			if maxFiles > 0 && len(entries)+len(fresh) >= maxFiles {
				notice = limit
				return false
			}
			if checked.Check(ctx, item.source) != nil {
				notice = skipped
				continue
			}
			used[item.source] = true
			fresh = append(fresh, mediaEntry{item.source, item.Title, item.downloadMode(mode)})
		}
		entries = append(entries, fresh...)
		return true
	}
outer:
	for _, link := range links {
		if ctx.Err() != nil {
			notice = skipped
			break
		}
		if seen[link] || used[link] {
			continue
		}
		seen[link] = true
		p, msg := inspect(ctx, link)
		if msg != "" {
			notice = skipped
			if len(links) == 1 {
				notice = msg
			}
			continue
		}
		output := "best"
		if p.Gallery {
			output = "gallery"
		} else if !p.Video {
			output = "audio"
		}
		if !p.valid(output) {
			notice = skipped
			continue
		}
		if tiktokPhoto(link) && p.Gallery {
			if !add(p.Items, output) {
				break
			}
			continue
		}
		if !p.Gallery && p.Playlist == "" {
			p.Items = []playlistItem{{source: link, Title: p.Title}}
		}
		for _, item := range p.Items {
			if ctx.Err() != nil {
				notice = skipped
				break outer
			}
			if !p.Gallery && !item.Unavailable && tiktokPhoto(item.source) {
				if seen[item.source] || used[item.source] {
					continue
				}
				seen[item.source] = true
				group, msg := photoItems(ctx, item, inspect)
				if msg != "" {
					notice = skipped
					continue
				}
				if !add(group, "gallery") {
					break outer
				}
			} else if !add([]playlistItem{item}, output) {
				break outer
			}
		}
	}
	if len(entries) == 0 && (notice == "" || notice == skipped) {
		notice = "No supported media found."
	}
	return entries, notice
}
