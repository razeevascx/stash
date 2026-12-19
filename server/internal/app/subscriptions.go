package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sync"
	"time"

	"stash/internal/outbound"
)

type SubscriptionSettings struct {
	Minutes     int
	Filter      string
	SkipMembers bool
	Disabled    bool
}
type feedStatus struct {
	ID, Title, Status string
	Next              int64
}
type feedView struct {
	feedStatus
	SubscriptionSettings
	Folder string
}
type feed struct {
	Revision int
	feedStatus
	SubscriptionSettings
	URL, Mode string
	Options   DownloadOptions
	Seen      map[string]bool
}

func loadFeed(id string) (feed, bool) {
	var f feed
	var data []byte
	if db.QueryRow("SELECT data FROM subscriptions WHERE id=?", id).Scan(&data) != nil || json.Unmarshal(data, &f) != nil {
		return feed{}, false
	}
	return f, true
}

func subscriptions() []feedView {
	list := []feedView{}
	rows, err := db.Query("SELECT id,json_extract(data,'$.Title'),json_extract(data,'$.Status'),json_extract(data,'$.Next'),json_extract(data,'$.Minutes'),json_extract(data,'$.Filter'),json_extract(data,'$.SkipMembers'),coalesce(json_extract(data,'$.Disabled'),0),json_extract(data,'$.Options.Folder') FROM subscriptions ORDER BY rowid")
	if err != nil {
		return list
	}
	defer rows.Close()
	for rows.Next() {
		var s feedView
		if rows.Scan(&s.ID, &s.Title, &s.Status, &s.Next, &s.Minutes, &s.Filter, &s.SkipMembers, &s.Disabled, &s.Folder) == nil {
			list = append(list, s)
		}
	}
	return list
}

var feedWake = make(chan struct{}, 1)
var feedMu sync.Mutex

func manageSubscription(w http.ResponseWriter, op, id, mode, title string, o DownloadOptions, settings SubscriptionSettings) {
	feedMu.Lock()
	defer feedMu.Unlock()
	fail := func(s string) { http.Error(w, s, 409) }
	if op == "subscribe" || op == "update-subscription" {
		if settings.Minutes == 0 {
			settings.Minutes = 60
		}
		if settings.Minutes < 1 || settings.Minutes > 43200 {
			fail("Choose an interval of 1 to 43200 minutes.")
			return
		}
		if _, err := regexp.Compile(settings.Filter); err != nil || len(settings.Filter) > 512 {
			fail("Enter a valid title filter (up to 512 characters).")
			return
		}
	}
	if op == "update-subscription" {
		if validateTitle(title) != nil || !validFolder(o.Folder) {
			fail("Enter a valid name and folder.")
			return
		}
		f, ok := loadFeed(id)
		if !ok {
			fail("Subscription unavailable.")
			return
		}
		f.SubscriptionSettings = settings
		f.Title = title
		f.Options.Folder = o.Folder
		f.Revision++
		f.Next = time.Now().Unix() + int64(settings.Minutes)*60
		f.Status = "Watching for new videos"
		if settings.Disabled {
			f.Status = "Paused"
		}
		data, _ := json.Marshal(f)
		if _, err := db.Exec("UPDATE subscriptions SET data=? WHERE id=?", data, id); err != nil {
			fail("Could not update subscription.")
		}
		return
	}
	if op == "subscribe" {
		p, ok := lookup(id)
		if !ok || p.Gallery || id == "" || p.Playlist != id || !p.valid(mode) || !o.valid(p, mode) {
			fail("Inspect a playlist and choose a supported format.")
			return
		}
		if p.protected {
			fail("Subscriptions cannot store a video password.")
			return
		}
		var exists int
		if db.QueryRow("SELECT count(*) FROM subscriptions WHERE json_extract(data,'$.URL')=?", p.parent).Scan(&exists) != nil || exists != 0 {
			fail("This playlist already has a subscription.")
			return
		}
		f := feed{feedStatus: feedStatus{ID: rand.Text(), Title: p.Title, Status: "Watching for new videos", Next: time.Now().Unix() + int64(settings.Minutes)*60}, SubscriptionSettings: settings, Options: o, URL: p.parent, Mode: mode, Seen: map[string]bool{}}
		for _, item := range p.Items {
			if !item.Unavailable {
				f.Seen[entryKey(item.source)] = true
			}
		}
		data, _ := json.Marshal(f)
		if _, err := db.Exec("INSERT INTO subscriptions VALUES(?,?)", f.ID, data); err != nil {
			fail("Could not save subscription.")
		}
		return
	}
	q := "DELETE FROM subscriptions WHERE id=?"
	if op == "check-subscription" {
		q = "UPDATE subscriptions SET data=json_set(data,'$.Next',0,'$.Status','Checking…') WHERE id=? AND coalesce(json_extract(data,'$.Disabled'),0)=0"
	}
	res, err := db.Exec(q, id)
	if err != nil {
		fail("Could not update subscription.")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail("Subscription unavailable.")
		return
	}
	select {
	case feedWake <- struct{}{}:
	default:
	}
}
func pollSubscriptions() {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		for _, s := range subscriptions() {
			if !s.Disabled && s.Next <= time.Now().Unix() {
				checkFeed(s.ID)
			}
		}
		select {
		case <-tick.C:
		case <-feedWake:
		}
	}
}
func checkFeed(id string) {
	f, ok := loadFeed(id)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if f.Disabled {
		return
	}
	var info sourceInfo
	var p Preview
	f.Status = "Could not refresh playlist"
	if outbound.ValidURL(ctx, f.URL) {
		if msg := readSource(ctx, f.URL, "", f.Options.Cookies, &info); msg != "" {
			f.Status = msg
		} else if playlistPreview(f.URL, &p, info.Entries) {
			f.Status = "Up to date"
		}
	}
	var items []playlistItem
	re, err := regexp.Compile(f.Filter)
	if err != nil {
		return
	}
	checked := outbound.CheckedHosts{}
	for _, item := range p.Items {
		if item.Unavailable || f.Seen[entryKey(item.source)] || f.SkipMembers && item.MembersOnly || !re.MatchString(item.Title) {
			continue
		}
		group := []playlistItem{item}
		if tiktokPhoto(item.source) {
			var msg string
			group, msg = photoItems(ctx, item, inspectPost(f.Options.Cookies))
			if msg != "" {
				f.Status = msg
				continue
			}
		}
		valid := true
		for _, child := range group {
			if checked.Check(ctx, child.source) != nil {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		if len(items)+len(group) > 10000 || (f.Options.Limit > 0 && len(items)+len(group) > f.Options.Limit) {
			f.Status = "Increase the items limit to include a photo post."
			continue
		}
		items = append(items, group...)
		if f.Options.Limit > 0 && len(items) >= f.Options.Limit {
			break
		}
	}
	saveFeed(&f, items)
}
func saveFeed(f *feed, items []playlistItem) {
	feedMu.Lock()
	defer feedMu.Unlock()
	mu.Lock()
	defer mu.Unlock()
	active := activeSources(f.Mode)
	var batch []*Job
	now := time.Now()
	if len(items) > 0 && free() < reserve {
		f.Status = low
		items = nil
	}
	for i, item := range items {
		source := item.source
		if item.photoParent != "" {
			source = item.photoParent
		}
		f.Seen[entryKey(source)] = true
		mode := item.downloadMode(f.Mode)
		if active[item.source] || existingMedia(item.source, mode) {
			continue
		}
		active[item.source] = true
		batch = append(batch, newJob(now, i, item.source, item.Title, mode, item.options(f.Options)))
	}
	if len(batch) > 0 {
		f.Status = fmt.Sprintf("Added %d", len(batch))
	}
	f.Next = now.Unix() + int64(f.Minutes)*60
	data, _ := json.Marshal(f)
	tx, err := db.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	res, err := tx.Exec("UPDATE subscriptions SET data=? WHERE id=? AND coalesce(json_extract(data,'$.Revision'),0)=?", data, f.ID, f.Revision)
	if err != nil {
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return
	}
	if writeJobs(tx, batch) != nil {
		return
	}
	if tx.Commit() == nil && len(batch) > 0 {
		jobs = append(jobs, batch...)
		signal()
	}
}
