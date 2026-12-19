package app

import (
	"os"
	"path/filepath"
)

// Duplicate detection needs equality only. Never keep a completed job's URL.
func mediaKey(source, mode string) string {
	if standalone(mode) {
		source = mode + "\x00" + source
	}
	return entryKey(source)
}
func existingMedia(source, mode string) bool {
	rows, err := db.Query("SELECT path FROM media_info WHERE fingerprint=?", mediaKey(source, mode))
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var path string
		if rows.Scan(&path) == nil && filepath.IsLocal(path) {
			if f, e := os.Lstat(filepath.Join(media, path)); e == nil && f.Mode().IsRegular() {
				return true
			}
		}
	}
	return false
}

// Move only file metadata into the library, atomically dropping the queue row.
// Also runs during recovery for older databases and interrupted publication.
func finishJob(j *Job) error {
	if j.Telegram != nil && j.Telegram.Temporary {
		_, err := db.Exec("DELETE FROM jobs WHERE id=?", j.ID)
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cover := ""
	if j.Cover {
		cover = j.ID
	}
	info, statErr := os.Lstat(filepath.Join(media, j.File))
	if statErr != nil && !os.IsNotExist(statErr) {
		return statErr
	}
	if statErr == nil && info.Mode().IsRegular() && filepath.IsLocal(j.File) {
		if _, err = tx.Exec("INSERT OR REPLACE INTO media_info(path,fingerprint,cover) VALUES(?,?,?)", j.File, mediaKey(j.Source, j.Mode), cover); err != nil {
			return err
		}
		if j.Title != "" {
			if _, err = tx.Exec("INSERT OR IGNORE INTO titles(path,title) VALUES(?,?)", j.File, j.Title); err != nil {
				return err
			}
		}
	}
	if r := j.Telegram; r != nil {
		if _, err = tx.Exec("INSERT OR REPLACE INTO deliveries VALUES(?,?,?,?,?,?)", j.ID, r.Session, r.Message, r.Loading, j.File, j.Title); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("DELETE FROM jobs WHERE id=?", j.ID); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	libraryRevision.Add(1)
	if os.IsNotExist(statErr) && cover != "" {
		os.Remove(filepath.Join("state", "cover-"+cover))
	}
	return nil
}
