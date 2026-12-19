package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"stash/internal/outbound"
)

// A URL extension alone never establishes a reusable media selection.
func (i sourceInfo) directMP4(source string) bool {
	if i.Cookies != "" || !i.Direct || i.Extractor != "generic" || i.Type != "" && i.Type != "video" || len(i.Entries) != 0 ||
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
		strings.HasPrefix(source, f.Protocol+"://") && f.Cookies == "" && len(source) <= 4096
}

func (j *Job) genericOnly(now time.Time) bool {
	o := j.Options
	o.Downloader = ""
	o.Folder = ""
	o.Prefix = ""
	o.Rate = ""
	return o == (DownloadOptions{}) && j.DirectMP4 && now.Before(j.genericUntil) && !j.Protected && j.password == "" && !j.Options.Cookies && j.Mode == "best"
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
	tag := res.Header.Get("ETag")
	if res.StatusCode != 200 || len(tag) < 3 || tag[0] != '"' || tag[len(tag)-1] != '"' || res.ContentLength <= 0 || res.Header.Get("Vary") != "" || len(res.Cookies()) != 0 || res.Header.Get("Content-Type") != "video/mp4" {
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
			if strings.HasSuffix(name, ".part") || strings.HasSuffix(name, ".aria2") || strings.HasSuffix(name, ".ytdl") {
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
	if v.key == "" || !j.genericOnly(now) {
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
	return err == nil && http.DetectContentType(header) == "video/mp4"
}
