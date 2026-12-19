package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShortcuts(t *testing.T) {
	setup(t)
	must(t, os.Mkdir("state", 0700))
	const endpoint = "/api/shortcuts"
	const body = `{"URL":"https://8.8.8.8/video"}`
	check := func(path, data string, code int, want string) {
		t.Helper()
		w := request("POST", endpoint+path, data)
		if w.Code != code || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("got %d %s", w.Code, w.Body.String())
		}
	}
	check("", body, 403, "")
	check("/settings", `{"enabled":true}`, 200, "true")
	check("/settings", "{}", 200, "true")
	check("", `{"URL":"file:///example"}`, 400, "")
	bin := t.TempDir()
	must(t, os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(`#!/bin/sh
echo '{"title":"Sample","vcodec":"h264","acodec":"aac"}'
`), 0700))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	check("", body, 200, `"Added":1`)
	check("", body, 200, `"Added":0`)
	check("/settings", `{"enabled":false}`, 200, "false")
	check("", body, 403, "")
	jobs = nil
	restore()
	if len(jobs) != 1 || jobs[0].Mode != "best" || jobs[0].Options.Folder != "Shortcuts" || jobs[0].Telegram != nil {
		t.Fatal("invalid shortcut job")
	}
}
