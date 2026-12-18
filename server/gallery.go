package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func pinterestPin(s string) bool {
	u, ok := mediaURL(s)
	if !ok {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "pin.it" {
		return true
	}
	return (host == "pinterest.com" || strings.HasSuffix(host, ".pinterest.com")) && strings.HasPrefix(u.Path, "/pin/")
}

func galleryExtension(s string) string {
	u, ok := mediaURL(s)
	if !ok {
		return ""
	}
	switch ext := strings.ToLower(filepath.Ext(u.Path)); ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif":
		return ext
	}
	return ""
}

func galleryCommand(ctx context.Context, cookies bool, args ...string) (*exec.Cmd, func(), error) {
	path, err := exec.LookPath("gallery-dl")
	if err != nil {
		return nil, nil, errors.New("gallery-dl is unavailable. Run bun run setup:gallery and restart Stash.")
	}
	base := []string{"--config-ignore", "--no-input", "--no-postprocessors", "--cache-file", ":memory:", "--proxy", "http://" + proxyAddr, "-o", "extractor.proxy-env=false", "--http-timeout", "20", "--retries", "2"}
	cleanup := func() {}
	if cookies {
		file, remove, err := cookieCopy()
		if err != nil {
			return nil, nil, err
		}
		cleanup = remove
		base = append(base, "--cookies", file)
	}
	cmd := exec.CommandContext(ctx, path, append(base, args...)...)
	processGroup(cmd)
	return cmd, cleanup, nil
}

const maxGalleryItems = 200

func readGallery(scanner *bufio.Scanner, p *Preview) {
	seen := map[string]bool{}
	for scanner.Scan() {
		var record []json.RawMessage
		if json.Unmarshal(scanner.Bytes(), &record) != nil || len(record) != 3 || string(record[0]) != "3" {
			continue
		}
		var link string
		if json.Unmarshal(record[1], &link) != nil || seen[link] {
			continue
		}
		ext := galleryExtension(link)
		if ext == "" {
			continue
		}
		var meta struct {
			Title, Filename, Category string
			ID                        json.Number
		}
		json.Unmarshal(record[2], &meta)
		if meta.Category == "pinterest" {
			if meta.Title == "" {
				meta.Title = "Pinterest pin"
				if _, err := meta.ID.Int64(); err == nil {
					meta.Title += " " + meta.ID.String()
				}
			}
			meta.Filename = meta.Title
		}
		if len(p.Items) == 0 && meta.Title != "" {
			p.Title = clean(meta.Title)
		}
		if meta.Filename == "" {
			u, _ := url.Parse(link)
			meta.Filename = strings.TrimSuffix(filepath.Base(u.Path), filepath.Ext(u.Path))
		}
		if len(p.Items) == maxGalleryItems {
			p.Truncated = true
			break
		}
		seen[link] = true
		p.Items = append(p.Items, playlistItem{Title: clean(meta.Filename), Format: strings.ToUpper(ext[1:]), source: link})
	}
}

func inspectGallery(ctx context.Context, s string, cookies bool) (Preview, string) {
	u, _ := url.Parse(s)
	p := Preview{Gallery: true, Title: u.Hostname(), Source: "gallery-dl", Playlist: rand.Text(), Estimates: map[string]float64{}, expires: time.Now().Add(30 * time.Minute), cookies: cookies, parent: s}
	args := []string{"-J", "-o", "output.jsonl=true", "--range", fmt.Sprintf("1-%d", maxGalleryItems+1)}
	if galleryExtension(s) != "" {
		args = append(args, "-o", "extractor.modules=directlink")
	} else {
		args = append(args, "-o", "extractor.generic.enabled=true", "--blacklist", "ytdl,oauth,recursive")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd, cleanup, err := galleryCommand(ctx, cookies, append(args, "--", s)...)
	if err != nil {
		return p, err.Error()
	}
	defer cleanup()
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return p, "Could not start gallery-dl."
	}
	scanner := bufio.NewScanner(out)
	scanner.Buffer(nil, 2<<20)
	readGallery(scanner, &p)
	if p.Truncated || scanner.Err() != nil {
		cancel()
	}
	out.Close()
	err = cmd.Wait()
	if (err != nil && !p.Truncated) || len(p.Items) == 0 {
		return p, "No downloadable images found. Check the link and site access."
	}
	p.Thumb = thumb(ctx, p.Items[0].source)
	return p, ""
}

// Transfer only the exact item selected from the cached inspection. Never
// re-run a mutable gallery by position or let a site supply output paths.
func downloadGallery(ctx context.Context, j *Job, dir string) (string, string) {
	ext := galleryExtension(j.Source)
	if ext == "" {
		return "", "Unsupported gallery image."
	}
	name := "item" + ext
	args := []string{"-o", "extractor.modules=directlink", "--no-mtime", "-D", ".", "-f", name}
	if j.Options.Rate != "" {
		args = append(args, "--limit-rate", j.Options.Rate)
	}
	cmd, cleanup, err := galleryCommand(ctx, j.Options.Cookies, append(args, "--", j.Source)...)
	if err != nil {
		return "", err.Error()
	}
	defer cleanup()
	cmd.Dir = dir
	if err = cmd.Start(); err != nil {
		return "", "Could not start gallery-dl."
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	path := filepath.Join(dir, name)
	for {
		select {
		case err = <-done:
			if err != nil || !matchesImage(path, ext) {
				return "", "Could not download this image. Check site access or inspect the gallery again."
			}
			if j.Options.ImageFormat == "" {
				return name, ""
			}
			return convertImage(ctx, dir, name, j.Options)
		case <-tick.C:
			if f, e := os.Stat(path + ".part"); e == nil {
				mu.Lock()
				if ctx.Err() == nil {
					j.Speed = max(0, float64(f.Size())-j.Done)
					j.Done = float64(f.Size())
				}
				mu.Unlock()
			}
		}
	}
}
func matchesImage(path, ext string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	var buf [512]byte
	n, _ := file.Read(buf[:])
	if ext == ".avif" {
		return n >= 12 && (string(buf[4:12]) == "ftypavif" || string(buf[4:12]) == "ftypavis")
	}
	if ext == ".jpg" {
		ext = ".jpeg"
	}
	return http.DetectContentType(buf[:n]) == "image/"+ext[1:]
}

// Keep originals byte-for-byte unless a still image export was requested.
func convertImage(ctx context.Context, dir, name string, o DownloadOptions) (string, string) {
	ext := "." + o.ImageFormat
	target := "item" + ext
	if o.ImageSize == 0 && (name == target || name == "item.jpeg" && ext == ".jpg") {
		return name, ""
	}
	args := []string{"-nostdin", "-v", "error", "-protocol_whitelist", "file", "-i", name, "-frames:v", "1"}
	if o.ImageSize > 0 {
		args = append(args, "-vf", fmt.Sprintf("scale=w='min(iw,%d)':h='min(ih,%d)':force_original_aspect_ratio=decrease", o.ImageSize, o.ImageSize))
	}
	if ext == ".jpg" {
		args = append(args, "-q:v", "2")
	}
	tmp := "converted" + ext
	cmd := exec.CommandContext(ctx, "ffmpeg", append(args, tmp)...)
	cmd.Dir = dir
	if cmd.Run() != nil || !matchesImage(filepath.Join(dir, tmp), ext) || os.Rename(filepath.Join(dir, tmp), filepath.Join(dir, target)) != nil {
		return "", "Image conversion failed. Try Original or check FFmpeg."
	}
	return target, ""
}
