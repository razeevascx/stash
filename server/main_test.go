package main

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setup(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	must(t, os.MkdirAll(stage, 0700))
	var err error
	db, err = sql.Open("sqlite3", "test.db")
	must(t, err)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(schema)
	must(t, err)
	jobs = nil
	running = map[string]context.CancelFunc{}
	reserve = 0
	workers = 4
}
func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func request(method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("X-Stash", "1")
	w := httptest.NewRecorder()
	routes().ServeHTTP(w, r)
	return w
}
func TestRecovery(t *testing.T) {
	setup(t)
	for _, j := range []*Job{{ID: "later", Status: "queued", Submitted: 10}, {ID: "first", Status: "queued", Submitted: 5}, {ID: "lost", Status: "downloading"}, {ID: "linked", Status: "processing", File: "film.mp4"}} {
		save(j)
	}
	dir := filepath.Join(stage, "linked")
	must(t, os.Mkdir(dir, 0700))
	src := filepath.Join(dir, "item.mp4")
	must(t, os.WriteFile(src, []byte("movie"), 0600))
	must(t, os.Link(src, "media/film.mp4"))
	restore()
	if len(jobs) != 3 || jobs[0].Status != "failed" || jobs[1].ID != "first" || jobs[2].Status != "queued" {
		t.Fatal("wrong recovery state")
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("orphaned staging")
	}
	if w := request("POST", "/api/clear", `{"ID":"linked"}`); w.Code != 409 || len(library()) != 1 {
		t.Fatal("recovered file must leave the queue")
	}
}
func TestLimit(t *testing.T) {
	setup(t)
	for _, id := range []string{"1", "2", "3", "4", "5"} {
		jobs = append(jobs, &Job{ID: id, Status: "queued"})
	}
	started := make(chan string, 5)
	start := func(ctx context.Context, j *Job) { started <- j.ID }
	startPending(start)
	if len(running) != 4 || jobs[4].Status != "queued" {
		t.Fatal("bad worker bound")
	}
	for range 4 {
		<-started
	}
	running["1"]()
	delete(running, "1")
	jobs[0].Status = "cancelled"
	startPending(start)
	select {
	case id := <-started:
		if id != "5" {
			t.Fatal(id)
		}
	case <-time.After(time.Second):
		t.Fatal("queue stalled")
	}
	for _, stop := range running {
		stop()
	}
}
func TestCancelProcessGroup(t *testing.T) {
	setup(t)
	bin := t.TempDir()
	must(t, os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte("#!/bin/sh\ntouch item.mp4.part\nsleep 60 &\nwait\n"), 0700))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	j := &Job{Status: "downloading", ID: "cancel-test-id"}
	jobs = []*Job{j}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	running[j.ID] = cancel
	done := make(chan struct{})
	go func() { download(ctx, j); close(done) }()
	path := filepath.Join(stage, j.ID, "item.mp4.part")
	for i := 0; i < 200; i++ {
		if _, e := os.Stat(path); e == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	_, e := os.Stat(path)
	must(t, e)
	request("POST", "/api/cancel", `{"ID":"cancel-test-id"}`)
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("cancel timed out")
	}
	if _, e = os.Stat(path); !os.IsNotExist(e) || j.Status != "cancelled" {
		t.Fatal("cancellation failed")
	}
}
func TestFiles(t *testing.T) {
	setup(t)
	for _, name := range []string{"film.mp4", "bad.part.mp4", ".private.mp3", "metube.db", ".stash/item.mp4"} {
		must(t, os.WriteFile(filepath.Join(media, name), []byte("abc"), 0600))
	}
	must(t, os.Symlink("film.mp4", "media/link.mp4"))
	all := library()
	if len(all) != 1 {
		t.Fatal(all)
	}
	path := "/files/" + all[0].ID
	r := httptest.NewRequest("GET", path, nil)
	r.Header.Set("Range", "bytes=1-2")
	w := httptest.NewRecorder()
	routes().ServeHTTP(w, r)
	if w.Code != 206 || w.Body.String() != "bc" {
		t.Fatal("seek failed")
	}
	r = httptest.NewRequest("POST", path, nil)
	r.Header.Set("Origin", "https://other.example")
	r.Header.Set("X-Stash", "1")
	w = httptest.NewRecorder()
	routes().ServeHTTP(w, r)
	if w.Code != 403 || len(library()) != 1 {
		t.Fatal("cross-site delete allowed")
	}
	if request("POST", path, "").Code != 200 || len(library()) != 0 {
		t.Fatal("delete failed")
	}
}
func TestAdmission(t *testing.T) {
	setup(t)
	cache["link"] = Preview{Video: true, expires: time.Now().Add(time.Minute)}
	add := func() int { return request("POST", "/api/add", `{"URL":"link","Mode":"best"}`).Code }
	reserve = 1 << 62
	if add() != 409 || len(jobs) != 0 {
		t.Fatal("ignored reserve")
	}
	reserve = 0
	if add() != 200 || add() != 409 || len(jobs) != 1 {
		t.Fatal("duplicate admitted")
	}
}
func TestNetwork(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "169.254.169.254", "100.64.1.1", "192.168.1.1", "172.16.1.1", "::1", "::ffff:127.0.0.1", "0.0.0.0"} {
		if public(netip.MustParseAddr(ip).Unmap()) {
			t.Fatal(ip)
		}
	}
	if !public(netip.MustParseAddr("8.8.8.8")) {
		t.Fatal("public address rejected")
	}
	for _, s := range []string{"file:///tmp/test", "http://user@example.com", "http://localhost:8080", "https://127.0.0.1"} {
		if validURL(t.Context(), s) {
			t.Fatal("bad URL admitted")
		}
	}
	for _, method := range []string{http.MethodGet, http.MethodConnect} {
		r := httptest.NewRequest(method, "http://127.0.0.1:80/", nil)
		r.Host = "127.0.0.1:80"
		w := httptest.NewRecorder()
		proxy(w, r)
		if w.Code < 400 {
			t.Fatal("internal connection allowed")
		}
	}
}

func TestPauseResume(t *testing.T) {
	setup(t)
	workers = 1
	bin := t.TempDir()
	// On the second invocation, finish only if the saved transfer is still present.
	script := `#!/bin/sh
set -e
if test -f item.mp4.part; then
  test "$(cat item.mp4.part)" = first
  printf second >> item.mp4.part
  mv item.mp4.part item.mp4
  echo 'FILE "item.mp4"'
else
  printf first > item.mp4.part
  echo 'D 5 11 11 7 1'
  sleep 60
fi
`
	must(t, os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(script), 0700))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	const id = "pause-test-job"
	const body = `{"ID":"pause-test-job"}`
	j := &Job{ID: id, Status: "queued", Source: "test", Mode: "best", Title: "Clip"}
	jobs = []*Job{j}
	run := func() chan struct{} {
		finished := make(chan struct{})
		startPending(func(ctx context.Context, j *Job) { download(ctx, j); close(finished) })
		return finished
	}
	wait := func(ch chan struct{}) {
		select {
		case <-ch:
		case <-time.After(4 * time.Second):
			t.Fatal("worker did not exit")
		}
	}
	finished := run()
	for range 300 {
		mu.Lock()
		ready := j.Done == 5
		mu.Unlock()
		if ready {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	request("POST", "/api/pause", body)
	wait(finished)
	if j.Status != "paused" || len(running) != 0 || len(library()) != 0 || j.Done != 5 {
		t.Fatalf("pause failed: %s", j.Status)
	}
	jobs = nil
	restore()
	if len(jobs) != 1 || jobs[0].Status != "paused" || jobs[0].Done != 5 {
		t.Fatal("lost paused progress")
	}
	if request("POST", "/api/clear", body).Code != 409 {
		t.Fatal("cleared paused job")
	}
	reserve = 1 << 62
	if request("POST", "/api/resume", body).Code != 409 || jobs[0].Status != "paused" {
		t.Fatal("reserve ignored")
	}
	reserve = 0
	if request("POST", "/api/resume", body).Code != 200 {
		t.Fatal("resume rejected")
	}
	wait(run())
	if len(jobs) != 0 || len(library()) != 1 || !existingMedia("test", "best") {
		t.Fatal("resume failed")
	}
	b, e := os.ReadFile(filepath.Join(media, library()[0].Name))
	must(t, e)
	if string(b) != "firstsecond" {
		t.Fatal("checkpoint lost")
	}
}

func TestPausedQueueAndCancel(t *testing.T) {
	setup(t)
	workers = 1
	jobs = []*Job{{ID: "first", Status: "queued"}, {ID: "second", Status: "queued"}}
	const body = `{"ID":"first"}`
	dir := filepath.Join(stage, "first")
	must(t, os.Mkdir(dir, 0700))
	must(t, os.WriteFile(filepath.Join(dir, "item.mp4.part"), []byte("bytes"), 0600))
	request("POST", "/api/pause", body)
	startPending(func(context.Context, *Job) {})
	if running["second"] == nil || jobs[0].Status != "paused" {
		t.Fatal("paused job consumed slot")
	}
	running["second"]()
	request("POST", "/api/cancel", body)
	if _, err := os.Stat(dir); !os.IsNotExist(err) || jobs[0].Status != "cancelled" {
		t.Fatal("paused transfer not removed")
	}
}

func TestJobCover(t *testing.T) {
	setup(t)
	must(t, os.Mkdir("state", 0700))
	cache["cover-test"] = Preview{Video: true, Title: "Clip", Thumb: "data:image/png;base64,iVBORw0KGgo=", expires: time.Now().Add(time.Minute)}
	defer delete(cache, "cover-test")
	if request("POST", "/api/add", `{"URL":"cover-test","Mode":"best"}`).Code != 200 {
		t.Fatal("add failed")
	}
	jobs = nil
	restore()
	j := jobs[0]
	path := "/api/cover/" + j.ID
	w := request("GET", path, "")
	if !j.Cover || w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
		t.Fatal("cover unavailable")
	}
	j.Status = "complete"
	j.File = "clip.mp4"
	must(t, os.WriteFile(filepath.Join(media, j.File), []byte("clip"), 0600))
	if request("POST", "/api/clear", `{"ID":"`+j.ID+`"}`).Code != 200 || request("GET", path, "").Code != 404 || len(library()) != 1 {
		t.Fatal("cover cleanup failed")
	}
}

func TestPlaylistInErrorText(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"ERROR: private playlist, sign in", "private"},
		{"ERROR: unsupported URL ending in /playlist", "Unsupported"},
		{"ERROR: unable to download HLS playlist", "unavailable"},
		{"ERROR: no space left while fetching playlist", low},
	} {
		if got := summary(tc.raw); !strings.Contains(got, tc.want) {
			t.Errorf("expected %q, got %q", tc.want, got)
		}
	}
}

func TestBulkQueueControls(t *testing.T) {
	setup(t)
	for _, status := range []string{"queued", "downloading", "processing", "paused", "complete", "failed", "cancelled"} {
		jobs = append(jobs, &Job{ID: status, Status: status})
	}
	transfer, stop := context.WithCancel(t.Context())
	defer stop()
	processing, stopProcessing := context.WithCancel(t.Context())
	defer stopProcessing()
	running["downloading"] = stop
	running["processing"] = stopProcessing
	dir := filepath.Join(stage, "paused")
	must(t, os.Mkdir(dir, 0700))
	must(t, os.WriteFile(filepath.Join(dir, "item.mp4.part"), []byte("partial"), 0600))
	if request("POST", "/api/pause-all", "{}").Code != 200 || transfer.Err() == nil || processing.Err() != nil || jobs[0].Status != "paused" || jobs[1].Status != "pausing" || jobs[3].Status != "paused" {
		t.Fatal("pause all affected wrong jobs")
	}
	reserve = 1 << 62
	if request("POST", "/api/resume-all", "{}").Code != 409 || jobs[0].Status != "paused" {
		t.Fatal("resume bypassed disk reserve")
	}
	reserve = 0
	if request("POST", "/api/resume-all", "{}").Code != 200 || jobs[0].Status != "queued" || jobs[3].Status != "queued" {
		t.Fatal("resume failed")
	}
	if request("POST", "/api/cancel-all", "{}").Code != 409 || processing.Err() != nil {
		t.Fatal("cancel must require confirmation")
	}
	if request("POST", "/api/cancel-all", `{"Confirm":true}`).Code != 200 || processing.Err() == nil {
		t.Fatal("processing was not stopped")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("partial file left behind")
	}
	for i, status := range []string{"cancelled", "cancelling", "cancelling", "cancelled", "complete", "failed", "cancelled"} {
		if jobs[i].Status != status {
			t.Fatalf("job %d expected %s got %s", i, status, jobs[i].Status)
		}
	}
}

func TestDownloadOptions(t *testing.T) {
	manual := tracks{"en": {{Name: "English"}}, "live_chat": {{}}}
	automatic := tracks{"en": {{}}, "de-DE": {{}}, "../invalid": {{}}, "all": {{}}}
	p := Preview{Video: true, Audio: true, HasThumbnail: true, Heights: []int{720}, Captions: captionChoices(manual, automatic)}
	if len(p.Captions) != 2 || p.Captions[0].Auto || !p.Captions[1].Auto {
		t.Fatal(p.Captions)
	}
	for _, mode := range []string{"mp4:best", "mkv:720", "audio", "m4a", "flac", "opus", "mp3", "wav", "jpg", "png", "srt:en", "vtt:de-DE"} {
		if !p.valid(mode) || (Preview{}).valid(mode) {
			t.Fatal(mode)
		}
		if standalone(mode) != strings.Contains(strings.Join(format(mode), " "), "--skip-download") {
			t.Fatal(mode)
		}
	}
	for _, mode := range []string{"jpg:best", "srt:all", "vtt:.*", "srt:fr", "mkv:1080", "mp4:audio", "mkv:mp4:best", "srt:../invalid"} {
		if p.valid(mode) {
			t.Fatal(mode)
		}
	}
}
func TestSeparateDownloads(t *testing.T) {
	setup(t)
	cache["separate"] = Preview{Title: "Clip", Video: true, HasThumbnail: true, Captions: []Caption{{Code: "en"}}, expires: time.Now().Add(time.Minute)}
	defer delete(cache, "separate")
	for _, mode := range []string{"best", "jpg", "srt:en"} {
		add := func() int { return request("POST", "/api/add", `{"URL":"separate","Mode":"`+mode+`"}`).Code }
		if add() != 200 || add() != 409 {
			t.Fatal(mode)
		}
	}
}

func TestRenameTitle(t *testing.T) {
	setup(t)
	j := &Job{ID: "job", Title: "Original", Status: "queued"}
	jobs = []*Job{j}
	rename := func(id, title string) int {
		return request("POST", "/api/rename", `{"ID":"`+id+`","Title":"`+title+`"}`).Code
	}
	if rename(j.ID, "Queued") != 200 || j.Title != "Queued" || rename(j.ID, "../bad") != 409 {
		t.Fatal("queue rename")
	}
	j.Status = "complete"
	j.File = "movie.mp4"
	must(t, os.WriteFile(filepath.Join(media, j.File), []byte("video"), 0600))
	id := library()[0].ID
	if rename(id, "Library") != 200 || j.Title != "Library" || rename(j.ID, "History") != 200 || library()[0].Title != "History" {
		t.Fatal("linked rename")
	}
	if request("POST", "/api/clear", `{"ID":"job"}`).Code != 200 || library()[0].Title != "History" {
		t.Fatal("clearing history lost title")
	}
	w := request("GET", "/files/"+id+"?save", "")
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Disposition"), "History.mp4") {
		t.Fatal(w.Header())
	}
}

func TestPreviewTitle(t *testing.T) {
	setup(t)
	cache["pretitle"] = Preview{Title: "Default", Video: true, expires: time.Now().Add(time.Minute)}
	defer delete(cache, "pretitle")
	add := func(title string) int {
		return request("POST", "/api/add", `{"URL":"pretitle","Mode":"best","Title":"`+title+`"}`).Code
	}
	if add("../bad") != 409 || add("My clip") != 200 || jobs[0].Title != "My clip" || cache["pretitle"].Title != "Default" {
		t.Fatal("preview title override")
	}
}

func TestAdvancedOptions(t *testing.T) {
	p := Preview{Video: true, Audio: true, Captions: []Caption{{Code: "en"}}}
	o := DownloadOptions{Metadata: true, Chapters: true, Artwork: true, Subtitle: "en", Rate: "2M"}
	if !o.valid(p, "mp4:best") || o.valid(p, "mp3") || o.valid(p, "jpg") {
		t.Fatal("incompatible options")
	}
	args := strings.Join(o.args("mp4:best"), " ")
	for _, flag := range []string{"--limit-rate 2M", "--embed-thumbnail", "--embed-subs", "--write-subs", "--write-auto-subs", "--sub-langs ^en$", "--embed-metadata", "--no-embed-info-json", "--embed-chapters"} {
		if !strings.Contains(args, flag) {
			t.Fatal(flag)
		}
	}
	o.Subtitle = ".*"
	if o.valid(p, "mp4:best") {
		t.Fatal("unavailable subtitles")
	}
	if (DownloadOptions{Rate: "invalid"}).valid(p, "best") {
		t.Fatal("invalid rate")
	}
}
