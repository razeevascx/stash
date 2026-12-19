package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatChoices(t *testing.T) {
	p := Preview{Video: true, Audio: true, Heights: []int{240}, Captions: []Caption{{Code: "en"}}}
	for _, tc := range []struct {
		mode string
		o    DownloadOptions
		want string
	}{
		{"mp3", DownloadOptions{Bitrate: 320}, "320K"},
		{"m4a", DownloadOptions{Bitrate: 128}, "128K"},
		{"ios:240", DownloadOptions{}, "[ext=m4a]"},
		{"worst", DownloadOptions{}, "wv+wa"},
		{"mp4:240", DownloadOptions{Codec: "h265"}, "[height<=240][vcodec"},
		{"txt:en", DownloadOptions{CaptionSource: "auto"}, "--no-write-subs"},
		{"ttml:en", DownloadOptions{CaptionSource: "manual"}, "--sub-format ttml"},
	} {
		if !p.valid(tc.mode) || !tc.o.valid(p, tc.mode) || !strings.Contains(strings.Join(tc.o.args(tc.mode), " "), tc.want) {
			t.Errorf("invalid selection %s", tc.mode)
		}
	}
	for _, o := range []DownloadOptions{{Bitrate: 320}, {Codec: "h264"}, {CaptionSource: "manual"}, {Folder: ".stash"}, {Folder: "../dir"}} {
		if o.valid(p, "m4a") {
			t.Error("invalid audio options accepted", o)
		}
	}
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "in.srt"), filepath.Join(dir, "out.txt")
	must(t, os.WriteFile(src, []byte("1\n00:00:00,000 --> 00:00:01,000\n<b>Tea &amp; coffee</b>\n\n2\n00:00:01,000 --> 00:00:02,000\n42\n"), 0600))
	must(t, captionText(src, dst))
	got, err := os.ReadFile(dst)
	must(t, err)
	if string(got) != "Tea & coffee\n42\n" || supported("notes.txt") || !supported("Talk.en [ABCDEFGHIJKL].txt") {
		t.Fatal("caption conversion or library filtering")
	}
}
func TestUpdateSubscription(t *testing.T) {
	setup(t)
	f := feed{feedStatus: feedStatus{ID: "a", Title: "Old"}, Options: DownloadOptions{Paused: true}, Seen: map[string]bool{"seen": true}, URL: "https://8.8.8.8/feed"}
	data, err := json.Marshal(f)
	must(t, err)
	_, err = db.Exec("INSERT INTO subscriptions VALUES(?,?)", f.ID, data)
	must(t, err)
	body := `{"ID":"a","Title":"Music","Subscription":{"Minutes":15,"Disabled":true,"Filter":"rock","SkipMembers":true},"Options":{"Folder":"Artists"}}`
	if request("POST", "/api/update-subscription", body).Code != 200 {
		t.Fatal("edit")
	}
	if request("POST", "/api/check-subscription", `{"ID":"a"}`).Code != 409 {
		t.Fatal("checked paused feed")
	}
	saveFeed(&f, []playlistItem{{Title: "Stale", source: "https://8.8.8.8/stale"}})
	var saved feed
	must(t, db.QueryRow("SELECT data FROM subscriptions WHERE id='a'").Scan(&data))
	must(t, json.Unmarshal(data, &saved))
	if !saved.Disabled || !saved.Seen["seen"] || !saved.Options.Paused || saved.Title != "Music" || len(jobs) != 0 || subscriptions()[0].Folder != "Artists" {
		t.Fatal("stale check overwrote edit")
	}
	if request("POST", "/api/update-subscription", strings.Replace(body, "rock", "[", 1)).Code != 409 {
		t.Fatal("bad filter accepted")
	}
}

func TestChannelFormats(t *testing.T) {
	var p Preview
	if !playlistPreview("https://example.org/channel", &p, []rawEntry{{Type: "playlist", Entries: []rawEntry{{Title: "One", URL: "https://example.org/one"}, {Title: "Two", URL: "https://example.org/two"}}}}) || len(p.Items) != 2 {
		t.Fatal("nested channel not expanded")
	}
	for _, mode := range []string{"jpg", "srt:en", "txt:de-DE", "240", "ios:best"} {
		if !p.valid(mode) {
			t.Error("invalid channel selection", mode)
		}
	}
	for _, mode := range []string{"txt:all", "ttml:../track", "srt:live_chat", "srt:.*"} {
		if p.valid(mode) {
			t.Error("unsafe caption selection", mode)
		}
	}
}
