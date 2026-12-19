package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func ariaAvailable() bool {
	path, err := exec.LookPath("aria2c")
	if err != nil || os.Getenv("STASH_UNIX_PROXY") != "1" {
		return err == nil
	}
	// Only the packaged launcher can route aria2c through the Unix proxy.
	if path != "/usr/local/bin/aria2c" {
		return false
	}
	_, binaryErr := exec.LookPath("/usr/bin/aria2c")
	lib, libErr := os.Stat("/opt/stash/media-proxy.so")
	return binaryErr == nil && libErr == nil && lib.Mode().IsRegular()
}
func seconds(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	parts := strings.Split(s, ":")
	bad := errors.New("Use seconds, m:ss or h:mm:ss for clip times.")
	if len(parts) > 3 {
		return 0, bad
	}
	total := 0
	for i, v := range parts {
		n, e := strconv.Atoi(v)
		if e != nil || n < 0 || n > 604800 || strings.Trim(v, "0123456789") != "" || (i > 0 && (n >= 60 || len(v) != 2)) {
			return 0, bad
		}
		total = total*60 + n
	}
	return total, nil
}
func validFolder(name string) bool {
	lower := strings.ToLower(name)
	return name == "" || len(name) <= 100 && name == clean(name) && !strings.HasPrefix(name, ".") && !strings.HasPrefix(name, "@") && !strings.HasPrefix(lower, "metube.") && lower != "metube" && filepath.Base(name) == name
}
func (o DownloadOptions) outputError(mode string, duration float64) error {
	if o.Downloader != "" && o.Downloader != "native" && (o.Downloader != "aria2c" || !ariaAvailable()) {
		return errors.New("Downloader unavailable.")
	}
	if !validFolder(o.Folder) {
		return errors.New("Unknown download folder.")
	}
	if o.Prefix != "" && (len(o.Prefix) > 48 || clean(o.Prefix) != o.Prefix) {
		return errors.New("Use a short name prefix without path characters.")
	}
	if o.Limit < 0 || o.Limit > 10000 {
		return errors.New("Items limit must be between 1 and 10000.")
	}
	if !slices.Contains([]string{"", "efficient", "compatible", "quality"}, o.Preset) {
		return errors.New("Unknown preset.")
	}
	clip := o.Start != "" || o.End != ""
	if (standalone(mode) || mode == "gallery") && (clip || o.Split || o.Sponsor || o.Preset != "") {
		return errors.New("These options require video or audio.")
	}
	if clip && (o.Split || o.Sponsor) {
		return errors.New("Use clipping separately from chapter splitting and sponsor removal.")
	}
	start, e := seconds(o.Start)
	if e != nil {
		return e
	}
	end, e := seconds(o.End)
	if e != nil {
		return e
	}
	if o.End != "" && end <= start {
		return errors.New("Clip end must follow the start.")
	}
	if duration > 0 && float64(start) >= duration {
		return errors.New("Clip start is beyond the duration.")
	}
	return nil
}
func (o DownloadOptions) initialStatus() string {
	if o.Paused {
		return "paused"
	}
	return "queued"
}
func (o DownloadOptions) title(name string) string {
	if o.Prefix == "" {
		return name
	}
	return clean(o.Prefix + " " + name)
}

// Keep credentials out of process arguments, event snapshots and the job database.
func authorizedTool(ctx context.Context, password string, cookies bool, args ...string) (*exec.Cmd, func(), error) {
	cleanup := func() {}
	if len(password) > 1024 || strings.ContainsAny(password, "\r\n\x00") {
		return nil, cleanup, errors.New("Invalid video password.")
	}
	cookieArgs, cleanup, err := cookieArguments(cookies)
	if err != nil {
		return nil, cleanup, err
	}
	if len(cookieArgs) > 0 {
		args = append(cookieArgs, args...)
	}
	if password != "" {
		args = append([]string{"--config-locations", "-"}, args...)
	}
	cmd := tool(ctx, args...)
	if password != "" {
		cmd.Stdin = strings.NewReader("--video-password='" + strings.ReplaceAll(password, "'", "'\\''") + "'\n")
	}
	return cmd, cleanup, nil
}

// Trim the completed local file. FFmpeg never needs a network connection.
func trimClip(ctx context.Context, path string, o DownloadOptions) error {
	start, _ := seconds(o.Start)
	end, _ := seconds(o.End)
	dest := filepath.Join(filepath.Dir(path), "clip"+filepath.Ext(path))
	args := []string{"-nostdin", "-loglevel", "error", "-protocol_whitelist", "file", "-ss", strconv.Itoa(start), "-i", path}
	if end > 0 {
		args = append(args, "-t", strconv.Itoa(end-start))
	}
	args = append(args, "-map", "0", "-c", "copy", dest)
	if e := exec.CommandContext(ctx, "ffmpeg", args...).Run(); e != nil {
		return e
	}
	return os.Rename(dest, path)
}

// Publish the main file last so recovery can use it as the completion marker.
func publish(j *Job, src string) error {
	root, e := os.OpenRoot(media)
	if e != nil {
		return e
	}
	defer root.Close()
	if folder := j.Options.Folder; folder != "" {
		if err := root.Mkdir(folder, 0755); err != nil && !os.IsExist(err) {
			return err
		}
		d, err := root.Lstat(folder)
		if err != nil || !d.IsDir() {
			return errors.New("invalid folder")
		}
	}
	var linked []string
	if j.Options.Split {
		chapters, err := filepath.Glob(filepath.Join(stage, j.ID, "chapter-*.?*"))
		if err != nil {
			return err
		}
		for i, name := range chapters {
			f, err := os.Lstat(name)
			if err != nil || !f.Mode().IsRegular() || f.Size() == 0 || filepath.Ext(name) != filepath.Ext(src) || os.Chmod(name, 0644) != nil {
				e = errors.New("invalid chapter")
				break
			}
			dest := chapterName(j.File, i)
			if e = root.Link(strings.TrimPrefix(name, media+"/"), dest); e != nil {
				break
			}
			linked = append(linked, dest)
		}
	}
	if e == nil {
		e = root.Link(filepath.Join(".stash", j.ID, filepath.Base(src)), j.File)
	}
	if e != nil {
		for _, file := range linked {
			root.Remove(file)
		}
	}
	return e
}

func chapterName(file string, i int) string {
	ext := filepath.Ext(file)
	return strings.TrimSuffix(file, ext) + fmt.Sprintf(" - Chapter %03d", i+1) + ext
}

func rollbackChapters(j *Job) error {
	root, err := os.OpenRoot(media)
	if err != nil {
		return err
	}
	defer root.Close()
	chapters, err := filepath.Glob(filepath.Join(stage, j.ID, "chapter-*.?*"))
	if err != nil {
		return err
	}
	for i, name := range chapters {
		dest := chapterName(j.File, i)
		published, err := root.Lstat(dest)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		staged, err := os.Lstat(name)
		if err != nil {
			return err
		}
		if staged.Mode().IsRegular() && os.SameFile(staged, published) {
			if err = root.Remove(dest); err != nil {
				return err
			}
		}
	}
	return nil
}
