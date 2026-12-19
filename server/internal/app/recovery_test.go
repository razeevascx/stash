package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPartialPublishRecovery(t *testing.T) {
	setup(t)
	j := &Job{ID: rand.Text(), Status: "processing", File: "Film.mp4", Options: DownloadOptions{Split: true}}
	must(t, save(j))
	orphan, paused := rand.Text(), rand.Text()
	must(t, save(&Job{ID: paused, Status: "paused"}))
	for _, id := range []string{j.ID, orphan, paused, "other"} {
		must(t, os.Mkdir(filepath.Join(stage, id), 0700))
	}
	first := filepath.Join(stage, j.ID, "chapter-1.mp4")
	must(t, os.WriteFile(first, nil, 0600))
	must(t, os.WriteFile(filepath.Join(stage, j.ID, "chapter-2.mp4"), nil, 0600))
	must(t, os.Link(first, filepath.Join(media, chapterName(j.File, 0))))
	unrelated := filepath.Join(media, chapterName(j.File, 1))
	must(t, os.WriteFile(unrelated, nil, 0600))
	restore()
	for _, path := range []string{filepath.Join(media, chapterName(j.File, 0)), filepath.Join(stage, orphan)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("leftover", path)
		}
	}
	for _, path := range []string{unrelated, filepath.Join(stage, paused), filepath.Join(stage, "other")} {
		_, err := os.Stat(path)
		must(t, err)
	}
}

func TestFailedDispatch(t *testing.T) {
	setup(t)
	j := &Job{ID: "queued", Status: "queued"}
	jobs = []*Job{j}
	_, err := db.Exec("DROP TABLE jobs")
	must(t, err)
	startPending(func(context.Context, *Job) { t.Error("started without saving") })
	if len(running) != 0 || j.Status != "queued" || j.Error == "" {
		t.Fatal("lost queue state")
	}
}

func TestVisibleTitlesAndDeletionRecovery(t *testing.T) {
	setup(t)
	for _, title := range []string{"metube.show", "Episode.part.1", "A.TMP.B", "item.temp.3"} {
		must(t, os.WriteFile(filepath.Join(media, outputTitle(title)+".mp4"), nil, 0600))
	}
	if len(library()) != 4 {
		t.Fatal("hidden published file")
	}
	f := library()[0]
	must(t, renameTitle(f.ID, "Sample"))
	_, err := db.Exec("CREATE TRIGGER reject BEFORE DELETE ON titles BEGIN SELECT RAISE(ABORT,'full'); END")
	must(t, err)
	if request("POST", "/files/"+f.ID, "").Code == 200 {
		t.Fatal("ignored error")
	}
	_, err = db.Exec("DROP TRIGGER reject")
	must(t, err)
	restore()
	var n int
	must(t, db.QueryRow("SELECT count(*) FROM titles").Scan(&n))
	if n != 0 {
		t.Fatal("stale metadata")
	}
}

func TestIndependentInspections(t *testing.T) {
	setup(t)
	const url = "https://8.8.8.8/video"
	var ids []string
	for _, title := range []string{"first", "second"} {
		w := httptest.NewRecorder()
		sendPreview(w, url, Preview{Title: title, Video: true, expires: time.Now().Add(time.Minute)})
		var p Preview
		must(t, json.Unmarshal(w.Body.Bytes(), &p))
		ids = append(ids, p.Inspection)
		defer delete(cache, p.Inspection)
	}
	body := "{\"Mode\":\"best\",\"Inspection\":\"" + ids[0] + "\",\"URL\":\"" + url + "\"}"
	if request("POST", "/api/add", strings.Replace(body, "video", "other", 1)).Code != 409 {
		t.Fatal("wrong URL accepted")
	}
	if request("POST", "/api/add", body).Code != 200 || jobs[0].Title != "first" {
		t.Fatal("overwritten preview")
	}
}

func TestImportSkipsDuplicatesBeforeLimit(t *testing.T) {
	setup(t)
	source := "https://8.8.8.8/one"
	must(t, os.WriteFile("media/one.mp4", nil, 0600))
	must(t, finishJob(&Job{ID: "one", File: "one.mp4", Source: source, Mode: "best"}))
	p := Preview{Playlist: "list", Video: true, expires: time.Now().Add(time.Minute), Items: []playlistItem{{source: source}, {source: "https://8.8.8.8/two"}, {source: "https://8.8.8.8/three"}}}
	cache[p.Playlist] = p
	defer delete(cache, p.Playlist)
	jobs = []*Job{{Source: p.Items[1].source, Mode: "best", Status: "queued", Telegram: &telegramReply{Temporary: true}}}
	w := request("POST", "/api/playlist", `{"ID":"list","Mode":"best","Indices":[0,1,2],"Options":{"Limit":1},"SkipExisting":true}`)
	if w.Code != 200 || len(jobs) != 2 || jobs[1].Source != p.Items[1].source || !strings.Contains(w.Body.String(), `"Skipped":2`) {
		t.Fatal("wrong import", w.Code, w.Body.String())
	}
}
