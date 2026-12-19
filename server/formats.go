package main

import (
	"bufio"
	"errors"
	"html"
	"os"
	"regexp"
	"slices"
	"strings"
)

var videoCodecs = map[string]string{
	"h264": "avc|h264", "h265": "hev|hvc|h265", "vp9": "vp9|vp09", "av1": "av01|av1",
}

func captionFormat(kind string) bool {
	return slices.Contains([]string{"srt", "vtt", "txt", "ttml", "dfxp", "sbv", "scc"}, kind)
}
func (o DownloadOptions) validEncoding(mode string) bool {
	kind, _, _ := strings.Cut(mode, ":")
	if o.Bitrate != 0 && !((mode == "mp3" || mode == "m4a") && (o.Bitrate == 128 || o.Bitrate == 192 || mode == "mp3" && o.Bitrate == 320)) {
		return false
	}
	if o.Codec != "" && (videoCodecs[o.Codec] == "" || standalone(mode) || kind == "gallery" || kind == "ios" || slices.Contains([]string{"audio", "mp3", "m4a", "opus", "wav", "flac"}, mode)) {
		return false
	}
	return o.CaptionSource == "" || (captionFormat(kind) || o.Subtitle != "") && slices.Contains([]string{"manual", "auto", "prefer-auto"}, o.CaptionSource)
}
func videoSelector(mode, codec string) string {
	kind, quality, paired := strings.Cut(mode, ":")
	if !paired {
		quality = mode
	}
	v, a, combined := "bv", "ba", "b"
	limit := ""
	if quality == "worst" {
		v, a, combined = "wv", "wa", "w"
	} else if quality != "best" {
		limit = "[height<=" + quality + "]"
	}
	v += limit
	combined += limit
	if kind == "ios" {
		compatible := "[vcodec~='^(avc|h264|hev|hvc|h265)']"
		return v + compatible + "+" + a + "[ext=m4a]/" + combined + compatible + "[ext=mp4]"
	}
	selector := v + "+" + a + "/" + combined + "/" + v
	if pattern := videoCodecs[codec]; pattern != "" {
		preferred := "[vcodec~='^(" + pattern + ")']"
		selector = v + preferred + "+" + a + "/" + combined + preferred + "/" + selector
	}
	return selector
}

var cueTags = regexp.MustCompile(`<[^>]*>`)

// yt-dlp normalizes captions to SRT first. Keep spoken lines, including numeric dialogue.
func captionText(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	lines := bufio.NewScanner(in)
	active, wrote := false, false
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if line == "" {
			active = false
			continue
		}
		if !active {
			active = strings.Contains(line, " --> ")
			continue
		}
		if _, err = out.WriteString(html.UnescapeString(cueTags.ReplaceAllString(line, "")) + "\n"); err != nil {
			return err
		}
		wrote = true
	}
	if lines.Err() != nil {
		return lines.Err()
	}
	if !wrote {
		return errors.New("empty captions")
	}
	return out.Sync()
}
