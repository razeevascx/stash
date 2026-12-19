package app

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"
)

var db *sql.DB

const upsertJob = "INSERT INTO jobs VALUES(?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data"

func encodeJob(j *Job) ([]byte, error) {
	j.Updated = time.Now().Unix()
	return json.Marshal(j)
}

func writeJob(store interface {
	Exec(string, ...any) (sql.Result, error)
}, j *Job) error {
	data, err := encodeJob(j)
	if err != nil {
		return err
	}
	_, err = store.Exec(upsertJob, j.ID, data)
	return err
}

func writeJobs(tx *sql.Tx, batch []*Job) error {
	if len(batch) == 0 {
		return nil
	}
	if len(batch) == 1 {
		return writeJob(tx, batch[0])
	}
	stmt, err := tx.Prepare(upsertJob)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, j := range batch {
		data, err := encodeJob(j)
		if err != nil {
			return err
		}
		if _, err = stmt.Exec(j.ID, data); err != nil {
			return err
		}
	}
	return nil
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
	if err := writeJobs(tx, batch); err != nil {
		return err
	}
	return tx.Commit()
}

func entryKey(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// Replace private settings atomically with owner-only permissions.
func writePrivateFile(path string, data []byte) error {
	name, err := writeTempFile(filepath.Dir(path), ".settings-*", data)
	if err != nil {
		return err
	}
	defer os.Remove(name)
	return os.Rename(name, path)
}

// The caller owns the temporary file after a successful write.
func writeTempFile(dir, pattern string, data []byte) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
