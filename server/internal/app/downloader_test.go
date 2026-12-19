package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDownloaderSelection(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("STASH_UNIX_PROXY", "")
	must(t, os.WriteFile(filepath.Join(bin, "python3"), []byte("#!/bin/sh\nexit 0\n"), 0700))
	for _, name := range []string{"yt-dlp", "gallery-dl"} {
		cmd := downloader(t.Context(), name, "--version")
		if cmd.Err == nil || cmd.Path != name {
			t.Fatal("missing tool should fail without a module fallback", cmd.Args)
		}
		path := filepath.Join(bin, name)
		must(t, os.WriteFile(path, []byte("#!/bin/sh\nexit 9\n"), 0700))
		cmd = downloader(t.Context(), name, "--version")
		if cmd.Path != path || cmd.Run() == nil || cmd.ProcessState.ExitCode() != 9 {
			t.Fatal("installed command failure was masked")
		}
	}
	t.Setenv("STASH_UNIX_PROXY", "1")
	if cmd := downloader(t.Context(), "yt-dlp", "--version"); cmd.Path != "/opt/stash/guard" || cmd.Args[1] != "yt-dlp" {
		t.Fatal(cmd.Args)
	}
}

func TestFragmentCount(t *testing.T) {
	for _, tc := range []struct {
		mode, rate   string
		active, want int
	}{
		{"best", "", 1, 4}, {"best", "", 2, 2}, {"audio", "", 3, 1}, {"best", "", 10, 1},
		{"best", "2M", 1, 1}, {"srt:en", "", 1, 1}, {"gallery", "", 1, 1},
	} {
		if got := (DownloadOptions{Rate: tc.rate}).fragmentCount(tc.mode, tc.active); got != tc.want {
			t.Errorf("%+v got %d", tc, got)
		}
	}
}

func TestNativeUpgrade(t *testing.T) {
	setup(t)
	bin := t.TempDir()
	script := `#!/bin/sh
set -eu
test ! -e item.mp4.part
test ! -e item.mp4.part.aria2
case " $* " in
  *" --concurrent-fragments 4 "*) ;;
  *) exit 1 ;;
esac
printf fresh > item.mp4
echo 'FILE "item.mp4"'
`
	must(t, os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(script), 0700))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	j := &Job{ID: "native-upgrade", Status: "downloading", Mode: "best", Source: "test", Title: "Test"}
	jobs = []*Job{j}
	dir := filepath.Join(stage, j.ID)
	must(t, os.Mkdir(dir, 0700))
	for _, name := range []string{"item.mp4.part", "item.mp4.part.aria2"} {
		must(t, os.WriteFile(filepath.Join(dir, name), []byte("old"), 0600))
	}
	running[j.ID] = func() {}
	download(t.Context(), j)
	if j.File == "" {
		t.Fatalf("fresh download failed: %s", j.Error)
	}
}
