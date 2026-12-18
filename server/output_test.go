package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOutputControls(t *testing.T) {
	setup(t)
	o := DownloadOptions{Folder: "Clips", Start: "1:02:03", End: "1:02:05", Prefix: "Lesson", Paused: true}
	if n, e := seconds(o.Start); e != nil || n != 3723 {
		t.Fatal("hours")
	}
	if o.outputError("best", 4000) != nil || o.outputError("jpg", 0) == nil || o.outputError("best", 10) == nil {
		t.Fatal("clip validation")
	}
	for _, bad := range []DownloadOptions{{Folder: "../media"}, {Prefix: "bad/name"}, {Preset: "--exec"}, {Start: "2:66"}, {End: "-1"}, {Start: "3:20", End: "2:00"}, {Start: "1", Split: true}, {Sponsor: true, End: "2"}, {Limit: -1}, {Downloader: "sh"}} {
		if bad.outputError("best", 0) == nil {
			t.Fatal("accepted invalid setting", bad)
		}
	}
	cache["lesson"] = Preview{Video: true, expires: time.Now().Add(time.Minute), Title: "One"}
	defer delete(cache, "lesson")
	w := request("POST", "/api/add", `{"URL":"lesson","Mode":"best","Options":{"Folder":"Clips","Prefix":"Lesson","Paused":true}}`)
	if w.Code != 200 || len(jobs) != 1 || jobs[0].Status != "paused" || jobs[0].Title != "Lesson One" {
		t.Fatal("paused start")
	}
	jobs = nil
	restore()
	if jobs[0].Options.Folder != "Clips" || jobs[0].Status != "paused" {
		t.Fatal("options not restored")
	}
}
func TestFolderPublish(t *testing.T) {
	setup(t)
	j := &Job{ID: "test", File: "Clips/Video.mp4", Options: DownloadOptions{Split: true, Folder: "Clips"}}
	dir := filepath.Join(stage, j.ID)
	must(t, os.Mkdir(dir, 0700))
	for _, name := range []string{"item.mp4", "chapter-00001.mp4", "chapter-00002.mp4"} {
		must(t, os.WriteFile(filepath.Join(dir, name), []byte("video"), 0600))
	}
	src := filepath.Join(dir, "item.mp4")
	must(t, os.Symlink(t.TempDir(), filepath.Join(media, "Clips")))
	if publish(j, src) == nil {
		t.Fatal("followed symlink")
	}
	must(t, os.Remove(filepath.Join(media, "Clips")))
	must(t, publish(j, src))
	if len(library()) != 3 || publish(j, src) == nil {
		t.Fatal("chapter or overwrite error")
	}
}
func TestCredentials(t *testing.T) {
	setup(t)
	must(t, os.Mkdir("state", 0700))
	must(t, os.WriteFile("state/cookies.txt", []byte("# Netscape HTTP Cookie File\n"), 0600))
	secret := "test-only' password"
	cmd, cleanup, err := authorizedTool(context.Background(), secret, true, "-J", "--", "https://example.org")
	must(t, err)
	defer cleanup()
	if cmd.Stdin == nil || strings.Contains(strings.Join(cmd.Args, " "), "test-only") {
		t.Fatal("password exposed")
	}
	b, err := json.Marshal(Job{password: secret, Protected: true})
	must(t, err)
	if strings.Contains(string(b), "test-only") {
		t.Fatal("stored password")
	}
	if _, _, err := authorizedTool(context.Background(), "bad\nvalue", false); err == nil {
		t.Fatal("accepted multiline input")
	}
}
func TestSubscription(t *testing.T) {
	setup(t)
	p := Preview{Title: "Test", expires: time.Now().Add(time.Hour), parent: "https://8.8.8.8/feed"}
	playlistPreview(p.parent, &p, []rawEntry{{Title: "Old", URL: "https://8.8.8.8/old"}})
	cache[p.Playlist] = p
	defer delete(cache, p.Playlist)
	body := `{"ID":"` + p.Playlist + `","Mode":"best","Options":{"Paused":true,"Limit":1},"Subscription":{"Filter":"^New","SkipMembers":true}}`
	if request("POST", "/api/subscribe", strings.Replace(body, "^New", "[", 1)).Code != 409 {
		t.Fatal("invalid regex")
	}
	if request("POST", "/api/subscribe", body).Code != 200 || len(subscriptions()) != 1 || len(jobs) != 0 {
		t.Fatal("subscription setup")
	}
	id := subscriptions()[0].ID
	must(t, os.WriteFile("yt-dlp", []byte(`#!/bin/sh
echo '{"entries":[{"title":"New old","url":"https://8.8.8.8/old"},{"title":"New Member","availability":"subscriber_only","url":"https://8.8.8.8/member"},{"title":"Other","url":"https://8.8.8.8/other"},{"title":"New One","url":"https://8.8.8.8/one"},{"title":"New Two","url":"https://8.8.8.8/two"}]}'
`), 0700))
	dir, err := os.Getwd()
	must(t, err)
	t.Setenv("PATH", dir)
	checkFeed(id)
	if len(jobs) != 1 || jobs[0].Title != "New One" || jobs[0].Status != "paused" {
		t.Fatal("filter, limit or auto-start")
	}
	checkFeed(id)
	checkFeed(id)
	if len(jobs) != 2 || jobs[1].Title != "New Two" {
		t.Fatal("duplicate or lost subscription item")
	}
	if request("POST", "/api/unsubscribe", `{"ID":"`+id+`"}`).Code != 200 || len(subscriptions()) != 0 {
		t.Fatal("unsubscribe")
	}
}

func TestQueueExport(t *testing.T) {
	setup(t)
	jobs = []*Job{
		{Source: "https://example.org/video", Status: "queued"},
		{Source: "https://example.org/video", Status: "failed"},
		{Source: "https://example.org/done", Status: "complete"},
		{Source: "https://example.org/signed?key=example", Status: "queued"},
		{Source: "https://example.org/private", Protected: true, Status: "paused"},
		{Source: "https://www.youtube.com/watch?v=video-id&extra=example", Status: "paused"},
	}
	w := request("POST", "/api/urls", "{}")
	var result struct {
		URLs    []string
		Skipped int
	}
	must(t, json.Unmarshal(w.Body.Bytes(), &result))
	if len(result.URLs) != 2 || result.Skipped != 2 || strings.Contains(w.Body.String(), "extra=") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("unexpected URL export")
	}
}
