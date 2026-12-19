package app

import (
	"database/sql"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strconv"
	"syscall"
	"time"

	"stash/internal/outbound"

	_ "github.com/mattn/go-sqlite3"
)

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
func Run(static fs.FS) {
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
	outbound.StartProxy()
	startTelegram()
	go schedule()
	go pollSubscriptions()
	signal()
	addr := os.Getenv("LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	server := &http.Server{
		Addr: addr, Handler: routes(static),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	log.Fatal(server.ListenAndServe())
}
