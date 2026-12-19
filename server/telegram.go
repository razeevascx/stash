package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const telegramPath = "state/telegram.json"
const telegramLimit = 50_000_000

type telegramReply struct {
	Session string
	Message int64
}
type botConfig struct {
	Token, Username, Session, Code string
	Chat, Offset, Expires          int64
}
type telegramBot struct {
	config  botConfig
	ctx     context.Context
	cancel  context.CancelFunc
	offline bool
}

var botMu sync.Mutex
var bot *telegramBot
var tokenPattern = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]{20,200}$`)
var telegramClient = &http.Client{Transport: transport, Timeout: 3 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func storeBot(c botConfig) bool {
	f, err := os.CreateTemp("state", ".telegram-*")
	if err != nil {
		return false
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(c)
	return f.Close() == nil && err == nil && os.Rename(f.Name(), telegramPath) == nil
}

func startTelegram() {
	data, err := os.ReadFile(telegramPath)
	var c botConfig
	if err == nil && json.Unmarshal(data, &c) == nil && tokenPattern.MatchString(c.Token) && c.Session != "" {
		botMu.Lock()
		runBot(c)
		botMu.Unlock()
	}
}
func runBot(c botConfig) {
	ctx, cancel := context.WithCancel(context.Background())
	bot = &telegramBot{config: c, ctx: ctx, cancel: cancel}
	go bot.poll(c)
}

// Never propagate HTTP errors. Telegram embeds the token in the request URL.
func telegramRequest(ctx context.Context, token, method, kind string, body io.Reader, size int64, out any) bool {
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.telegram.org/bot"+token+"/"+method, body)
	if err != nil {
		return false
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", kind)
	res, err := telegramClient.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	envelope := struct {
		OK     bool
		Result any
	}{Result: out}
	return res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&envelope) == nil && envelope.OK
}
func telegramJSON(ctx context.Context, token, method string, args, out any) bool {
	ctx, cancel := context.WithTimeout(ctx, 28*time.Second)
	defer cancel()
	data, err := json.Marshal(args)
	return err == nil && telegramRequest(ctx, token, method, "application/json", bytes.NewReader(data), int64(len(data)), out)
}

func telegramSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct{ Action, Token string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input) != nil {
		http.Error(w, "Invalid settings.", 400)
		return
	}
	var me struct{ Username string }
	if input.Action == "connect" {
		input.Token = strings.TrimSpace(input.Token)
		if !tokenPattern.MatchString(input.Token) || !telegramJSON(r.Context(), input.Token, "getMe", struct{}{}, &me) || me.Username == "" {
			http.Error(w, "Could not verify the bot. Check the token and connection.", 400)
			return
		}
		var hook struct{ URL string }
		if !telegramJSON(r.Context(), input.Token, "getWebhookInfo", struct{}{}, &hook) || hook.URL != "" {
			http.Error(w, "Use a dedicated Telegram bot without a webhook.", 400)
			return
		}
	}
	botMu.Lock()
	defer botMu.Unlock()
	switch input.Action {
	case "disconnect":
		if err := os.Remove(telegramPath); err != nil && !os.IsNotExist(err) {
			http.Error(w, "Could not remove the bot settings.", 500)
			return
		}
		if bot != nil {
			bot.cancel()
			bot = nil
		}
	case "connect":
		if bot != nil {
			http.Error(w, "Disconnect the existing bot first.", 409)
			return
		}
		c := botConfig{Token: input.Token, Username: me.Username, Session: rand.Text()}
		if !storeBot(c) {
			http.Error(w, "Could not save bot settings.", 500)
			return
		}
		runBot(c)
	case "status":
	default:
		http.Error(w, "Unknown Telegram action.", 400)
		return
	}
	status := map[string]any{}
	if bot != nil {
		c := &bot.config
		status["username"] = c.Username
		status["offline"] = bot.offline
		status["paired"] = c.Chat != 0
		if c.Chat == 0 {
			if time.Now().Unix() >= c.Expires {
				c.Code = rand.Text()
				c.Expires = time.Now().Add(10 * time.Minute).Unix()
			}
			status["link"] = "https://t.me/" + c.Username + "?start=" + c.Code
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(status)
}

type telegramUpdate struct {
	ID      int64 `json:"update_id"`
	Message struct {
		ID   int64 `json:"message_id"`
		Text string
		Chat struct {
			ID   int64
			Type string
		}
		From struct {
			ID  int64
			Bot bool `json:"is_bot"`
		}
	}
}

func (b *telegramBot) poll(c botConfig) {
	for b.ctx.Err() == nil {
		var updates []telegramUpdate
		ok := telegramJSON(b.ctx, c.Token, "getUpdates", map[string]any{"offset": c.Offset, "timeout": 18, "limit": 10, "allowed_updates": []string{"message"}}, &updates)
		botMu.Lock()
		b.offline = !ok
		botMu.Unlock()
		if !ok {
			select {
			case <-b.ctx.Done():
				return
			case <-time.After(5 * time.Second):
				continue
			}
		}
		for _, u := range updates {
			if b.ctx.Err() != nil {
				return
			}
			c.Offset = u.ID + 1
			b.receive(u)
		}
	}
}

func (b *telegramBot) receive(u telegramUpdate) {
	m := u.Message
	if m.Chat.Type != "private" || m.From.Bot || m.From.ID != m.Chat.ID || m.Chat.ID <= 0 || m.Text == "" {
		return
	}
	text := strings.TrimSpace(m.Text)
	botMu.Lock()
	c := b.config
	pairing := c.Chat == 0
	if pairing && c.Code != "" && time.Now().Unix() < c.Expires && text == "/start "+c.Code {
		c.Chat = m.Chat.ID
		c.Code = ""
	}
	if c.Chat != m.Chat.ID || u.ID < c.Offset || b.ctx.Err() != nil {
		botMu.Unlock()
		return
	}
	c.Offset = u.ID + 1
	saved := storeBot(c)
	if saved {
		b.config = c
	}
	botMu.Unlock()
	if !saved {
		return
	}
	msg := "Send one public video, audio or image link. Files over 50 MB stay in your Stash library."
	if !pairing {
		if _, ok := mediaURL(text); ok {
			p, problem := inspectSource(b.ctx, text, "", false, false)
			if problem == "" {
				problem = queueTelegram(b.ctx, text, p, telegramReply{c.Session, m.ID})
			}
			msg = problem
		}
	}
	telegramMessage(b.ctx, c, m.ID, msg)
}

func queueTelegram(ctx context.Context, link string, p Preview, reply telegramReply) string {
	mode := "best"
	switch {
	case p.Gallery && len(p.Items) == 1:
		item := p.Items[0]
		if !validURL(ctx, item.source) {
			return denied
		}
		link, p.Title, mode = item.source, item.Title, "gallery"
	case p.Playlist != "":
		return "Open this collection in Stash to select individual items."
	case !p.Video:
		mode = "audio"
	}
	if !p.valid(mode) {
		return "No supported media found."
	}
	mu.Lock()
	defer mu.Unlock()
	if ctx.Err() != nil {
		return ""
	}
	if free() < reserve {
		return low
	}
	for _, j := range jobs {
		if j.Source == link && (j.Status == "queued" || j.Status == "paused" || running[j.ID] != nil) {
			return "This link is already in the queue."
		}
	}
	now := time.Now()
	j := &Job{ID: rand.Text(), Created: now.Unix(), Submitted: now.UnixNano(), Source: link, Title: clean(p.Title), Mode: mode, Status: "queued", Telegram: &reply}
	if writeJob(db, j) != nil {
		return "Could not save the download."
	}
	jobs = append(jobs, j)
	signal()
	return "Queued in Stash."
}

func replyParams(id int64) map[string]any {
	return map[string]any{"message_id": id, "allow_sending_without_reply": true}
}
func telegramMessage(ctx context.Context, c botConfig, id int64, text string) {
	telegramJSON(ctx, c.Token, "sendMessage", map[string]any{"chat_id": c.Chat, "text": text, "reply_parameters": replyParams(id)}, nil)
}

var uploads = make(chan struct{}, 2)

func notifyTelegram(j *Job) {
	if j.Telegram == nil {
		return
	}
	botMu.Lock()
	b := bot
	if b == nil || b.config.Session != j.Telegram.Session || b.config.Chat == 0 {
		botMu.Unlock()
		return
	}
	c := b.config
	botMu.Unlock()
	id, status, name := j.Telegram.Message, j.Status, j.File
	go func() {
		select {
		case uploads <- struct{}{}:
			defer func() { <-uploads }()
		case <-b.ctx.Done():
			return
		}
		msg := "Download " + status + "."
		if status == "complete" {
			msg = sendDocument(b.ctx, c, id, name)
		}
		if msg != "" {
			telegramMessage(b.ctx, c, id, msg)
		}
	}()
}

func sendDocument(ctx context.Context, c botConfig, id int64, name string) string {
	const failed = "Could not send the file. Check your Stash library."
	if filepath.Base(name) != name {
		return failed
	}
	f, err := os.OpenInRoot(media, name)
	if err != nil {
		return failed
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return failed
	}
	if info.Size() > telegramLimit {
		return "This file exceeds Telegram’s 50 MB limit. It’s saved in your Stash library."
	}
	// Stream the file between the multipart headers and closing boundary.
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	params, _ := json.Marshal(replyParams(id))
	w.WriteField("chat_id", strconv.FormatInt(c.Chat, 10))
	w.WriteField("reply_parameters", string(params))
	if _, err = w.CreateFormFile("document", name); err != nil {
		return failed
	}
	n := buf.Len()
	w.Close()
	body := io.MultiReader(bytes.NewReader(buf.Bytes()[:n]), io.LimitReader(f, info.Size()), bytes.NewReader(buf.Bytes()[n:]))
	if !telegramRequest(ctx, c.Token, "sendDocument", w.FormDataContentType(), body, info.Size()+int64(buf.Len()), nil) {
		return failed
	}
	return ""
}
