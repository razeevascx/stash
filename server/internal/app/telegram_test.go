package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type telegramRoundTrip func(*http.Request) (*http.Response, error)

func (f telegramRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTelegramPrivateDelivery(t *testing.T) {
	t.Run("library", func(t *testing.T) { testDelivery(t, false) })
	t.Run("temporary", func(t *testing.T) { testDelivery(t, true) })
}
func testDelivery(t *testing.T, temporary bool) {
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
	var pairing struct{ Code string }
	must(t, json.Unmarshal(status.Body.Bytes(), &pairing))
	if pairing.Code != bot.config.Code {
		t.Fatal("missing pairing code")
	}
	u := telegramUpdate{ID: 1}
	u.Message.From.ID = 42
	u.Message.Chat.ID = 42
	u.Message.Chat.Type = "group"
	u.Message.Text = "/start " + pairing.Code
	bot.receive(u)
	if bot.config.Chat != 0 {
		t.Fatal("group paired")
	}
	u.Message.Chat.Type = "private"
	bot.receive(u)
	if bot.config.Chat != 42 || bot.config.Code != "" {
		t.Fatal("pairing failed")
	}
	if strings.Contains(request("POST", "/api/telegram", `{"action":"status"}`).Body.String(), pairing.Code) {
		t.Fatal("paired status exposed code")
	}
	info, err := os.Stat(telegramPath)
	must(t, err)
	if info.Mode().Perm() != 0600 {
		t.Error("insecure settings permissions")
	}
	if temporary {
		w := request("POST", "/api/telegram", `{"action":"storage","temporary":true}`)
		var status struct{ Temporary bool }
		must(t, json.Unmarshal(w.Body.Bytes(), &status))
		data, err := os.ReadFile(telegramPath)
		must(t, err)
		var saved botConfig
		must(t, json.Unmarshal(data, &saved))
		if !status.Temporary || !saved.Temporary {
			t.Fatal("storage choice not persisted")
		}
	}
	for _, action := range []string{"pause", "resume"} {
		w := request("POST", "/api/telegram", `{"action":"`+action+`"}`)
		var result struct{ Paused, Paired bool }
		must(t, json.Unmarshal(w.Body.Bytes(), &result))
		data, err := os.ReadFile(telegramPath)
		must(t, err)
		var saved botConfig
		must(t, json.Unmarshal(data, &saved))
		if !result.Paired || result.Paused != (action == "pause") || saved.Paused != result.Paused || saved.Chat != 42 || saved.Token != bot.config.Token || saved.Temporary != temporary || strings.Contains(w.Body.String(), saved.Token) {
			t.Fatal("pause lost bot settings")
		}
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
	if temporary {
		if request("POST", "/api/telegram", `{"action":"storage","temporary":false}`).Code != 200 {
			t.Fatal("could not restore library mode")
		}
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
	files := library()
	remaining, err := os.ReadDir(stage)
	must(t, err)
	if len(remaining) != 0 || len(jobs) != 0 {
		t.Fatal("unfinished Telegram download")
	}
	if temporary {
		if len(files) != 0 || existingMedia(u.Message.Text, "best") {
			t.Fatal("temporary download retained")
		}
	} else if len(files) != 1 || filepath.Dir(files[0].Name) != "Telegram" {
		t.Fatal("missing Telegram folder download")
	}
	must(t, os.WriteFile("media/large", nil, 0600))
	must(t, os.Truncate("media/large", telegramLimit+1))
	if !strings.Contains(sendDocument(ctx, bot.config, u.Message.ID, "large", ""), "50 MB") {
		t.Error("missing size warning")
	}
	if msg := sendDocument(ctx, bot.config, u.Message.ID, "large", "media/large"); !strings.Contains(msg, "50 MB") || strings.Contains(msg, "library") {
		t.Error("incorrect temporary size warning")
	}
	if request("POST", "/api/telegram", `{"action":"disconnect"}`).Code != 200 || ctx.Err() == nil {
		t.Error("disconnect failed")
	}
	if _, err := os.Stat(telegramPath); !os.IsNotExist(err) {
		t.Error("credentials left behind")
	}
}

func TestTelegramMixedBatch(t *testing.T) {
	setup(t)
	const playlist = "https://8.8.8.8/list"
	const photo = "https://www.tiktok.com/@artist/photo/123"
	const song = "https://8.8.8.8/song"
	links := telegramLinks(playlist + "\n" + photo + "\n" + song)
	if len(links) != 3 || telegramLinks("invalid "+song) != nil {
		t.Fatal("link parsing")
	}
	calls := 0
	inspect := func(_ context.Context, link string) (Preview, string) {
		switch link {
		case playlist:
			return Preview{Playlist: "list", Video: true, Items: []playlistItem{{source: "https://8.8.8.8/video"}, {source: photo}}}, ""
		case photo:
			calls++
			return Preview{Gallery: true, Items: []playlistItem{{source: "https://8.8.8.8/a.jpg"}, {source: "https://8.8.8.8/b.jpg"}, {source: "https://8.8.8.8/track", Audio: true}}}, ""
		case song:
			return Preview{Audio: true}, ""
		default:
			t.Fatal("unexpected inspection")
			return Preview{}, ""
		}
	}
	entries, msg := telegramEntries(t.Context(), links, inspect)
	if msg != "" || calls != 1 || len(entries) != 5 {
		t.Fatalf("got %d entries, %d inspections, %q", len(entries), calls, msg)
	}
	if queueTelegram(t.Context(), entries, telegramReply{Temporary: true, Message: 7}) != queued || len(jobs) != 5 {
		t.Fatal("queue failed")
	}
	for i, want := range []string{"best", "gallery", "gallery", "audio", "audio"} {
		j := jobs[i]
		if j.Mode != want || !j.Telegram.Temporary || j.Telegram.Message != 7 {
			t.Fatalf("wrong job %d", i)
		}
	}
}

func TestTelegramPlaylistBeyondFifty(t *testing.T) {
	setup(t)
	const photo = "https://www.tiktok.com/@artist/photo/123"
	for _, n := range []int{48, 49, 50, 51, 500} {
		items := make([]playlistItem, n)
		for i := range items {
			items[i].source = "https://8.8.8.8/video/" + strconv.Itoa(i)
		}
		items = append(items, playlistItem{source: photo})
		entries, notice := telegramEntries(t.Context(), []string{"https://8.8.8.8/list"}, func(_ context.Context, link string) (Preview, string) {
			if link == photo {
				return Preview{Gallery: true, Items: []playlistItem{{source: "https://8.8.8.8/a.jpg"}, {source: "https://8.8.8.8/music", Audio: true}}}, ""
			}
			return Preview{Playlist: "list", Video: true, Items: items}, ""
		})
		if len(entries) != n+2 || notice != "" {
			t.Fatalf("%d videos: got %d entries, %q", n, len(entries), notice)
		}
	}
}

func TestTelegramBatchRollback(t *testing.T) {
	setup(t)
	_, err := db.Exec(`CREATE TRIGGER fail_second BEFORE INSERT ON jobs WHEN (SELECT COUNT(*) FROM jobs)=1 BEGIN SELECT RAISE(ABORT,'test failure'); END`)
	must(t, err)
	first := mediaEntry{"https://example.com/first", "First", "best"}
	second := mediaEntry{"https://example.com/second", "Second", "audio"}
	entries := []mediaEntry{first, first, second}
	reply := telegramReply{Loading: 987}
	if queueTelegram(t.Context(), entries, reply) == queued {
		t.Fatal("accepted failed batch")
	}
	var count int
	must(t, db.QueryRow("SELECT count(*) FROM jobs").Scan(&count))
	if count != 0 || len(jobs) != 0 || pending[reply.key()] != 0 {
		t.Fatal("partial batch survived rollback")
	}
	_, err = db.Exec("DROP TRIGGER fail_second")
	must(t, err)
	if queueTelegram(t.Context(), entries, reply) != queued || len(jobs) != 2 || pending[reply.key()] != 2 {
		t.Fatal("duplicate counted as a job")
	}
	if pendingDone(reply.key()) || !pendingDone(reply.key()) {
		t.Fatal("incorrect loading message lifetime")
	}
}

func queueTelegram(ctx context.Context, entries []mediaEntry, reply telegramReply) string {
	return commitTelegram(ctx, entries, reply, 0)
}

func TestTelegramRecovery(t *testing.T) {
	setup(t)
	r := telegramReply{Session: "restore", Message: 2, Loading: 42}
	defer delete(pending, r.key())
	entries := []mediaEntry{{"one", "One", "best"}, {"two", "Two", "audio"}}
	_, err := db.Exec("CREATE TRIGGER reject BEFORE INSERT ON jobs BEGIN SELECT RAISE(ABORT,'full'); END")
	must(t, err)
	if commitTelegram(t.Context(), entries, r, 10) != queueWriteError {
		t.Fatal("failed write acknowledged")
	}
	var n int
	must(t, db.QueryRow("SELECT count(*) FROM bot_checkpoint").Scan(&n))
	if n != 0 {
		t.Fatal("advanced before commit")
	}
	_, err = db.Exec("DROP TRIGGER reject")
	must(t, err)
	if commitTelegram(t.Context(), entries, r, 10) != queued {
		t.Fatal("not queued")
	}
	must(t, db.QueryRow("SELECT offset FROM bot_checkpoint WHERE session=?", r.Session).Scan(&n))
	if n != 10 {
		t.Fatal("lost checkpoint")
	}
	j := jobs[0]
	j.File = "one.mp4"
	must(t, os.WriteFile("media/one.mp4", []byte("one"), 0600))
	must(t, finishJob(j))
	jobs = nil
	delete(pending, r.key())
	restore()
	if len(resumeDeliveries("unrelated")) != 0 {
		t.Fatal("wrong session")
	}
	recovered := resumeDeliveries(r.Session)
	if len(jobs) != 1 || len(recovered) != 1 || recovered[0].File != j.File || pendingDone(r.key()) || !pendingDone(r.key()) {
		t.Fatal("lost batch state")
	}
}

func TestTelegramLimitAfterDeduplication(t *testing.T) {
	setup(t)
	var items []playlistItem
	for range 100 {
		items = append(items, playlistItem{source: "https://8.8.8.8/first"})
	}
	items = append(items, playlistItem{source: "https://8.8.8.8/last"})
	entries, msg := telegramEntries(t.Context(), []string{"list"}, func(context.Context, string) (Preview, string) {
		return Preview{Playlist: "p", Items: items, Video: true}, ""
	})
	if len(entries) != 2 || msg != "" {
		t.Fatal("duplicates consumed limit")
	}
}

func telegramEntries(ctx context.Context, links []string, inspect sourceInspector) ([]mediaEntry, string) {
	return resolveEntries(ctx, links, inspect, "", 0)
}

func TestTelegramUploadRateAndRetry(t *testing.T) {
	setup(t)
	old := telegramClient
	defer func() { telegramClient = old }()
	must(t, os.WriteFile("media/sample.mp4", []byte("sample"), 0600))
	var starts []time.Time
	telegramClient = &http.Client{Transport: telegramRoundTrip(func(r *http.Request) (*http.Response, error) {
		starts = append(starts, time.Now())
		f, _, err := r.FormFile("video")
		must(t, err)
		defer f.Close()
		data, err := io.ReadAll(f)
		must(t, err)
		if string(data) != "sample" {
			t.Fatal("incomplete upload")
		}
		code, body := 200, `{"ok":true}`
		if len(starts) == 1 {
			code, body = 429, `{"parameters":{"retry_after":1}}`
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	for range 5 {
		if sendDocument(ctx, botConfig{}, 1, "sample.mp4", "") != "" {
			t.Fatal("delivery failed")
		}
	}
	if len(starts) != 6 || starts[1].Sub(starts[0]) < time.Second || starts[5].Sub(starts[1]) < 990*time.Millisecond {
		t.Fatal("retry or rate limit ignored")
	}
}

func TestShortcutLimitIndependentOfTelegram(t *testing.T) {
	setup(t)
	var items []playlistItem
	for i := range 100 {
		items = append(items, playlistItem{source: "https://8.8.8.8/" + strconv.Itoa(i)})
	}
	entries, notice := resolveEntries(t.Context(), []string{"list"}, func(context.Context, string) (Preview, string) {
		return Preview{Playlist: "list", Video: true, Items: items}, ""
	}, "best", shortcutLimit)
	if len(entries) != 50 || notice == "" {
		t.Fatal("shortcut limit changed")
	}
}
