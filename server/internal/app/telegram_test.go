package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type telegramRoundTrip func(*http.Request) (*http.Response, error)

func (f telegramRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTelegramPrivateDelivery(t *testing.T) {
	setup(t)
	must(t, os.Mkdir("state", 0700))
	bin := t.TempDir()
	must(t, os.WriteFile(filepath.Join(bin, "yt-dlp"), []byte(`#!/bin/sh
case "$*" in
 *-J*) echo '{"title":"Sample","vcodec":"h264","acodec":"aac"}';;
 *) printf content > item.mp4; echo 'FILE "item.mp4"';;
esac
`), 0700))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	old := telegramClient
	defer func() { telegramClient = old; bot = nil }()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	bot = &telegramBot{ctx: ctx, cancel: cancel, config: botConfig{Session: "session", Username: "example_bot", Token: "private-test-value"}}
	uploaded := make(chan bool, 1)
	telegramClient = &http.Client{Transport: telegramRoundTrip(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		switch filepath.Base(r.URL.Path) {
		case "sendMessage":
			var body struct {
				Chat int64 `json:"chat_id"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Chat != 42 {
				t.Error("unexpected recipient")
			}
		case "sendVideo":
			f, _, err := r.FormFile("video")
			if err != nil {
				t.Error("missing file")
				uploaded <- false
				break
			}
			defer f.Close()
			data, _ := io.ReadAll(f)
			uploaded <- string(data) == "content" && r.FormValue("chat_id") == "42" && strings.Contains(r.FormValue("reply_parameters"), `"message_id":9`)
		default:
			t.Error("unexpected Telegram method")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true,"result":{}}`))}, nil
	})}
	status := request("POST", "/api/telegram", `{"action":"status"}`)
	if status.Code != 200 || strings.Contains(status.Body.String(), bot.config.Token) || bot.config.Code == "" {
		t.Fatal("invalid status")
	}
	u := telegramUpdate{ID: 1}
	u.Message.From.ID = 42
	u.Message.Chat.ID = 42
	u.Message.Chat.Type = "group"
	u.Message.Text = "/start " + bot.config.Code
	bot.receive(u)
	if bot.config.Chat != 0 {
		t.Fatal("group paired")
	}
	u.Message.Chat.Type = "private"
	bot.receive(u)
	if bot.config.Chat != 42 || bot.config.Code != "" {
		t.Fatal("pairing failed")
	}
	info, err := os.Stat(telegramPath)
	must(t, err)
	if info.Mode().Perm() != 0600 {
		t.Error("insecure settings permissions")
	}
	u.ID = 2
	u.Message.ID = 9
	u.Message.Text = "https://8.8.8.8/video"
	u.Message.From.ID = 43
	u.Message.Chat.ID = 43
	bot.receive(u)
	if len(jobs) != 0 {
		t.Fatal("unpaired chat queued a download")
	}
	u.Message.From.ID = 42
	u.Message.Chat.ID = 42
	bot.receive(u)
	if len(jobs) != 1 || jobs[0].Mode != "best" {
		t.Fatal("expected one video job")
	}
	done := make(chan struct{})
	startPending(func(ctx context.Context, j *Job) { download(ctx, j); close(done) })
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("download timeout")
	}
	select {
	case ok := <-uploaded:
		if !ok {
			t.Error("incorrect upload")
		}
	case <-time.After(time.Second):
		t.Fatal("no upload")
	}
	must(t, os.WriteFile("media/large", nil, 0600))
	must(t, os.Truncate("media/large", telegramLimit+1))
	if !strings.Contains(sendDocument(ctx, bot.config, u.Message.ID, "large"), "50 MB") {
		t.Error("missing size warning")
	}
	if request("POST", "/api/telegram", `{"action":"disconnect"}`).Code != 200 || ctx.Err() == nil {
		t.Error("disconnect failed")
	}
	if _, err := os.Stat(telegramPath); !os.IsNotExist(err) {
		t.Error("credentials left behind")
	}
}
