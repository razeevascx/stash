package app

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"
)

var db *sql.DB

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

const schema = `CREATE TABLE IF NOT EXISTS jobs(id TEXT PRIMARY KEY,data BLOB);
CREATE TABLE IF NOT EXISTS media_info(path TEXT PRIMARY KEY,fingerprint TEXT NOT NULL,cover TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS media_fingerprint ON media_info(fingerprint);
CREATE TABLE IF NOT EXISTS titles(path TEXT PRIMARY KEY,title TEXT NOT NULL);CREATE TABLE IF NOT EXISTS subscriptions(id TEXT PRIMARY KEY,data BLOB)`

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
