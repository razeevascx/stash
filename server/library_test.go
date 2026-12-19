package main

import (
	"os"
	"testing"
)

func TestCompletedJobsBecomeLibraryFiles(t *testing.T) {
	setup(t)
	must(t, os.Mkdir("state", 0700))
	must(t, os.WriteFile("media/film.mp4", []byte("film"), 0600))
	must(t, os.WriteFile("state/cover-film", []byte("cover"), 0600))
	source := "https://example.org/video"
	save(&Job{ID: "film", Title: "Film", Source: source, Mode: "best", Status: "complete", File: "film.mp4", Cover: true})
	save(&Job{ID: "missing", Source: "https://example.org/gone", Status: "complete", File: "missing.mp4"})
	save(&Job{ID: "held", Status: "paused"})
	restore()
	if len(jobs) != 1 || jobs[0].ID != "held" {
		t.Fatal("completed jobs left in queue or paused job lost")
	}
	var n int
	must(t, db.QueryRow("SELECT count(*) FROM jobs").Scan(&n))
	if n != 1 {
		t.Fatal("completed records persisted")
	}
	files := library()
	if len(files) != 1 || files[0].Title != "Film" || files[0].Cover != "film" || !existingMedia(source, "best") || existingMedia(source, "jpg") {
		t.Fatal("lost library metadata")
	}
	if request("POST", "/files/"+files[0].ID, "").Code != 200 || existingMedia(source, "best") {
		t.Fatal("deleted media still matched")
	}
	must(t, db.QueryRow("SELECT count(*) FROM media_info").Scan(&n))
	if n != 0 {
		t.Fatal("orphan metadata")
	}
	if _, err := os.Stat("state/cover-film"); !os.IsNotExist(err) {
		t.Fatal("orphan cover")
	}
}
