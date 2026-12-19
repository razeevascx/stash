package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDownloaderSelection(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("STASH_UNIX_PROXY", "")
	must(t, os.WriteFile(filepath.Join(bin, "python3"), []byte("#!/bin/sh\nexit 0\n"), 0700))
	for name, module := range map[string]string{"yt-dlp": "yt_dlp", "gallery-dl": "gallery_dl"} {
		cmd := downloader(t.Context(), name, "--version")
		if !slices.Equal(cmd.Args, []string{"python3", "-I", "-m", module, "--version"}) {
			t.Fatal(cmd.Args)
		}
		path := filepath.Join(bin, name)
		must(t, os.WriteFile(path, []byte("#!/bin/sh\nexit 9\n"), 0700))
		cmd = downloader(t.Context(), name, "--version")
		if cmd.Path != path || cmd.Run() == nil || cmd.ProcessState.ExitCode() != 9 {
			t.Fatal("installed command failure was masked")
		}
	}
	t.Setenv("STASH_UNIX_PROXY", "1")
	if cmd := downloader(t.Context(), "yt-dlp", "--version"); cmd.Path != "/opt/stash/media-tool" || cmd.Args[1] != "yt-dlp" {
		t.Fatal(cmd.Args)
	}
}

func TestAriaAuto(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("STASH_UNIX_PROXY", "")
	uses := func(engine, mode string) bool {
		return slices.Contains(DownloadOptions{Downloader: engine}.args(mode), "http:aria2c")
	}
	if uses("", "best") {
		t.Fatal("missing aria2c")
	}
	must(t, os.WriteFile(filepath.Join(bin, "aria2c"), []byte("#!/bin/sh\nexit 0\n"), 0700))
	if !uses("", "best") || !uses("aria2c", "best") || uses("native", "best") || uses("", "srt:en") {
		t.Fatal("bad transfer engine")
	}
	t.Setenv("STASH_UNIX_PROXY", "1")
	if uses("", "best") || (DownloadOptions{Downloader: "aria2c"}).outputError("best", 0) == nil {
		t.Fatal("unadapted aria2c was enabled in Unix-only mode")
	}
}
