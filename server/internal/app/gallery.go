package app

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
	"regexp"
	"strings"
	"time"

	"stash/internal/outbound"
)

var photoPath = regexp.MustCompile(`^/@[^/]+/photo/[0-9]+/?$`)

func tiktokPhoto(s string) bool {
	u, ok := outbound.MediaURL(s)
	if !ok {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return (host == "tiktok.com" || strings.HasSuffix(host, ".tiktok.com")) && photoPath.MatchString(u.Path)
}

func pinterestPin(s string) bool {
	u, ok := outbound.MediaURL(s)
	if !ok {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "pin.it" || (host == "pinterest.com" || strings.HasSuffix(host, ".pinterest.com")) && strings.HasPrefix(u.Path, "/pin/")
}

func pinterestBoard(s string) bool {
	u, ok := outbound.MediaURL(s)
	if !ok {
		return false
	}
	host := strings.ToLower(u.Hostname())

	if host != "pinterest.com" && !strings.HasSuffix(host, ".pinterest.com") {
		return false
	}
	user, board, ok := strings.Cut(strings.Trim(u.Path, "/"), "/")
	return ok && user != "" && user != "pin" && board != ""
}

func galleryExtension(s string) string {
	u, ok := outbound.MediaURL(s)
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
	base := []string{"--config-ignore", "--no-input", "--no-postprocessors", "--cache-file", ":memory:", "--proxy", "http://" + outbound.ProxyAddr, "-o", "extractor.proxy-env=false", "--http-timeout", "20", "--retries", "2"}
	cookieArgs, cleanup, err := cookieArguments(cookies)
	if err != nil {
		return nil, cleanup, err
	}
	base = append(base, cookieArgs...)
	cmd := downloader(ctx, "gallery-dl", append(base, args...)...)
	if cmd.Err != nil {
		cleanup()
		return nil, nil, errors.New("gallery-dl is unavailable. Run bun run setup:gallery and restart Stash.")
	}
	processGroup(cmd)
	if os.Getenv("STASH_UNIX_PROXY") == "1" {
		remove, err := galleryTemp(cmd, "/run/stash-gallery")
		if err != nil {
			cleanup()
			return nil, nil, errors.New("Gallery temporary storage unavailable.")
		}
		return cmd, func() { remove(); cleanup() }, nil
	}
	return cmd, cleanup, nil
}

// The single-file executable cannot remove its unpacked libraries after
// SIGKILL. Give the parent ownership of a separate directory per command.
func galleryTemp(cmd *exec.Cmd, root string) (func(), error) {
	dir, err := os.MkdirTemp(root, "job-")
	if os.IsNotExist(err) {
		// Native containers may use the executable system temporary directory.
		return func() {}, nil
	}
	if err != nil {
		return nil, err
	}
	cmd.Env = append(cmd.Environ(), "TMPDIR="+dir)
	return func() { os.RemoveAll(dir) }, nil
}

const maxGalleryItems = 200

func readGallery(scanner *bufio.Scanner, p *Preview) {
	seen := map[string]bool{}
	photoPost := tiktokPhoto(p.parent)
	var soundtrack playlistItem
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
		if ext == "" && !photoPost {
			continue
		}
		var meta struct {
			Title, Filename, Category, Type, Extension string
			Images                                     map[string]struct{ URL string }
			ID                                         json.RawMessage
			Board                                      struct{ Name string }
		}
		json.Unmarshal(record[2], &meta)
		if photoPost && meta.Category == "tiktok" {
			switch meta.Type {
			case "audio":
				// TikTok audio URLs can lack a filename extension. Keep the signed URL server-side.
				if _, ok := outbound.MediaURL(link); ok && soundtrack.source == "" {
					soundtrack = playlistItem{Title: "Soundtrack", Format: strings.ToUpper(meta.Extension), Audio: true, source: link}
				}
				continue
			case "image":
				meta.Filename = fmt.Sprintf("Photo %d", len(p.Items)+1)
			default:
				continue
			}
		}
		if ext == "" {
			continue
		}
		var thumbnail string
		if meta.Category == "pinterest" {
			thumbnail = meta.Images["474x"].URL
			if thumbnail == "" {
				thumbnail = meta.Images["236x"].URL
			}
			if meta.Title == "" {
				meta.Title = "Pinterest pin"
				id := json.Number(strings.Trim(string(meta.ID), `"`))
				if _, err := id.Int64(); err == nil {
					meta.Title += " " + id.String()
				} else {
					meta.Title += fmt.Sprintf(" %d", len(p.Items)+1)
				}
			}
			meta.Filename = meta.Title
			if meta.Board.Name != "" && pinterestBoard(p.parent) {
				meta.Title = meta.Board.Name
			}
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
		p.Items = append(p.Items, playlistItem{Title: clean(meta.Filename), Format: strings.ToUpper(ext[1:]), source: link, thumbnail: thumbnail})
	}
	if len(p.Items) > 0 && soundtrack.source != "" && len(p.Items) < maxGalleryItems {
		p.Items = append(p.Items, soundtrack)
	}
}

func inspectGallery(ctx context.Context, s string, cookies, generic bool) (Preview, string) {
	u, _ := url.Parse(s)
	p := Preview{Gallery: true, Title: u.Hostname(), Source: "gallery-dl", Playlist: rand.Text(), Estimates: map[string]float64{}, expires: time.Now().Add(30 * time.Minute), cookies: cookies, parent: s}
	args := []string{"-J", "-o", "output.jsonl=true", "--range", fmt.Sprintf("1-%d", maxGalleryItems+1)}
	if galleryExtension(s) != "" {
		args = append(args, "-o", "extractor.modules=directlink")
	} else {
		// Only scrape arbitrary pages when Gallery was explicitly selected.
		args = append(args, "-o", fmt.Sprintf("extractor.generic.enabled=%t", generic), "--blacklist", "ytdl,oauth,recursive")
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
			mu.Lock()
			if ctx.Err() == nil {
				j.processing()
			}
			mu.Unlock()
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
