package app

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const media = "media"
const stage = "media/.stash"
const low = "Low disk space. Delete files to free space before downloading."

type Job struct {
	DirectMP4                            bool `json:",omitempty"`
	genericUntil                         time.Time
	phaseStart                           time.Time
	inProcessing                         bool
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

func free() int64 {
	var s syscall.Statfs_t
	if syscall.Statfs(media, &s) != nil {
		return -1
	}
	return int64(s.Bavail) * int64(s.Bsize)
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
		if blockedWrites > 0 || len(running) >= workers {
			break
		}
		if j.Status != "queued" {
			continue
		}
		if free() < reserve {
			j.Status = "failed"
			j.Error = low
			waitForStorage(j, func() error { return save(j) })
			notifyTelegram(j)
			os.RemoveAll(filepath.Join(stage, j.ID))
			continue
		}
		next := *j
		next.Status = "downloading"
		next.Speed, next.ETA = 0, 0
		next.Error = ""
		if save(&next) != nil {
			j.Error = storageError
			time.AfterFunc(5*time.Second, signal)
			break
		}
		j.Status, j.Updated, j.Error = next.Status, next.Updated, ""
		ctx, cancel := context.WithCancel(context.Background())
		j.Speed, j.ETA = 0, 0
		j.phaseStart = time.Now()
		j.inProcessing = false
		running[j.ID] = cancel
		go start(ctx, j)
	}
	mu.Unlock()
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

// Caller holds mu.
func (j *Job) temporary() bool { return j.Telegram != nil && j.Telegram.Temporary }
func (j *Job) active() bool {
	return j.Status == "queued" || j.Status == "paused" || running[j.ID] != nil
}

// Batch callers hold mu and add each accepted source to the returned set.
// An empty mode matches every format, as required by Telegram.
func activeSources(mode string) map[string]bool {
	active := make(map[string]bool, len(jobs))
	for _, j := range jobs {
		if mode != "" && (j.temporary() || !sameDownload(j.Mode, mode)) {
			continue
		}
		if j.active() {
			active[j.Source] = true
		}
	}
	return active
}

func sameDownload(a, b string) bool {
	return a == b || (!standalone(a) && !standalone(b))
}

func newJob(now time.Time, index int, source, title, mode string, o DownloadOptions) *Job {
	return &Job{
		ID: rand.Text(), Created: now.Unix(), Submitted: now.UnixNano() + int64(index),
		Source: source, Title: o.title(title), Mode: mode, Options: o, Status: o.initialStatus(),
	}
}

// Publish to the scheduler only after the entire batch is durable. Caller holds mu.
func enqueueBatch(batch []*Job) error {
	if err := persistBatch(batch); err != nil {
		return err
	}
	jobs = append(jobs, batch...)
	signal()
	return nil
}
