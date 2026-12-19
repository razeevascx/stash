package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	_ "github.com/mattn/go-sqlite3"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed dist
var assets embed.FS

const media = "media"
const stage = "media/.stash"
const low = "Low disk space. Delete files to free space before downloading."

type Job struct {
	Telegram                             *telegramReply `json:",omitempty"`
	password                             string
	Protected                            bool
	Options                              DownloadOptions
	Cover                                bool
	ID, Title, Mode, Status, Error, File string
	Created, Updated, Submitted          int64
	Size, Done, Speed, ETA               float64
	Source                               string `json:",omitempty"`
}
type File struct {
	ID, Name, Title, Cover string
	Size, Date             int64
}

var db *sql.DB
var mu sync.Mutex
var jobs []*Job
var running = map[string]context.CancelFunc{}
var reserve int64
var workers int
var wake = make(chan struct{}, 1)

func signal() {
	select {
	case wake <- struct{}{}:
	default:
	}
}
func writeJob(store interface {
	Exec(string, ...any) (sql.Result, error)
}, j *Job) error {
	j.Updated = time.Now().Unix()
	b, _ := json.Marshal(j)
	_, err := store.Exec("INSERT INTO jobs VALUES(?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data", j.ID, b)
	return err
}
func save(j *Job) {
	if err := writeJob(db, j); err != nil {
		panic("cannot persist queue")
	}
}
func free() int64 {
	var s syscall.Statfs_t
	if syscall.Statfs(media, &s) != nil {
		return -1
	}
	return int64(s.Bavail) * int64(s.Bsize)
}
func restore() {
	rows, err := db.Query("SELECT data FROM jobs ORDER BY json_extract(data,'$.Submitted'), rowid")
	if err != nil {
		panic("cannot read queue")
	}
	defer rows.Close()
	for rows.Next() {
		var b []byte
		j := new(Job)
		if rows.Scan(&b) != nil || json.Unmarshal(b, j) != nil {
			panic("invalid queue")
		}
		jobs = append(jobs, j)
	}
	if rows.Err() != nil {
		panic("queue unavailable")
	}
	for _, j := range jobs {
		if j.Status == "cancelling" {
			j.Status = "cancelled"
			save(j)
		}
		if j.Status == "pausing" {
			j.Status = "paused"
			save(j)
		}
		if j.Status == "paused" || j.Status == "queued" {
			continue
		}
		if j.Status == "downloading" || j.Status == "processing" {
			j.Status = "failed"
			j.Error = "Interrupted by restart. Retry to continue."
			if j.File != "" {
				if f, e := os.Lstat(filepath.Join(media, j.File)); e == nil && f.Mode().IsRegular() && os.SameFile(f, staged(j)) {
					j.Status = "complete"
					j.Error = ""
				}
			}
			save(j)
		}
		if j.Status == "complete" {
			if err := finishJob(j); err != nil {
				panic("cannot finalize recovered file")
			}
		}
		os.RemoveAll(filepath.Join(stage, j.ID))
	}
	jobs = slices.DeleteFunc(jobs, func(j *Job) bool { return j.Status == "complete" })
}
func staged(j *Job) os.FileInfo {
	f, _ := os.Stat(filepath.Join(stage, j.ID, "item"+filepath.Ext(j.File)))
	return f
}
func schedule() {
	for range wake {
		startPending(download)
	}
}
func startPending(start func(context.Context, *Job)) {
	mu.Lock()
	for _, j := range jobs {
		if len(running) >= workers {
			break
		}
		if j.Status != "queued" {
			continue
		}
		if free() < reserve {
			j.Status = "failed"
			j.Error = low
			notifyTelegram(j)
			os.RemoveAll(filepath.Join(stage, j.ID))
			save(j)
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		running[j.ID] = cancel
		j.Status = "downloading"
		save(j)
		go start(ctx, j)
	}
	mu.Unlock()
}

var textCaption = regexp.MustCompile(`\.[A-Za-z0-9_-]{1,40} \[[A-Za-z0-9]{12}\]\.txt$`)

func supported(name string) bool {
	if strings.HasSuffix(name, ".txt") {
		return textCaption.MatchString(name)
	}
	if strings.Contains(filepath.Ext(name), " ") {
		return false
	}
	return strings.Contains(" mp4 mkv webm mov avi flv m4v mpg mpeg ts mp3 m4a opus ogg oga wav aac flac weba 3gp aiff wma wmv jpg jpeg gif avif png webp srt vtt sbv scc dfxp ttml ", " "+strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")+" ")
}

const schema = `CREATE TABLE IF NOT EXISTS jobs(id TEXT PRIMARY KEY,data BLOB);
CREATE TABLE IF NOT EXISTS media_info(path TEXT PRIMARY KEY,fingerprint TEXT NOT NULL,cover TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS media_fingerprint ON media_info(fingerprint);
CREATE TABLE IF NOT EXISTS titles(path TEXT PRIMARY KEY,title TEXT NOT NULL);CREATE TABLE IF NOT EXISTS subscriptions(id TEXT PRIMARY KEY,data BLOB)`

func library() []File {
	titles := map[string]string{}
	covers := map[string]string{}
	if rows, err := db.Query("SELECT path,title,coalesce(cover,'') FROM titles LEFT JOIN media_info USING(path)"); err == nil {
		for rows.Next() {
			var path, title, cover string
			if rows.Scan(&path, &title, &cover) == nil {
				titles[path] = title
				covers[path] = cover
			}
		}
		rows.Close()
	}
	out := []File{}
	filepath.WalkDir(media, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return nil
		}
		name := strings.ToLower(d.Name())
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "metube.") || name == "metube" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !supported(name) || strings.Contains(name, ".part.") || strings.Contains(name, ".temp.") || strings.Contains(name, ".tmp.") {
			return nil
		}
		if f, e := d.Info(); e == nil && f.Mode().IsRegular() {
			rel, _ := filepath.Rel(media, path)
			out = append(out, File{fmt.Sprintf("%x", sha256.Sum256([]byte(rel))), rel, titles[rel], covers[rel], f.Size(), f.ModTime().Unix()})
		}
		return nil
	})
	return out
}
func files(w http.ResponseWriter, r *http.Request) {
	for _, f := range library() {
		if f.ID != r.PathValue("id") {
			continue
		}
		root, e := os.OpenRoot(media)
		if e != nil {
			break
		}
		defer root.Close()
		if r.Method == "POST" {
			mu.Lock()
			defer mu.Unlock()
			if root.Remove(f.Name) != nil {
				http.Error(w, "Could not delete file.", 409)
			} else {
				db.Exec("DELETE FROM titles WHERE path=?", f.Name)
				db.Exec("DELETE FROM media_info WHERE path=?", f.Name)
				if f.Cover != "" {
					os.Remove(filepath.Join("state", "cover-"+f.Cover))
				}
			}
			return
		}
		file, e := root.Open(f.Name)
		if e != nil {
			break
		}
		defer file.Close()
		name := filepath.Base(f.Name)
		if r.URL.Query().Has("save") {
			if f.Title != "" {
				name = f.Title + filepath.Ext(name)
			}
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		}
		typ := mime.TypeByExtension(filepath.Ext(name))
		if typ != "image/jpeg" && typ != "image/png" && typ != "image/webp" && typ != "image/gif" && typ != "image/avif" && !strings.HasPrefix(typ, "video/") && !strings.HasPrefix(typ, "audio/") {
			typ = "application/octet-stream"
		}
		w.Header().Set("Content-Type", typ)
		http.ServeContent(w, r, name, time.Unix(f.Date, 0), file)
		return
	}
	http.NotFound(w, r)
}

// Keep image bytes out of the recurring queue snapshot.
func saveCover(id, thumbnail string) bool {
	_, encoded, ok := strings.Cut(thumbnail, ",")
	if !ok {
		return false
	}
	image, err := base64.StdEncoding.DecodeString(encoded)
	return err == nil && os.WriteFile(filepath.Join("state", "cover-"+id), image, 0600) == nil
}

func cover(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !filepath.IsLocal(id) || filepath.Base(id) != id {
		http.NotFound(w, r)
		return
	}
	image, err := os.ReadFile(filepath.Join("state", "cover-"+id))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(image))
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(image)
}

func events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	var previous [32]byte
	var sent time.Time
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		mu.Lock()
		list := []Job{}
		for _, j := range jobs {
			v := *j
			v.Source = ""
			v.Telegram = nil
			v.password = ""
			list = append(list, v)
		}
		mu.Unlock()
		b, _ := json.Marshal(map[string]any{"jobs": list, "files": library(), "free": free(), "reserve": reserve, "cookies": cookiesConfigured(), "aria": ariaAvailable(), "subscriptions": subscriptions()})
		digest := sha256.Sum256(b)
		if digest != previous || time.Since(sent) >= 15*time.Second {
			previous = digest
			sent = time.Now()
			if _, e := fmt.Fprintf(w, "data: %s\n\n", b); e != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}
func persistBatch(batch []*Job) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, j := range batch {
		if err := writeJob(tx, j); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Called under mu. Commit all state changes before releasing worker slots,
// so the scheduler cannot start a waiting job halfway through a bulk action.
func controlJobs(op, id string, all bool) error {
	if op == "resume" && free() < reserve {
		return errors.New(low)
	}
	var original, changes []*Job
	for _, j := range jobs {
		if !all && j.ID != id {
			continue
		}
		next := *j
		switch op {
		case "pause":
			switch j.Status {
			case "queued":
				next.Status = "paused"
			case "downloading":
				next.Status = "pausing"
			default:
				continue
			}
			next.Speed = 0
			next.ETA = 0
		case "resume":
			if j.Status != "paused" {
				continue
			}
			next.Status = "queued"
		case "cancel":
			switch j.Status {
			case "queued", "paused":
				next.Status = "cancelled"
			case "downloading", "pausing", "processing":
				next.Status = "cancelling"
			default:
				continue
			}
		default:
			return errors.New("Invalid queue action.")
		}
		original = append(original, j)
		changes = append(changes, &next)
	}
	if len(changes) == 0 {
		return errors.New("No eligible downloads. The queue has changed.")
	}
	if err := persistBatch(changes); err != nil {
		return errors.New("Could not update the queue. Check storage and retry.")
	}
	for i, j := range original {
		next := changes[i]
		j.Status, j.Updated = next.Status, next.Updated
		j.Speed, j.ETA = next.Speed, next.ETA
		switch j.Status {
		case "pausing", "cancelling":
			if stop := running[j.ID]; stop != nil {
				stop()
			}
		case "cancelled":
			notifyTelegram(j)
			os.RemoveAll(filepath.Join(stage, j.ID))
		}
	}
	if op == "resume" {
		signal()
	}
	return nil
}

func action(w http.ResponseWriter, r *http.Request) {
	var a struct {
		URL, Mode, ID, Title, Password string
		Subscription                   SubscriptionSettings
		Options                        DownloadOptions
		Indices                        []int
		Titles                         map[int]string
		Confirm                        bool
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
		addPlaylist(w, r, a.ID, a.Mode, a.Indices, a.Titles, a.Options, a.Password, a.Confirm)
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
	var thumbnail string
	if op == "add" {
		p, ok := lookup(a.URL)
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
		thumbnail = p.Thumb
		next = &Job{password: a.Password, Protected: p.protected, Options: a.Options, Source: a.URL, Title: a.Options.title(p.Title), Mode: a.Mode, ID: rand.Text(), Created: time.Now().Unix()}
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
		if j == next || j.Source != next.Source || (j.Mode != next.Mode && (standalone(j.Mode) || standalone(next.Mode))) {
			continue
		}
		if j.Status == "queued" || j.Status == "paused" || running[j.ID] != nil {
			fail("This link is already in the queue.")
			return
		}
	}
	if !a.Confirm && existingMedia(next.Source, next.Mode) {
		fail("Already downloaded. Download another copy?")
		return
	}
	if op == "add" {
		next.Cover = saveCover(next.ID, thumbnail)
		jobs = append(jobs, next)
	} else {
		for i, j := range jobs {
			if j == next {
				jobs = append(append(jobs[:i], jobs[i+1:]...), j)
				break
			}
		}
	}
	next.Submitted = time.Now().UnixNano()
	next.Status = "queued"
	if op == "add" {
		next.Status = next.Options.initialStatus()
	}
	next.Error = ""
	next.File = ""
	next.Done = 0
	next.Size = 0
	next.Speed = 0
	next.ETA = 0
	save(next)
	signal()
}
func setting(key string, n int) int {
	if s := os.Getenv(key); s != "" {
		v, e := strconv.Atoi(s)
		if e != nil || v < 0 {
			log.Fatal("Invalid ", key)
		}
		return v
	}
	return n
}
func main() {
	syscall.Umask(0077)
	reserve = int64(setting("RESERVE_MB", 1024)) << 20
	workers = setting("WORKERS", 4)
	if workers < 1 {
		log.Fatal("Set WORKERS above zero")
	}
	for _, d := range []string{"state", media, stage} {
		if os.MkdirAll(d, 0700) != nil {
			log.Fatal("Storage unavailable")
		}
		if f, e := os.Lstat(d); e != nil || !f.IsDir() {
			log.Fatal("Invalid storage directory")
		}
	}
	if os.Chmod(stage, 0700) != nil {
		log.Fatal("Cannot secure staging")
	}
	var err error
	db, err = sql.Open("sqlite3", "state/stash.db")
	if err != nil {
		log.Fatal("Database unavailable")
	}
	if _, err = db.Exec(schema); err != nil {
		log.Fatal("Database unavailable")
	}
	restore()
	startProxy()
	startTelegram()
	go schedule()
	go pollSubscriptions()
	signal()
	addr := os.Getenv("LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	log.Fatal((&http.Server{Addr: addr, Handler: routes(), ReadHeaderTimeout: 10 * time.Second}).ListenAndServe())
}
func routes() http.Handler {
	m := http.NewServeMux()
	static, _ := fs.Sub(assets, "dist")
	m.Handle("GET /", http.FileServerFS(static))
	m.HandleFunc("GET /events", events)
	m.HandleFunc("GET /api/preview/{id}/{index}", itemPreview)
	m.HandleFunc("GET /api/cover/{id}", cover)
	m.HandleFunc("GET /files/{id}", files)
	m.HandleFunc("POST /files/{id}", files)
	m.HandleFunc("POST /api/cookies", uploadCookies)
	m.HandleFunc("POST /api/remove-cookies", removeCookies)
	m.HandleFunc("POST /api/telegram", telegramSettings)
	m.HandleFunc("POST /api/{op}", action)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		if r.Method == "POST" && r.Header.Get("X-Stash") != "1" {
			http.Error(w, "Forbidden", 403)
			return
		}
		m.ServeHTTP(w, r)
	})
	return http.NewCrossOriginProtection().Handler(handler)
}

// Called with mu held. Keep file paths stable so shared links survive edits.
func renameTitle(id, title string) error {
	if err := validateTitle(title); err != nil {
		return err
	}
	var job *Job
	var path string
	for _, j := range jobs {
		if j.ID == id {
			job = j
			path = j.File
			break
		}
	}
	if job == nil {
		for _, f := range library() {
			if f.ID == id {
				path = f.Name
				break
			}
		}
		if path == "" {
			return errors.New("File unavailable.")
		}
		for _, j := range jobs {
			if j.File == path {
				job = j
				break
			}
		}
	}
	failure := errors.New("Could not save the new name.")
	tx, err := db.Begin()
	if err != nil {
		return failure
	}
	defer tx.Rollback()
	if path != "" {
		if _, err = tx.Exec("INSERT OR REPLACE INTO titles(path,title) VALUES(?,?)", path, title); err != nil {
			return failure
		}
	}
	if job != nil {
		next := *job
		next.Title = title
		if writeJob(tx, &next) != nil {
			return failure
		}
	}
	if tx.Commit() != nil {
		return failure
	}
	if job != nil {
		job.Title = title
	}
	return nil
}

func validateTitle(title string) error {
	if title == "" || clean(title) != title {
		return errors.New("Use a name of up to 170 bytes without path or reserved characters.")
	}
	return nil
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
		u, ok := mediaURL(j.Source)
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
