package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestPlaylistSelection(t *testing.T) {
	setup(t)
	p := Preview{expires: time.Now().Add(time.Hour)}
	if !playlistPreview("https://example.org/playlist", &p, []rawEntry{
		{Type: "url", Title: "First", URL: "https://8.8.8.8/one?token=example"},
		{Type: "url", Title: "Second", URL: "https://8.8.8.8/two"},
		{Type: "url", Title: "Third", URL: "https://8.8.8.8/three"},
		{Title: "[Private video]", URL: "https://8.8.8.8/private"},
		{Type: "url", Title: "Internal", URL: "http://127.0.0.1/video"},
		{Title: "Bad protocol", URL: "file:///tmp/test"},
	}) {
		t.Fatal("expected playlist")
	}
	encoded, err := json.Marshal(p)
	must(t, err)
	if strings.Contains(string(encoded), "token") || strings.Contains(string(encoded), "8.8.8.8") {
		t.Fatal("preview exposed source URL")
	}
	cache[p.Playlist] = p
	defer delete(cache, p.Playlist)
	body := func(indices string) string {
		return `{"ID":"` + p.Playlist + `","Mode":"mp3","Indices":` + indices + `}`
	}
	for _, indices := range []string{"[]", "[-1]", "[0,3]", "[0,4]", "[0,5]", "[6]"} {
		if request("POST", "/api/playlist", body(indices)).Code != 409 || len(jobs) != 0 {
			t.Fatal("invalid batch admitted", indices)
		}
	}
	if request("POST", "/api/add", `{"URL":"`+p.Playlist+`","Mode":"best"}`).Code != 409 {
		t.Fatal("selection bypassed")
	}
	reserve = 1 << 62
	if request("POST", "/api/playlist", body("[0]")).Code != 409 {
		t.Fatal("reserve ignored")
	}
	reserve = 0
	custom := func(name string) string {
		return strings.Replace(body("[2,0,2]"), `"Indices"`, `"Titles":{"2":"`+name+`"},"Indices"`, 1)
	}
	if request("POST", "/api/playlist", custom("../bad")).Code != 409 || len(jobs) != 0 {
		t.Fatal("invalid edit queued")
	}
	w := request("POST", "/api/playlist", custom("My third clip"))
	if p.Items[2].Title != "Third" {
		t.Fatal("changed cached playlist")
	}
	if w.Code != 200 || len(jobs) != 2 || jobs[0].Title != "First" || jobs[1].Title != "My third clip" || jobs[0].Mode != "mp3" || !strings.Contains(w.Body.String(), `"Skipped":1`) {
		t.Fatalf("unexpected batch %d %s", w.Code, w.Body.String())
	}
	if request("POST", "/api/playlist", body("[0]")).Code != 409 {
		t.Fatal("active duplicate admitted")
	}
	jobs = nil
	restore()
	if len(jobs) != 2 || jobs[1].Title != "My third clip" || jobs[0].Status != "queued" {
		t.Fatal("batch missing after restart")
	}
}
