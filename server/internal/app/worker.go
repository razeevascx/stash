package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"stash/internal/outbound"
)

type Caption struct {
	Code, Name string
	Auto       bool
}
type tracks map[string][]struct{ Name string }

var languageCode = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,39}$`)

func captionChoices(manual, automatic tracks) []Caption {
	var result []Caption
	for i, source := range []tracks{manual, automatic} {
		for code, variants := range source {
			if len(variants) == 0 || code == "live_chat" || code == "all" || !languageCode.MatchString(code) || (i == 1 && len(manual[code]) > 0) {
				continue
			}
			name := variants[0].Name
			if name == "" {
				name = code
			}
			result = append(result, Caption{code, clean(name), i == 1})
		}
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Auto != b.Auto {
			return !a.Auto
		}
		return a.Code < b.Code
	})
	return result
}

type Preview struct {
	art                  *artwork
	direct               bool
	genericUntil         time.Time
	reuseUntil           time.Time
	automatic            map[string]bool
	Inspection           string `json:",omitempty"`
	Gallery, Truncated   bool
	parent               string
	protected            bool
	cookies              bool
	Captions             []Caption
	HasThumbnail         bool
	Playlist             string         `json:",omitempty"`
	Items                []playlistItem `json:",omitempty"`
	Title, Source, Thumb string
	Duration, Size       float64
	Estimates            map[string]float64
	Heights              []int
	Audio, Video         bool
	expires              time.Time
}

var cache = map[string]Preview{}
var cacheMu sync.Mutex
var inspectionTime atomic.Int64
var inspection = make(chan bool, 2)

// Allow short bursts (including three-file batches) without starting more
// processes than the host can handle.
var admission = make(chan struct{}, 5)
var pendingPreviews = make(map[string]chan struct{})

func lookup(s string) (Preview, bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	p, ok := cache[s]
	// Older clients send only a URL. Accept it only when unambiguous.
	if !ok && strings.Contains(s, "://") {
		for _, v := range cache {
			if v.Inspection != "" && v.parent == s && time.Now().Before(v.expires) {
				if ok {
					return Preview{}, false
				}
				p, ok = v, true
			}
		}
	}
	return p, ok && time.Now().Before(p.expires)
}
func (p Preview) valid(m string) bool {
	if p.Gallery || m == "gallery" {
		return p.Gallery && m == "gallery"
	}
	kind, option, paired := strings.Cut(m, ":")
	if paired {
		switch kind {
		case "srt", "vtt", "txt", "ttml", "sbv", "dfxp", "scc":
			if p.Playlist != "" {
				return languageCode.MatchString(option) && option != "live_chat" && option != "all"
			}
			return slices.ContainsFunc(p.Captions, func(c Caption) bool { return c.Code == option })
		case "mp4", "mkv", "ios":
			m = option
		default:
			return false
		}
	} else if m == "jpg" || m == "png" {
		return p.HasThumbnail
	} else if slices.Contains([]string{"audio", "mp3", "m4a", "opus", "flac", "wav"}, m) {
		return p.Audio
	}
	if m == "best" || m == "worst" {
		return p.Video
	}
	for _, h := range p.Heights {
		if m == strconv.Itoa(h) {
			return p.Video
		}
	}
	return false
}
func tool(ctx context.Context, args ...string) *exec.Cmd {
	args = append([]string{"--ignore-config", "--no-plugin-dirs", "--no-cache-dir", "--no-playlist", "--proxy", "http://" + outbound.ProxyAddr, "--socket-timeout", "20", "--retries", "2", "--no-warnings", "--downloader", "native"}, args...)
	cmd := downloader(ctx, "yt-dlp", args...)
	processGroup(cmd)
	return cmd
}
func processGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
}
func previewImage(ctx context.Context, s string, limit int64) []byte {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if !outbound.ValidURL(ctx, s) {
		return nil
	}
	c := http.Client{Transport: outbound.Transport, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 4 || !outbound.ValidURL(ctx, r.URL.String()) {
			return outbound.ErrBlocked
		}
		return nil
	}}
	r, _ := http.NewRequestWithContext(ctx, "GET", s, nil)
	res, e := c.Do(r)
	if e != nil {
		return nil
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if e != nil || int64(len(b)) > limit || res.StatusCode != http.StatusOK {
		return nil
	}
	switch typ := http.DetectContentType(b); typ {
	case "image/jpeg", "image/webp", "image/png", "image/gif":
		return b
	}
	return nil
}

type limited struct{ buf bytes.Buffer }

func (l *limited) String() string { return l.buf.String() }

func (l *limited) Write(b []byte) (int, error) {
	n := len(b)
	if left := 8192 - l.buf.Len(); left > 0 {
		l.buf.Write(b[:min(left, len(b))])
	}
	return n, nil
}
func summary(s string) string {
	s = strings.ToLower(s)
	switch {
	case strings.Contains(s, "private") || strings.Contains(s, "sign in"):
		return "This media is private or requires sign-in."
	case strings.Contains(s, "unsupported"):
		return "Unsupported site. Try a direct media link."
	case strings.Contains(s, "no space"):
		return low
	}
	return "Media unavailable. Check the link or try again later."
}
func inspect(w http.ResponseWriter, r *http.Request, s, password string, cookies, gallery bool) {
	if password == "" && !cookies && !gallery {
		// Only anonymous single-video previews are reusable. Waiters retry
		// if the first client disconnects before its inspection completes.
		for {
			cacheMu.Lock()
			now := time.Now()
			for _, p := range cache {
				if p.parent == s && p.Inspection != "" && now.Before(p.reuseUntil) && now.Before(p.expires) {
					cacheMu.Unlock()
					json.NewEncoder(w).Encode(p)
					return
				}
			}
			done := pendingPreviews[s]
			if done == nil {
				done = make(chan struct{})
				pendingPreviews[s] = done
				cacheMu.Unlock()
				defer func(key string) {
					cacheMu.Lock()
					delete(pendingPreviews, key)
					close(done)
					cacheMu.Unlock()
				}(s)
				break
			}
			cacheMu.Unlock()
			select {
			case <-done:
			case <-r.Context().Done():
				return
			}
		}
	}
	p, msg := inspectSource(r.Context(), s, password, cookies, gallery, true)
	if msg != "" {
		http.Error(w, msg, 400)
		return
	}
	if p.Playlist != "" {
		s = p.Playlist
	} else if password == "" && !cookies && !gallery && !p.Gallery {
		p.reuseUntil = time.Now().Add(time.Minute)
		if !p.genericUntil.IsZero() {
			p.reuseUntil = p.genericUntil
		}
	}
	sendPreview(w, s, p)
}

func inspectSource(parent context.Context, s, password string, cookies, gallery, thumbnail bool) (Preview, string) {
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()

	select {
	case admission <- struct{}{}:
		defer func() { <-admission }()
	default:
		return Preview{}, "Busy inspecting links. Try again shortly."
	}
	if !outbound.ValidURL(ctx, s) {
		return Preview{}, outbound.Denied
	}
	select {
	case inspection <- true:
		started := time.Now()
		defer func() { inspectionTime.Add(time.Since(started).Milliseconds()); <-inspection }()
	case <-ctx.Done():
		return Preview{}, "Inspection cancelled or timed out."
	}
	var info sourceInfo
	var videoError string
	useGallery := gallery || galleryExtension(s) != "" || pinterestBoard(s) || tiktokPhoto(s)
	if !useGallery {
		if !cookies && password == "" {
			if p, ok := probeMP4(ctx, s); ok {
				return p, ""
			}
		}
		videoError = readSource(ctx, s, password, cookies, &info)
		if videoError != "" && (ctx.Err() != nil || password != "") {
			return Preview{}, videoError
		}
	}
	if useGallery || videoError != "" {
		p, msg := inspectGallery(ctx, s, cookies, gallery)
		if msg != "" {
			if videoError != "" && !pinterestPin(s) {
				msg = videoError
			}
			return Preview{}, msg
		}
		if thumbnail {
			p.art = &artwork{link: p.Items[0].source}
		}
		return p, ""
	}
	p := Preview{Title: clean(info.Title), Source: info.Extractor, Duration: info.Duration, Size: info.Filesize, Heights: []int{}, expires: time.Now().Add(30 * time.Minute)}
	if p.Size == 0 {
		p.Size = info.Filesize_approx
	}
	if p.Source == "" || p.Source == "generic" {
		u, _ := url.Parse(s)
		p.Source = u.Hostname()
	}
	p.Estimates = map[string]float64{}
	heights := map[int]bool{}
	separate := map[int]bool{}
	// yt-dlp orders formats from worst to best.

	for _, f := range info.Formats {
		n := f.Filesize
		if n == 0 {
			n = f.Filesize_approx
		}
		if f.Vcodec == "none" && f.Acodec != "none" {
			p.Estimates["audio"] = n
		}
		if f.Vcodec != "none" {
			p.Video = true
			if f.Height > 0 && f.Height <= 2160 {
				heights[f.Height] = true
				p.Estimates[strconv.Itoa(f.Height)] = n
				separate[f.Height] = f.Acodec == "none"
			}
		}
		if f.Acodec != "none" {
			p.Audio = true
		}
	}
	if len(info.Formats) == 0 {
		p.Video = info.Vcodec != "none"
		p.Audio = info.Acodec != "none"
	}
	for h := range heights {
		p.Heights = append(p.Heights, h)
		key := strconv.Itoa(h)
		if separate[h] && p.Audio {
			if p.Estimates["audio"] > 0 && p.Estimates[key] > 0 {
				p.Estimates[key] += p.Estimates["audio"]
			} else {
				delete(p.Estimates, key)
			}
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(p.Heights)))
	p.Estimates["best"] = p.Size
	if !p.Video && p.Estimates["audio"] == 0 {
		p.Estimates["audio"] = p.Size
	}
	p.parent = s
	p.protected = password != ""
	p.cookies = cookies
	if info.Type == "playlist" || info.Type == "multi_video" {
		if !playlistPreview(s, &p, info.Entries) {
			return Preview{}, "No accessible videos were found in this playlist."
		}

	}
	if p.Playlist == "" {
		if !cookies && password == "" && info.anonymousMP4(s) {
			p.direct = info.directMP4(s)
			p.genericUntil = time.Now().Add(time.Minute)
		}
		p.HasThumbnail = info.Thumbnail != ""
		p.Captions = captionChoices(info.Subtitles, info.Automatic)
		if len(p.Captions) > 0 {
			p.automatic = make(map[string]bool)
			for _, c := range p.Captions {
				p.automatic[c.Code] = len(info.Automatic[c.Code]) > 0
			}
		}
	}
	if thumbnail && info.Thumbnail != "" {
		p.art = &artwork{link: info.Thumbnail}
	}
	return p, ""
}
func sendPreview(w http.ResponseWriter, s string, p Preview) {
	cacheMu.Lock()
	if len(cache) >= 64 {
		for k := range cache {
			delete(cache, k)
			break
		}
	}
	if p.Playlist == "" {
		p.Inspection = rand.Text()
		p.parent = s
		s = p.Inspection
	}
	if p.art != nil {
		p.Thumb = "api/preview/" + s + "/cover"
	}
	cache[s] = p
	cacheMu.Unlock()
	json.NewEncoder(w).Encode(p)
}
func clean(s string) string {
	if strings.Contains(s, "://") || strings.Contains(s, "?") && strings.Contains(s, "=") {
		return "Media"
	}
	r := []rune(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || strings.ContainsRune("/\\:*?<>|\"", c) {
			return '-'
		}
		return c
	}, s))
	if len(r) > 170 {
		r = r[:170]
	}
	for len(string(r)) > 170 {
		r = r[:len(r)-1]
	}
	if v := strings.Trim(string(r), " ."); v != "" {
		return v
	}
	return "Media"
}

type DownloadOptions struct {
	Codec, CaptionSource               string
	Bitrate                            int
	ImageFormat                        string
	ImageSize                          int
	Folder, Prefix, Start, End, Preset string
	Limit                              int
	Paused, Split, Sponsor, Cookies    bool
	Metadata, Chapters, Artwork        bool
	Subtitle, Rate                     string
}

func (o DownloadOptions) valid(p Preview, mode string) bool {
	if !o.validEncoding(mode) || o.outputError(mode, p.Duration) != nil || o.Cookies != p.cookies {
		return false
	}
	if !slices.Contains([]string{"", "500K", "1M", "2M", "5M", "10M"}, o.Rate) {
		return false
	}
	if o.ImageFormat != "" || o.ImageSize != 0 {
		if mode != "gallery" || !slices.Contains([]string{"jpg", "png"}, o.ImageFormat) || !slices.Contains([]int{0, 480, 720, 1080, 2160}, o.ImageSize) {
			return false
		}
	}
	if standalone(mode) || mode == "gallery" {
		return !o.Metadata && !o.Chapters && !o.Artwork && o.Subtitle == ""
	}
	if o.Artwork && !(strings.HasPrefix(mode, "ios:") || strings.HasPrefix(mode, "mp4:") || strings.HasPrefix(mode, "mkv:") || slices.Contains([]string{"mp3", "m4a", "flac", "opus"}, mode)) {
		return false
	}
	if o.Subtitle != "" && (!p.valid("srt:"+o.Subtitle) || !p.valid(mode) || slices.Contains([]string{"audio", "mp3", "m4a", "flac", "opus", "wav"}, mode)) {
		return false
	}
	return true
}

// Set parallelism once when launching yt-dlp. Its fragment flag only
// affects segmented streams. Parallel requests can multiply rate limits.
func (o DownloadOptions) fragmentCount(mode string, active int) int {
	if o.Rate != "" || standalone(mode) || mode == "gallery" {
		return 1
	}
	return max(1, 4/max(1, active))
}

func (o DownloadOptions) args(mode string) []string {
	args := format(mode)
	if o.Codec != "" {
		args[len(args)-1] = videoSelector(mode, o.Codec)
	}
	if o.Bitrate != 0 {
		args = append(args, "--audio-quality", strconv.Itoa(o.Bitrate)+"K")
	}
	if o.Sponsor {
		args = append(args, "--sponsorblock-remove", "sponsor")
	}
	if o.Split {
		args = append(args, "--split-chapters", "-o", "chapter:chapter-%(section_number)05d.%(ext)s")
	}
	switch o.Preset {
	case "compatible":
		args = append(args, "-S", "vcodec:h264,acodec:aac")
	case "efficient":
		args = append(args, "-S", "+size,+br")
	case "quality":
		args = append(args, "-S", "res,fps,br,asr")
	}
	if o.Rate != "" {
		args = append(args, "--limit-rate", o.Rate)
	}
	if o.Metadata {
		args = append(args, "--embed-metadata", "--no-embed-info-json")
	}
	if o.Chapters {
		args = append(args, "--embed-chapters")
	} else if o.Metadata {
		args = append(args, "--no-embed-chapters")
	}
	if o.Artwork {
		args = append(args, "--embed-thumbnail")
	}
	if o.Subtitle != "" {
		args = append(args, "--embed-subs", "--write-subs", "--write-auto-subs", "--sub-langs", "^"+o.Subtitle+"$", "--sub-format", "vtt/srt/best")
	}
	switch o.CaptionSource {
	case "manual":
		args = append(args, "--no-write-auto-subs")
	case "auto":
		args = append(args, "--no-write-subs")
	}
	return args
}

func format(mode string) []string {
	kind, option, _ := strings.Cut(mode, ":")
	var args []string
	switch kind {
	case "jpg", "png":
		return []string{"--skip-download", "--write-thumbnail", "--convert-thumbnails", kind}
	case "srt", "vtt", "txt", "ttml", "sbv", "dfxp", "scc":
		if kind == "txt" {
			kind = "srt"
		}
		args = []string{"--skip-download", "--write-subs", "--write-auto-subs", "--sub-langs", "^" + option + "$", "--sub-format", kind}
		if kind == "vtt" || kind == "srt" {
			args[len(args)-1] += "/vtt/best"
			args = append(args, "--convert-subs", kind)
		}
		return args
	case "mp3", "m4a", "opus", "wav", "flac":
		return []string{"-f", "ba/b", "-x", "--audio-format", kind}
	case "audio":
		return []string{"-f", "ba/b", "-x"}
	case "mp4", "mkv", "ios":
		if kind == "ios" {
			kind = "mp4"
		}
		args = []string{"--merge-output-format", kind, "--remux-video", kind}
		if kind == "mp4" {
			args = append(args, "-S", "vcodec:h264,lang,quality,res,fps,hdr:12,acodec:aac")
		}
	}
	return append(args, "-f", videoSelector(mode, ""))
}
func standalone(mode string) bool {
	kind, _, _ := strings.Cut(mode, ":")
	return kind == "jpg" || kind == "png" || captionFormat(kind)
}
func download(ctx context.Context, j *Job) {
	dir, _ := filepath.Abs(filepath.Join(stage, j.ID))
	temporary := j.Telegram != nil && j.Telegram.Temporary
	message := "Download failed. Check storage and retry."
	defer func() {
		mu.Lock()
		defer mu.Unlock()
		j.recordPhase(time.Now())
		if message == "" {
			j.Status = "complete"
			j.password = ""
		} else if j.Status == "pausing" {
			j.Status = "paused"
			message = ""
		} else if ctx.Err() != nil {
			j.Status = "cancelled"
			message = ""
		} else {
			j.Status = "failed"
			if free() < reserve {
				message = low
			}
		}
		j.Error = message
		if j.Status == "complete" {
			waitForStorage(j, func() error { return finishJob(j) })
			jobs = slices.DeleteFunc(jobs, func(candidate *Job) bool { return candidate == j })
		} else {
			waitForStorage(j, func() error { return save(j) })
		}
		if j.Status != "paused" {
			if j.Status != "complete" || !temporary {
				notifyTelegram(j)
			}
			os.RemoveAll(dir)
		}
		running[j.ID]()
		delete(running, j.ID)
		signal()
	}()
	mkdirErr := os.Mkdir(dir, 0700)
	if os.IsExist(mkdirErr) {
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			return
		}
		// Keep transfer checkpoints, never reuse a possibly interrupted FFmpeg output.
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		// Older segmented HTTP downloads may have sparse partial files.
		// Never resume those by byte length after switching engines.
		for _, entry := range entries {
			if base, ok := strings.CutSuffix(entry.Name(), ".aria2"); ok && strings.HasSuffix(base, ".part") {
				if err := os.Remove(filepath.Join(dir, base)); err != nil && !os.IsNotExist(err) {
					return
				}
			}
		}
		for _, entry := range entries {
			name := entry.Name()
			if !entry.Type().IsRegular() {
				return
			}
			if name != ".version" && !strings.HasSuffix(name, ".part") && !strings.HasSuffix(name, ".ytdl") {
				if os.Remove(filepath.Join(dir, name)) != nil {
					return
				}
			}
		}
	} else if mkdirErr != nil {
		return
	}
	resuming := false
	var version directVersion
	var directInput []byte
	var name string
	if mkdirErr == nil {
		ok, err := j.transferNative(ctx, dir)
		if err != nil || ctx.Err() != nil {
			message = "Direct MP4 transfer failed. Retry to inspect the source again."
			return
		}
		if ok {
			name = "item.mp4"
		}
	}
	if name == "" && j.DirectMP4 && j.Mode == "best" && !j.Protected && j.password == "" && !j.Options.Cookies {
		var err error
		version, err = checkCheckpoint(ctx, dir, j.Source)
		if err != nil {
			return
		}
		if _, err := os.Stat(filepath.Join(dir, "item.mp4.part")); err == nil {
			resuming = true
		}
	}
	if j.Mode == "gallery" {
		var failure string
		name, failure = downloadGallery(ctx, j, dir)
		if failure != "" {
			message = failure
			return
		}
	} else if name == "" {
		downloadOptions := j.Options
		if downloadOptions.CaptionSource == "prefer-auto" {
			var info sourceInfo
			_, code, _ := strings.Cut(j.Mode, ":")
			if code == "" || downloadOptions.Subtitle != "" {
				code = downloadOptions.Subtitle
			}
			if readSource(ctx, j.Source, j.password, downloadOptions.Cookies, &info) == "" && len(info.Automatic[code]) > 0 {
				downloadOptions.CaptionSource = "auto"
			}
		}
		args := append(downloadOptions.args(j.Mode), "--continue", "--match-filters", "!playlist", "--abort-on-unavailable-fragments", "--no-mtime", "-o", "item.%(ext)s", "--no-simulate", "--newline", "--progress", "--progress-delta", "0.5", "--progress-template", "download:D %(progress.downloaded_bytes)s %(progress.total_bytes)s %(progress.total_bytes_estimate)s %(progress.speed)s %(progress.eta)s", "--print", "before_dl:START", "--print", "post_process:PROCESS", "--print", "after_move:FILE %(filepath)j")
		if j.Protected && j.password == "" {
			message = "Password expired after restart. Add this link again."
			return
		}
		mu.Lock()
		active := len(running)
		mu.Unlock()
		if n := downloadOptions.fragmentCount(j.Mode, active); n > 1 {
			args = append(args, "--concurrent-fragments", strconv.Itoa(n))
		}
		directInput = j.directInput(version, time.Now())
		if directInput != nil {
			args = append(args, "--load-info-json", "-")
		} else {
			args = append(args, "--", j.Source)
		}
		cmd, cleanup, err := authorizedTool(ctx, j.password, j.Options.Cookies, args...)
		if err != nil {
			message = err.Error()
			return
		}
		defer cleanup()
		if directInput != nil {
			cmd.Stdin = bytes.NewReader(directInput)
		}
		cmd.Dir = dir
		var errors limited
		cmd.Stderr = &errors
		out, e := cmd.StdoutPipe()
		if e != nil || cmd.Start() != nil {
			return
		}

		scanner := bufio.NewScanner(out)
		for scanner.Scan() {
			line := scanner.Text()
			fields := strings.Fields(line)
			if strings.HasPrefix(line, "FILE ") {
				json.Unmarshal([]byte(line[5:]), &name)
			}
			mu.Lock()
			if ctx.Err() != nil {
				mu.Unlock()
				continue
			}
			if line == "PROCESS" {
				j.processing()
			}
			if len(fields) == 6 && fields[0] == "D" {
				number := func(i int) float64 { v, _ := strconv.ParseFloat(fields[i], 64); return v }
				j.Done = number(1)
				j.Size = number(2)
				if j.Size == 0 {
					j.Size = number(3)
				}
				j.Speed = number(4)
				j.ETA = number(5)
			}
			mu.Unlock()
		}
		out.Close()
		if cmd.Wait() != nil || scanner.Err() != nil {
			message = summary(errors.String())
			return
		}
		kind, option, _ := strings.Cut(j.Mode, ":")
		if standalone(j.Mode) {
			name = "item." + kind
			if option != "" {
				message = "This caption track is unavailable. Try a different language or format."
				if kind == "txt" {
					if captionText(filepath.Join(dir, "item."+option+".srt"), filepath.Join(dir, name)) != nil {
						return
					}
				} else if os.Rename(filepath.Join(dir, "item."+option+"."+kind), filepath.Join(dir, name)) != nil {
					return
				}
			} else {
				message = "Thumbnail unavailable. Try another format."
			}
		}
	}
	if resuming {
		if version.key == "" || version != resourceVersion(ctx, j.Source) {
			message = "Source changed during resume. Retry to download a fresh copy."
			return
		}
	}
	kind, option, _ := strings.Cut(j.Mode, ":")
	ext := filepath.Ext(name)
	if kind == "ios" {
		kind = "mp4"
	}
	if (kind == "mp4" || kind == "mkv") && ext != "."+kind {
		message = "Could not remux this video. Try the original format."
		return
	}
	src := filepath.Join(dir, "item"+ext)
	if directInput != nil && (ext != ".mp4" || !version.matches(src)) {
		message = "Direct media changed. Inspect the link again."
		return
	}
	if (!supported(name) && !(kind == "txt" && name == "item.txt")) || filepath.Base(name) != "item"+ext {
		return
	}
	if j.Options.Start != "" || j.Options.End != "" {
		mu.Lock()
		if ctx.Err() == nil {
			j.processing()
		}
		mu.Unlock()
		if trimClip(ctx, src, j.Options) != nil {
			message = "Unable to trim this clip. Check the times and format."
			return
		}
	}
	f, e := os.Lstat(src)
	if e != nil || !f.Mode().IsRegular() || f.Size() == 0 || os.Chmod(src, 0644) != nil {
		return
	}
	mu.Lock()
	if ctx.Err() != nil {
		mu.Unlock()
		return
	}
	title := outputTitle(j.Title)
	if captionFormat(kind) {
		title += "." + option
	}
	j.File = filepath.Join(j.Options.Folder, title+" ["+j.ID[:12]+"]"+ext)
	j.processing()
	if save(j) != nil {
		mu.Unlock()
		message = "Could not save progress. Check storage and retry."
		return
	}
	if temporary {
		// Keep the private staging file alive until delivery finishes, without holding the queue lock.
		reply, name, title := *j.Telegram, j.File, j.Title
		mu.Unlock()
		deliverTelegram(ctx, reply, "complete", name, title, src)
		if ctx.Err() != nil {
			return
		}
		if os.RemoveAll(dir) != nil {
			message = "Could not remove temporary files."
			return
		}
		message = ""
		return
	}
	defer mu.Unlock()
	if publish(j, src) == nil {
		message = ""
	}
}

type sourceInfo struct {
	Cookies                                     string
	Headers                                     map[string]json.RawMessage `json:"http_headers"`
	Direct                                      bool
	URL, Ext                                    string
	Original                                    string `json:"original_url"`
	Webpage                                     string `json:"webpage_url"`
	Entries                                     []rawEntry
	Subtitles                                   tracks
	Automatic                                   tracks `json:"automatic_captions"`
	Title, Extractor, Thumbnail, Vcodec, Acodec string
	Type                                        string `json:"_type"`
	Duration, Filesize, Filesize_approx         float64
	Formats                                     []struct {
		URL, Ext, Protocol, Cookies string
		Headers                     map[string]json.RawMessage `json:"http_headers"`
		Height                      int
		Filesize, Filesize_approx   float64
		Vcodec, Acodec              string
	}
}

func readSource(ctx context.Context, s, password string, cookies bool, info *sourceInfo) string {
	cmd, cleanup, err := authorizedTool(ctx, password, cookies, "-J", "--flat-playlist", "--", s)
	if err != nil {
		return err.Error()
	}
	defer cleanup()
	var errout limited
	cmd.Stderr = &errout
	pipe, e := cmd.StdoutPipe()
	if e != nil || cmd.Start() != nil {
		return "Downloader unavailable."
	}
	e = json.NewDecoder(io.LimitReader(pipe, 16<<20)).Decode(info)
	pipe.Close()
	if cmd.Wait() != nil || e != nil {
		return summary(errout.String())
	}
	return ""
}
