package app

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"stash/internal/outbound"
)

func action(w http.ResponseWriter, r *http.Request) {
	var a struct {
		URL, Mode, ID, Title, Password string
		Subscription                   SubscriptionSettings
		Options                        DownloadOptions
		Indices                        []int
		Titles                         map[int]string
		Confirm, SkipExisting          bool
		Inspection                     string
	}
	fail := func(s string) { http.Error(w, s, 409) }
	op := r.PathValue("op")
	limit := int64(8192)
	if op == "playlist" {
		limit = 128 << 10
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(&a) != nil {
		fail("Invalid request.")
		return
	}
	if op == "update-subscription" || op == "subscribe" || op == "unsubscribe" || op == "check-subscription" {
		manageSubscription(w, op, a.ID, a.Mode, a.Title, a.Options, a.Subscription)
		return
	}
	if op == "playlist" {
		addPlaylist(w, r, a.ID, a.Mode, a.Indices, a.Titles, a.Options, a.Password, a.Confirm, a.SkipExisting)
		return
	}
	if op == "inspect" {
		inspect(w, r, a.URL, a.Password, a.Options.Cookies, a.Mode == "gallery")
		return
	}
	mu.Lock()
	defer mu.Unlock()
	switch op {
	case "urls":
		exportQueue(w)
		return
	case "rename":
		if err := renameTitle(a.ID, strings.TrimSpace(a.Title)); err != nil {
			fail(err.Error())
		}
		return
	case "pause", "resume", "cancel", "pause-all", "resume-all", "cancel-all":
		if op == "cancel-all" && !a.Confirm {
			fail("Confirm cancellation of all unfinished downloads.")
			return
		}
		all := strings.HasSuffix(op, "-all")
		if !all && a.ID == "" {
			fail("Job unavailable.")
			return
		}
		if err := controlJobs(strings.TrimSuffix(op, "-all"), a.ID, all); err != nil {
			fail(err.Error())
		}
		return
	}
	var next *Job
	var art *artwork
	if op == "add" {
		key := a.Inspection
		if key == "" {
			key = a.URL
		}
		p, ok := lookup(key)
		if (a.Inspection != "" && p.Inspection != key) || (p.Inspection != "" && p.parent != a.URL) {
			ok = false
		}
		if !ok || p.Playlist != "" || !p.valid(a.Mode) {
			fail("Inspect this link again.")
			return
		}
		if err := a.Options.outputError(a.Mode, p.Duration); err != nil {
			fail(err.Error())
			return
		}
		if p.protected != (a.Password != "") || !a.Options.valid(p, a.Mode) {
			fail("Invalid download options for this format.")
			return
		}
		if a.Title != "" {
			p.Title = strings.TrimSpace(a.Title)
			if err := validateTitle(p.Title); err != nil {
				fail(err.Error())
				return
			}
		}
		art = p.art
		// Resolve a known caption preference before enqueueing. Playlist
		// entries without individual metadata still use the worker fallback.
		if a.Options.CaptionSource == "prefer-auto" {
			_, code, _ := strings.Cut(a.Mode, ":")
			if a.Options.Subtitle != "" {
				code = a.Options.Subtitle
			}
			if auto, known := p.automatic[code]; known {
				a.Options.CaptionSource = "manual"
				if auto {
					a.Options.CaptionSource = "auto"
				}
			}
		}
		next = newJob(time.Now(), 0, a.URL, p.Title, a.Mode, a.Options)
		next.password, next.Protected = a.Password, p.protected
		if a.Mode == "best" {
			next.DirectMP4 = p.direct
			next.genericUntil = p.genericUntil
		}
	} else {
		for i, j := range jobs {
			if j.ID != a.ID {
				continue
			}
			switch op {
			case "clear":
				if running[j.ID] == nil && (j.Status == "failed" || j.Status == "complete" || j.Status == "cancelled") {
					if _, e := db.Exec("DELETE FROM jobs WHERE id=?", j.ID); e != nil {
						fail("Cannot clear this queue entry.")
						return
					}
					if j.Cover {
						os.Remove(filepath.Join("state", "cover-"+j.ID))
					}
					jobs = append(jobs[:i], jobs[i+1:]...)
					return
				}
			case "retry":
				if j.Status == "cancelled" || j.Status == "failed" {
					next = j
				}
			}
			break
		}
	}
	if next == nil {
		fail("Job unavailable.")
		return
	}
	if free() < reserve {
		fail(low)
		return
	}
	for _, j := range jobs {
		if j == next || j.Source != next.Source || !sameDownload(j.Mode, next.Mode) {
			continue
		}
		if j.active() && (!j.temporary() || next.temporary()) {
			fail("This link is already in the queue.")
			return
		}
	}
	if !a.Confirm && existingMedia(next.Source, next.Mode) {
		fail("Already downloaded. Download another copy?")
		return
	}
	before := *next
	if op == "retry" {
		next.genericUntil = time.Time{}
		next.Submitted = time.Now().UnixNano()
		next.Status = "queued"
	}
	next.Error = ""
	next.File = ""
	next.Done = 0
	next.Size = 0
	next.Speed = 0
	next.ETA = 0
	if save(next) != nil {
		*next = before
		fail("Could not save download. Check storage and retry.")
		return
	}
	if op == "add" {
		jobs = append(jobs, next)
		if art != nil {
			go art.attach(next)
		}
	} else {
		for i, j := range jobs {
			if j == next {
				jobs = append(append(jobs[:i], jobs[i+1:]...), j)
				break
			}
		}
	}
	signal()
}

// Exports are explicit. Do not include credentials or arbitrary signed query strings.
func exportQueue(w http.ResponseWriter) {
	seen := map[string]bool{}
	links := []string{}
	skipped := 0
	for _, j := range jobs {
		if j.Status == "complete" || seen[j.Source] {
			continue
		}
		u, ok := outbound.MediaURL(j.Source)
		if !ok || j.Protected || j.Options.Cookies || u.Fragment != "" {
			skipped++
			continue
		}
		if u.RawQuery != "" {
			host := strings.ToLower(u.Hostname())
			if (host == "youtube.com" || strings.HasSuffix(host, ".youtube.com")) && u.Path == "/watch" && languageCode.MatchString(u.Query().Get("v")) {
				u.RawQuery = "v=" + u.Query().Get("v")
			} else if host == "youtu.be" {
				u.RawQuery = ""
			} else {
				skipped++
				continue
			}
		}
		link := u.String()
		if !seen[link] {
			links = append(links, link)
			seen[link] = true
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"URLs": links, "Skipped": skipped})
}
