package app

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"stash/internal/outbound"
)

// probeMP4 runs after the public URL check. Read just the file signature
// through the guarded transport, without cookies, redirects or decompression.
// The actual transfer independently checks the full response again.
func probeMP4(parent context.Context, source string) (Preview, bool) {
	if strings.ContainsAny(source, "?#") || !strings.HasSuffix(strings.ToLower(source), ".mp4") {
		return Preview{}, false
	}
	u, ok := outbound.MediaURL(source)
	if !ok || !strings.HasSuffix(strings.ToLower(u.Path), ".mp4") {
		return Preview{}, false
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return Preview{}, false
	}
	req.Header.Set("Range", "bytes=0-511")
	req.Header.Set("Accept-Encoding", "identity")
	res, err := outbound.Transport.RoundTrip(req)
	if err != nil {
		return Preview{}, false
	}
	defer res.Body.Close()
	vary := res.Header.Values("Vary")
	if len(vary) > 1 || len(vary) == 1 && !strings.EqualFold(vary[0], "accept-encoding") {
		return Preview{}, false
	}
	size := res.ContentLength
	if res.StatusCode == http.StatusPartialContent {
		total, found := strings.CutPrefix(res.Header.Get("Content-Range"), "bytes 0-511/")
		if !found || size != 512 {
			return Preview{}, false
		}
		size, err = strconv.ParseInt(total, 10, 64)
		if err != nil || size < 512 {
			return Preview{}, false
		}
	} else if res.StatusCode != http.StatusOK || res.Header.Get("Content-Range") != "" {
		return Preview{}, false
	}
	if size < 512 || !validMP4Headers(res) {
		return Preview{}, false
	}
	var header [512]byte
	if _, err = io.ReadFull(res.Body, header[:]); err != nil || !mp4Header(header[:]) {
		return Preview{}, false
	}
	base := path.Base(u.Path)
	title := clean(strings.TrimSuffix(base, path.Ext(base)))
	now := time.Now()
	return Preview{Title: title, Source: u.Hostname(), parent: source, Size: float64(size),
		Audio: true, Video: true, Heights: []int{}, Estimates: map[string]float64{"best": float64(size)},
		direct:       len(vary) == 0 && len(res.Header.Values("Set-Cookie")) == 0,
		genericUntil: now.Add(time.Minute), expires: now.Add(30 * time.Minute)}, true
}

func validMP4Headers(res *http.Response) bool {
	tag := res.Header.Get("ETag")
	return len(tag) >= 3 && tag[0] == '"' && tag[len(tag)-1] == '"' && res.Header.Get("Content-Encoding") == "" && res.Header.Get("Content-Type") == "video/mp4"
}

// A URL extension alone never establishes a reusable media selection.
func (i sourceInfo) directMP4(source string) bool {
	return i.anonymousMP4(source) && i.Cookies == "" && i.Formats[0].Cookies == ""
}

// A generic extractor may report response cookies even for a public file.
// Never replay them or use that selection for cached yt-dlp metadata.
func (i sourceInfo) anonymousMP4(source string) bool {
	if !i.Direct || i.Extractor != "generic" || i.Type != "" && i.Type != "video" || len(i.Entries) != 0 ||
		i.URL != source || i.Original != source || i.Webpage != source || strings.ContainsAny(source, "?#") ||
		len(i.Formats) != 1 || i.Ext != "mp4" || i.Vcodec == "none" {
		return false
	}
	f := i.Formats[0]
	for _, headers := range []map[string]json.RawMessage{i.Headers, f.Headers} {
		for name := range headers {
			switch strings.ToLower(name) {
			case "accept", "accept-language", "sec-fetch-mode", "user-agent":
			default:
				return false
			}
		}
	}
	return f.URL == source && f.Ext == "mp4" && (f.Protocol == "http" || f.Protocol == "https") &&
		strings.HasPrefix(source, f.Protocol+"://") && len(source) <= 4096
}

func (j *Job) genericOnly(now time.Time) bool {
	o := j.Options
	o.Folder = ""
	o.Prefix = ""
	o.Rate = ""
	return o == (DownloadOptions{}) && now.Before(j.genericUntil) && !j.Protected && j.password == "" && !j.Options.Cookies && j.Mode == "best"
}

// Store only the fingerprint of a strong validator, never response headers.
// A missing validator, redirect or changed origin makes resumption unsafe.
type directVersion struct {
	key  string
	size int64
}

func resourceVersion(ctx context.Context, source string) directVersion {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if !outbound.ValidURL(ctx, source) {
		return directVersion{}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, source, nil)
	if err != nil {
		return directVersion{}
	}
	req.Header.Set("Accept-Encoding", "identity")
	client := http.Client{Transport: outbound.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return directVersion{}
	}
	defer res.Body.Close()
	if len(res.Header.Values("Vary")) != 0 || len(res.Header.Values("Set-Cookie")) != 0 {
		return directVersion{}
	}
	return responseVersion(source, res)
}

func responseVersion(source string, res *http.Response) directVersion {
	tag := res.Header.Get("ETag")
	if res.StatusCode != 200 || res.ContentLength <= 0 || !validMP4Headers(res) {
		return directVersion{}
	}
	return directVersion{entryKey(fmt.Sprintf("%s\n%s\n%d", source, tag, res.ContentLength)), res.ContentLength}
}

func checkCheckpoint(ctx context.Context, dir, source string) (directVersion, error) {
	marker := filepath.Join(dir, ".version")
	previous, err := os.ReadFile(marker)
	if err != nil && !os.IsNotExist(err) {
		return directVersion{}, err
	}
	hadMarker := err == nil
	current := resourceVersion(ctx, source)
	if err := ctx.Err(); err != nil {
		return directVersion{}, err
	}
	if current.key == "" || string(previous) != current.key {
		files, err := os.ReadDir(dir)
		if err != nil {
			return directVersion{}, err
		}
		for _, file := range files {
			name := file.Name()
			if strings.HasSuffix(name, ".part") || strings.HasSuffix(name, ".ytdl") {
				if err := os.Remove(filepath.Join(dir, name)); err != nil {
					return directVersion{}, err
				}
			}
		}
	}
	if err := writePrivateFile(marker, []byte(current.key)); err != nil {
		return directVersion{}, err
	}
	// An observed version change invalidates the cached extractor choice too.
	if hadMarker && string(previous) != current.key {
		return directVersion{}, nil
	}
	return current, nil
}

// Reconstruct only the verified selection. Feed it via stdin so an extractor
// response, cookies and request headers never become a job or a staging file.
func (j *Job) directInput(v directVersion, now time.Time) []byte {
	if !j.DirectMP4 || v.key == "" || !j.genericOnly(now) {
		return nil
	}
	protocol, _, _ := strings.Cut(j.Source, ":")
	b, _ := json.Marshal(map[string]any{
		"id": "media", "title": "media", "extractor": "generic", "extractor_key": "Generic",
		"url": j.Source, "webpage_url": j.Source, "ext": "mp4", "format_id": "mp4",
		"protocol": protocol, "filesize": v.size,
	})
	return b
}

func (v directVersion) matches(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != v.size {
		return false
	}
	header, err := io.ReadAll(io.LimitReader(file, 512))
	return err == nil && mp4Header(header)
}

// Some ISO Base Media files declare AVC compatibility without an mp4*
// brand. Check only aligned brands inside the declared file-type box.
func mp4Header(header []byte) bool {
	if http.DetectContentType(header) == "video/mp4" {
		return true
	}
	if len(header) < 20 || string(header[4:12]) != "ftypisom" {
		return false
	}
	size := int(binary.BigEndian.Uint32(header[:4]))
	if size > len(header) || size%4 != 0 {
		return false
	}
	for pos := 16; pos < size; pos += 4 {
		if string(header[pos:pos+4]) == "avc1" {
			return true
		}
	}
	return false
}

// transferNative is only called with a newly created staging directory. A
// single response supplies both the bytes and the validator. Existing partial
// downloads always go through checkCheckpoint and the normal resume path.
func (j *Job) transferNative(ctx context.Context, dir string) (bool, error) {
	if j.Options.Rate != "" || !j.genericOnly(time.Now()) || !outbound.ValidURL(ctx, j.Source) {
		return false, nil
	}
	transferCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(transferCtx, http.MethodGet, j.Source, nil)
	if err != nil {
		return false, nil
	}
	req.Header.Set("Accept-Encoding", "identity")
	res, err := outbound.Transport.RoundTrip(req) // Never follow redirects.
	if err != nil {
		return false, nil
	}
	defer res.Body.Close()
	// Encoding negotiation is safe for this one identity response, but
	// never retain a checkpoint for a varying representation.
	vary := res.Header.Values("Vary")
	if len(vary) > 1 || len(vary) == 1 && !strings.EqualFold(vary[0], "accept-encoding") {
		return false, nil
	}
	v := responseVersion(j.Source, res)
	if v.key == "" || res.Header.Get("Content-Range") != "" {
		return false, nil
	}
	// Bound stalled reads without imposing a total duration on large files.
	timer := time.AfterFunc(30*time.Second, cancel)
	defer timer.Stop()
	body := bufio.NewReader(res.Body)
	header, err := body.Peek(int(min(v.size, 512)))
	if transferCtx.Err() != nil {
		return false, transferCtx.Err()
	}
	if err != nil || !mp4Header(header) {
		return false, nil
	}
	dst := filepath.Join(dir, "item.mp4")
	part := dst + ".tmp"
	if j.DirectMP4 && len(vary) == 0 && len(res.Header.Values("Set-Cookie")) == 0 {
		part = dst + ".part"
		if err := writePrivateFile(filepath.Join(dir, ".version"), []byte(v.key)); err != nil {
			return false, err
		}
	}
	f, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false, err
	}
	start := time.Now()
	last := start
	buf := make([]byte, 128<<10)
	var done int64
	for {
		n, readErr := body.Read(buf)
		if transferCtx.Err() != nil {
			err = transferCtx.Err()
			break
		}
		if n > 0 {
			timer.Reset(30 * time.Second)
			if _, err = f.Write(buf[:n]); err != nil {
				f.Close()
				return false, err
			}
			done += int64(n)
			if time.Since(last) >= 500*time.Millisecond || done == v.size {
				last = time.Now()
				mu.Lock()
				j.Done, j.Size = float64(done), float64(v.size)
				j.Speed = j.Done / last.Sub(start).Seconds()
				j.ETA = (j.Size - j.Done) / j.Speed
				mu.Unlock()
			}
		}
		if readErr != nil {
			err = readErr
			break
		}
	}
	if closeErr := f.Close(); closeErr != nil {
		return false, closeErr
	}
	if err != io.EOF {
		return false, err
	}
	if done != v.size {
		return false, io.ErrUnexpectedEOF
	}
	if err := os.Rename(part, dst); err != nil {
		return false, err
	}
	return true, nil
}
