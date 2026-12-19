package app

import (
	"slices"
	"time"
)

// Protected by mu. Accumulate worker time, including simultaneous jobs.
// The downloader reports PROCESS after transfer and before postprocessing.
var downloadTime, processingTime time.Duration

func (j *Job) recordPhase(now time.Time) {
	if j.phaseStart.IsZero() {
		return
	}
	if j.inProcessing {
		processingTime += now.Sub(j.phaseStart)
	} else {
		downloadTime += now.Sub(j.phaseStart)
	}
	j.phaseStart = time.Time{}
}

func (j *Job) processing() {
	if !j.inProcessing {
		now := time.Now()
		j.recordPhase(now)
		j.phaseStart = now
		j.inProcessing = true
	}
	j.Status = "processing"
}

type performanceStats struct {
	Engines                             []string
	Workers, Active, Queued, Inspecting int
	InspectMS, DownloadMS, ProcessMS    int64
	Speed                               float64
}

func performance(now time.Time) performanceStats {
	p := performanceStats{Workers: workers, Active: len(running), Inspecting: len(inspection), InspectMS: inspectionTime.Load()}
	down, post := downloadTime, processingTime
	for _, j := range jobs {
		if j.Status == "queued" || j.Status == "downloading" || j.Status == "processing" {
			engine := "native"
			if j.Mode == "gallery" {
				engine = "gallery-dl"
			}
			if !slices.Contains(p.Engines, engine) {
				p.Engines = append(p.Engines, engine)
			}
		}
		if j.Status == "queued" {
			p.Queued++
		}
		if j.Status == "downloading" {
			p.Speed += j.Speed
		}
		if j.phaseStart.IsZero() {
			continue
		}
		if j.inProcessing {
			post += now.Sub(j.phaseStart)
		} else {
			down += now.Sub(j.phaseStart)
		}
	}
	p.DownloadMS = down.Milliseconds()
	p.ProcessMS = post.Milliseconds()
	return p
}
