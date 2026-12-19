package app

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

type File struct {
	ID, Name, Title, Cover string
	Size, Date             int64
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

// Keep listing and individual file requests subject to the same visibility rules.
// For a single ID, avoid stat calls on unrelated files and stop at the match.
func walkMedia(id string, visit func(File)) {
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
		if d.IsDir() || !supported(name) || temporaryName(name) {
			return nil
		}
		rel, err := filepath.Rel(media, path)
		if err != nil {
			return nil
		}
		key := entryKey(rel)
		if id != "" && id != key {
			return nil
		}
		if f, err := d.Info(); err == nil && f.Mode().IsRegular() {
			visit(File{ID: key, Name: rel, Size: f.Size(), Date: f.ModTime().Unix()})
			if id != "" {
				return fs.SkipAll
			}
		}
		return nil
	})
}

const mediaTitles = "SELECT path,coalesce(title,''),coalesce(cover,'') FROM titles FULL OUTER JOIN media_info USING(path)"

func library() []File {
	type metadata struct{ title, cover string }
	details := map[string]metadata{}
	if rows, err := db.Query(mediaTitles); err == nil {
		for rows.Next() {
			var path, title, cover string
			if rows.Scan(&path, &title, &cover) == nil {
				details[path] = metadata{title, cover}
			}
		}
		rows.Close()
	}
	out := []File{}
	walkMedia("", func(f File) {
		m := details[f.Name]
		f.Title, f.Cover = m.title, m.cover
		out = append(out, f)
	})
	return out
}

func findMedia(id string) (File, bool) {
	var match File
	if len(id) == 64 {
		walkMedia(id, func(f File) { match = f })
	}
	return match, match.Name != ""
}

func files(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		mu.Lock()
		defer mu.Unlock()
	}
	f, ok := findMedia(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Method == "POST" || r.URL.Query().Has("save") {
		var path string
		if err := db.QueryRow(mediaTitles+" WHERE path=?", f.Name).Scan(&path, &f.Title, &f.Cover); err != nil && !errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "Could not read file metadata.", 500)
			return
		}
	}
	root, e := os.OpenRoot(media)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	if r.Method == "POST" {
		if err := deleteMedia(root, f); err != nil {
			http.Error(w, "Could not finish deleting file. Check storage.", 409)
		}
		return
	}
	file, e := root.Open(f.Name)
	if e != nil {
		http.NotFound(w, r)
		return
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
}

// Keep image bytes out of the recurring queue snapshot.
// Only the opaque inspection ID is sent to clients. A cancelled browser
// request leaves the cover available for a subsequent queue request.
type artwork struct {
	link  string
	mu    sync.Mutex
	image []byte
}

func (a *artwork) load(ctx context.Context) []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.image == nil && ctx.Err() == nil {
		select {
		case previewSlots <- struct{}{}:
			defer func() { <-previewSlots }()
		case <-ctx.Done():
			return nil
		}
		a.image = previewImage(ctx, a.link, 512000)
	}
	return a.image
}

// Publication can win the race with artwork. Attach only to the original
// queue entry or its published file, never to a cleared or deleted entry.
func (a *artwork) attach(j *Job) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	image := a.load(ctx)
	if image == nil {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	path := filepath.Join("state", "cover-"+j.ID)
	if os.WriteFile(path, image, 0600) != nil {
		return
	}
	if slices.Contains(jobs, j) {
		j.Cover = true
		if save(j) == nil {
			return
		}
		j.Cover = false
	} else if j.Status == "complete" {
		result, err := db.Exec("UPDATE media_info SET cover=? WHERE path=? AND cover='' AND fingerprint=?", j.ID, j.File, mediaKey(j.Source, j.Mode))
		if err == nil {
			if n, _ := result.RowsAffected(); n == 1 {
				libraryRevision.Add(1)
				return
			}
		}
	}
	os.Remove(path)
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
		f, ok := findMedia(id)
		if !ok {
			return errors.New("File unavailable.")
		}
		path = f.Name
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
	if path != "" {
		libraryRevision.Add(1)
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

func temporaryName(lower string) bool {
	return strings.Contains(lower, ".part.") || strings.Contains(lower, ".temp.") || strings.Contains(lower, ".tmp.")
}

func outputTitle(title string) string {
	title = clean(title)
	lower := strings.ToLower(title)
	if strings.HasPrefix(lower, "metube.") || temporaryName(lower) {
		return strings.ReplaceAll(title, ".", "-")
	}
	return title
}

// Record the intent before unlinking. A failed commit can then be repaired
// after restart, including when the file had no title.
func deleteMedia(root *os.Root, f File) error {
	if _, err := db.Exec("INSERT OR REPLACE INTO deletions VALUES(?,?)", f.Name, f.Cover); err != nil {
		return err
	}
	if err := root.Remove(f.Name); err != nil {
		return err
	}
	libraryRevision.Add(1)
	return finishDeletion(f)
}

func finishDeletion(f File) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, query := range []string{"DELETE FROM titles WHERE path=?", "DELETE FROM media_info WHERE path=?", "DELETE FROM deletions WHERE path=?"} {
		if _, err = tx.Exec(query, f.Name); err != nil {
			return err
		}
	}
	if f.Cover != "" {
		if err = os.Remove(filepath.Join("state", "cover-"+f.Cover)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return tx.Commit()
}

func recoverDeletions() error {
	rows, err := db.Query("SELECT path,cover FROM deletions")
	if err != nil {
		return err
	}
	defer rows.Close()
	var files []File
	for rows.Next() {
		var f File
		if err = rows.Scan(&f.Name, &f.Cover); err != nil {
			return err
		}
		files = append(files, f)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, f := range files {
		if _, err = os.Lstat(filepath.Join(media, f.Name)); os.IsNotExist(err) {
			err = finishDeletion(f)
		} else if err == nil {
			_, err = db.Exec("DELETE FROM deletions WHERE path=?", f.Name)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
