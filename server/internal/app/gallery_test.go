package app

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGalleryRecords(t *testing.T) {
	var p Preview
	input := `[2,{"title":"album"}]
[3,"file:///local.jpg",{}]
[3,"https://8.8.8.8/ignore.svg",{}]
[3,"https://8.8.8.8/cover.JPG?token=fixture",{"title":"Album","filename":"Cover"}]
[3,"https://8.8.8.8/cover.JPG?token=fixture",{}]
[3,"https://8.8.8.8/second.webp",{}]
[6,"https://8.8.8.8/nested.jpg",{}]`
	readGallery(bufio.NewScanner(strings.NewReader(input)), &p)
	if len(p.Items) != 2 || p.Title != "Album" || p.Items[0].Format != "JPG" || p.Items[1].Title != "second" {
		t.Fatal("incorrect gallery")
	}
	data, err := json.Marshal(p)
	must(t, err)
	if strings.Contains(string(data), "token") || strings.Contains(string(data), "8.8.8.8") {
		t.Fatal("exposed source")
	}
	var many strings.Builder
	for i := 0; i <= maxGalleryItems; i++ {
		fmt.Fprintf(&many, "[3,\"https://8.8.8.8/%d.png\",{}]\n", i)
	}
	p = Preview{}
	readGallery(bufio.NewScanner(strings.NewReader(many.String())), &p)
	if !p.Truncated || len(p.Items) != maxGalleryItems {
		t.Fatal("preview limit")
	}
}

func TestGalleryQueue(t *testing.T) {
	setup(t)
	p := Preview{Playlist: "album", Gallery: true, expires: time.Now().Add(time.Minute), Items: []playlistItem{
		{Title: "A", source: "https://8.8.8.8/first.png"},
		{Title: "B", source: "https://8.8.8.8/second.png"},
	}}
	cache["album"] = p
	defer delete(cache, "album")
	submit := func(mode string) int {
		return request("POST", "/api/playlist", `{"ID":"album","Mode":"`+mode+`","Indices":[1],"Titles":{"1":"My photo"},"Options":{"Paused":true,"Folder":"Images"}}`).Code
	}
	if submit("best") != 409 || submit("gallery") != 200 || submit("gallery") != 409 {
		t.Fatal("wrong gallery admission")
	}
	jobs = nil
	restore()
	if len(jobs) != 1 || jobs[0].Source != p.Items[1].source || jobs[0].Title != "My photo" || jobs[0].Status != "paused" {
		t.Fatal("incorrect selected job")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	j := jobs[0]
	run := func(script string) {
		must(t, os.WriteFile(filepath.Join(dir, "gallery-dl"), []byte("#!/bin/sh\n"+script+"\n"), 0700))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		running[j.ID] = cancel
		j.Status = "downloading"
		download(ctx, j)
	}
	run("echo '<html>' > item.png")
	if j.Status != "failed" || len(library()) != 0 {
		t.Fatal("published non-image")
	}
	run(`case " $* " in *" --proxy http://"*" -f item.png -- https://8.8.8.8/second.png "*) printf '\211PNG\r\n\032\n' > item.png;; *) exit 2;; esac`)
	if j.Status != "complete" || !strings.HasPrefix(j.File, "Images/My photo [") || len(library()) != 1 {
		t.Fatal("failed to publish gallery image", j.Status)
	}
	if request("GET", "/files/"+library()[0].ID, "").Header().Get("Content-Type") != "image/png" {
		t.Fatal("wrong image type")
	}
}

func TestPinterestPin(t *testing.T) {
	for link, want := range map[string]bool{
		"https://uk.pinterest.com/pin/573646071309814436/": true,
		"https://pin.it/example":                           true,
		"https://www.pinterest.com/user/board/":            false,
		"https://fakepinterest.com/pin/123/":               false,
	} {
		if pinterestPin(link) != want {
			t.Errorf("incorrect pin detection for %s", link)
		}
	}
	var p Preview
	input := `[3,"https://8.8.8.8/item.jpg",{"category":"pinterest","id":"573646071309814436","filename":"hash"}]`
	readGallery(bufio.NewScanner(strings.NewReader(input)), &p)
	if len(p.Items) != 1 || p.Items[0].Title != "Pinterest pin 573646071309814436" {
		t.Fatal("missing pin name")
	}
}

func TestPinterestBoard(t *testing.T) {
	for link, want := range map[string]bool{
		"https://uk.pinterest.com/razeevascx/wallpaper/": true,
		"https://www.pinterest.com/user/board/section/":  true,
		"https://www.pinterest.com/pin/123/":             false,
		"https://pin.it/example":                         false,
		"https://fakepinterest.com/user/board/":          false,
		"https://pinterest.com/user/":                    false,
	} {
		if pinterestBoard(link) != want {
			t.Errorf("incorrect board detection for %s", link)
		}
	}
}

func TestPinterestBoardNames(t *testing.T) {
	p := Preview{parent: "https://uk.pinterest.com/user/wallpaper/"}
	input := `[3,"https://8.8.8.8/a.jpg",{"category":"pinterest","id":"opaque-id","board":{"name":"Wallpaper"}}]
[3,"https://8.8.8.8/b.jpg",{"category":"pinterest","id":"another-id"}]`
	readGallery(bufio.NewScanner(strings.NewReader(input)), &p)
	if p.Title != "Wallpaper" || len(p.Items) != 2 || p.Items[0].Title == p.Items[1].Title {
		t.Fatal("missing board title or repeated fallback names")
	}
}

func TestAutomaticGalleryFallback(t *testing.T) {
	setup(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	must(t, os.WriteFile(filepath.Join(dir, "yt-dlp"), []byte("#!/bin/sh\nexit 1\n"), 0700))
	must(t, os.WriteFile(filepath.Join(dir, "gallery-dl"), []byte(`#!/bin/sh
case " $* " in
 *" extractor.generic.enabled=false "*) echo '[3,"https://127.0.0.1/photo.jpg",{"filename":"Photo"}]' ;;
 *) exit 1 ;;
esac
`), 0700))
	w := request("POST", "/api/inspect", `{"URL":"https://8.8.8.8/album"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Gallery":true`) {
		t.Errorf("expected gallery preview, got %d", w.Code)
	}
}

func TestTikTokPhotoSoundtrack(t *testing.T) {
	setup(t)
	link := "https://www.tiktok.com/@creator/photo/123?share=1"
	if !tiktokPhoto(link) || tiktokPhoto("https://www.tiktok.com/@creator/video/123") || tiktokPhoto("https://nottiktok.com/@creator/photo/123") {
		t.Fatal("incorrect photo routing")
	}
	p := Preview{parent: link, Gallery: true, Playlist: "photo", expires: time.Now().Add(time.Minute)}
	input := `[3,"https://8.8.8.8/photo.jpeg",{"category":"tiktok","type":"image","title":"Post"}]
[3,"https://8.8.8.8/music?token=private",{"category":"tiktok","type":"audio","extension":"mp3"}]`
	readGallery(bufio.NewScanner(strings.NewReader(input)), &p)
	if len(p.Items) != 2 || !p.Items[1].Audio || p.Items[1].Format != "MP3" {
		t.Fatal("missing soundtrack")
	}
	cache["photo"] = p
	defer delete(cache, "photo")
	w := request("POST", "/api/playlist", `{"ID":"photo","Mode":"gallery","Indices":[0,1],"Options":{"ImageFormat":"png","ImageSize":720,"Folder":"Clips"}}`)
	if w.Code != 200 || len(jobs) != 2 || jobs[0].Mode != "gallery" || jobs[1].Mode != "audio" || jobs[1].Options.ImageFormat != "" || jobs[1].Options.ImageSize != 0 || jobs[1].Options.Folder != "Clips" {
		t.Fatal("wrong mixed download options")
	}
	jobs = nil
	entries, notice := telegramEntries(t.Context(), []string{link}, func(context.Context, string) (Preview, string) { return p, "" })
	if notice != "" || queueTelegram(t.Context(), entries, telegramReply{}) != queued || len(jobs) != 2 || jobs[0].Mode != "gallery" || jobs[1].Mode != "audio" {
		t.Fatal("wrong bot downloads")
	}
}

func TestSubscriptionPhotoAndTemporaryJob(t *testing.T) {
	setup(t)
	const parent = "https://www.tiktok.com/@artist/photo/123"
	items, msg := photoItems(t.Context(), playlistItem{source: parent}, func(context.Context, string) (Preview, string) {
		return Preview{Gallery: true, Items: []playlistItem{{source: "https://8.8.8.8/first.jpg"}, {source: "https://8.8.8.8/music", Audio: true}}}, ""
	})
	if msg != "" {
		t.Fatal(msg)
	}
	f := feed{feedStatus: feedStatus{ID: "subscription"}, Mode: "best", Seen: map[string]bool{}, Options: DownloadOptions{Folder: "Saved", Split: true, Paused: true}}
	data, err := json.Marshal(f)
	must(t, err)
	_, err = db.Exec("INSERT INTO subscriptions VALUES(?,?)", f.ID, data)
	must(t, err)
	jobs = []*Job{{Source: items[0].source, Mode: "gallery", Status: "queued", Telegram: &telegramReply{Temporary: true}}}
	saveFeed(&f, items)
	saved, ok := loadFeed(f.ID)
	if !ok || !saved.Seen[entryKey(parent)] || len(jobs) != 3 || jobs[1].Mode != "gallery" || jobs[2].Mode != "audio" || jobs[1].Options.Split || jobs[2].Options.Folder != "Saved" || jobs[1].Status != "paused" {
		t.Fatal("wrong subscription photo batch")
	}
}

func TestCancelledGalleryCleanup(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", `mkdir "$TMPDIR/unpacked"; exec sleep 30`)
	processGroup(cmd)
	cleanup, err := galleryTemp(cmd, root)
	must(t, err)
	defer cleanup()
	must(t, cmd.Start())
	other, err := os.MkdirTemp(root, "job-")
	must(t, err)
	deadline := time.Now().Add(3 * time.Second)
	for {
		matches, err := filepath.Glob(filepath.Join(root, "job-*", "unpacked"))
		must(t, err)
		if len(matches) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("gallery never unpacked")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if cmd.Wait() == nil {
		t.Fatal("expected cancellation")
	}
	cleanup()
	entries, err := os.ReadDir(root)
	must(t, err)
	if len(entries) != 1 || entries[0].Name() != filepath.Base(other) {
		t.Fatal("cleanup crossed job boundary")
	}
}
