package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"stash/internal/outbound"
)

const telegramPath = "state/telegram.json"
const telegramLimit = 50_000_000

type telegramReply struct {
	Session string
	Message int64 // the user's original message
	Loading int64 // our "Downloading…" message, replaced when the job finishes
}

const queued = "Queued in Stash."
const maxBatch = 50 // most items queued from one gallery or playlist

// pending counts unfinished jobs per loading message (guarded by botMu), so the
// loading message is removed only when the last item of a batch is done.
var pending = map[int64]int{}

func pendingAdd(id int64, delta int) {
	if id == 0 {
		return
	}
	botMu.Lock()
	defer botMu.Unlock()
	pending[id] += delta
	if pending[id] <= 0 {
		delete(pending, id)
	}
}

// pendingDone records one finished job and reports whether the batch is complete.
func pendingDone(id int64) bool {
	if id == 0 {
		return false
	}
	botMu.Lock()
	defer botMu.Unlock()
	n, ok := pending[id]
	if !ok || n <= 1 {
		delete(pending, id)
		return true
	}
	pending[id] = n - 1
	return false
}

const loadingText = "⏳ Downloading…"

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
var telegramClient = &http.Client{Transport: outbound.Transport, Timeout: 3 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func storeBot(c botConfig) bool {
	f, err := os.CreateTemp("state", ".telegram-*")
	if err != nil {
		log.Printf("telegram: cannot create temp settings file: %v", err)
		return false
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(c)
	if f.Close() != nil || err != nil {
		log.Printf("telegram: cannot write settings file")
		return false
	}
	if err := os.Rename(f.Name(), telegramPath); err != nil {
		log.Printf("telegram: cannot save settings: %v", err)
		return false
	}
	return true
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
// Log only the underlying cause (without the URL) so failures are diagnosable.
func telegramRequest(ctx context.Context, token, method, kind string, body io.Reader, size int64, out any) bool {
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.telegram.org/bot"+token+"/"+method, body)
	if err != nil {
		return false
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", kind)
	res, err := telegramClient.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // drops the URL, which contains the token
		}
		if ctx.Err() == nil || !errors.Is(err, context.Canceled) {
			log.Printf("telegram %s: %v", method, err)
		}
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		log.Printf("telegram %s: HTTP %d", method, res.StatusCode)
		return false
	}
	envelope := struct {
		OK     bool
		Result any
	}{Result: out}
	if json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&envelope) != nil || !envelope.OK {
		log.Printf("telegram %s: bad response", method)
		return false
	}
	return true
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
		// Unpaired chat tried /start with a missing, wrong or expired code: say so.
		if pairing && c.Chat != m.Chat.ID && b.ctx.Err() == nil && strings.HasPrefix(text, "/start") {
			r := c
			r.Chat = m.Chat.ID // c.Chat is still 0 here
			telegramMessage(b.ctx, r, m.ID, "Pairing link expired or invalid. Get a fresh link in Stash settings.")
		}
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
		if _, ok := outbound.MediaURL(text); ok {
			// Send the loading message first so the job can never finish before its ID is known.
			reply := telegramReply{Session: c.Session, Message: m.ID, Loading: telegramSend(b.ctx, c, m.ID, loadingText)}
			p, problem := inspectSource(b.ctx, text, "", false, false)
			if problem == "" {
				problem = queueTelegram(b.ctx, text, p, reply)
			}
			if problem == queued {
				return // the loading message stays until the download is done
			}
			telegramFinish(b.ctx, c, reply, problem)
			return
		}
	}
	telegramMessage(b.ctx, c, m.ID, msg)
}

func queueTelegram(ctx context.Context, link string, p Preview, reply telegramReply) string {
	type entry struct{ link, title string }
	entries := []entry{{link, p.Title}}
	mode := "best"
	switch {
	case p.Gallery:
		mode = "gallery"
	case !p.Video:
		mode = "audio"
	}
	// Galleries and playlists: queue every item instead of asking the user to pick.
	if p.Gallery || p.Playlist != "" {
		entries = entries[:0]
		for _, item := range p.Items {
			if len(entries) == maxBatch {
				break
			}
			if item.source != "" && outbound.ValidURL(ctx, item.source) {
				entries = append(entries, entry{item.source, item.Title})
			}
		}
		if len(entries) == 0 {
			return "No supported media found."
		}
	}
	if !p.valid(mode) {
		return "No supported media found."
	}
	// Register the batch first so a fast job can't finish before it is counted.
	pendingAdd(reply.Loading, len(entries))
	n, problem := func() (int, string) {
		mu.Lock()
		defer mu.Unlock()
		if ctx.Err() != nil {
			return 0, ""
		}
		if free() < reserve {
			return 0, low
		}
		n, saveFailed := 0, false
		for _, e := range entries {
			dup := false
			for _, j := range jobs {
				if j.Source == e.link && (j.Status == "queued" || j.Status == "paused" || running[j.ID] != nil) {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			r := reply
			now := time.Now()
			j := &Job{ID: rand.Text(), Created: now.Unix(), Submitted: now.UnixNano(), Source: e.link, Title: clean(e.title), Mode: mode, Status: "queued", Telegram: &r}
			if writeJob(db, j) != nil {
				saveFailed = true
				break
			}
			jobs = append(jobs, j)
			n++
		}
		if n == 0 && saveFailed {
			return 0, "Could not save the download."
		}
		if n == 0 {
			return 0, "This link is already in the queue."
		}
		signal()
		return n, ""
	}()
	// Release the slots for items that were not queued.
	if n < len(entries) {
		pendingAdd(reply.Loading, n-len(entries))
	}
	if n == 0 {
		return problem
	}
	return queued
}

func replyParams(id int64) map[string]any {
	return map[string]any{"message_id": id, "allow_sending_without_reply": true}
}
func telegramMessage(ctx context.Context, c botConfig, id int64, text string) {
	telegramJSON(ctx, c.Token, "sendMessage", map[string]any{"chat_id": c.Chat, "text": text, "reply_parameters": replyParams(id)}, nil)
}

// telegramSend sends a reply and returns its message ID (0 on failure).
func telegramSend(ctx context.Context, c botConfig, id int64, text string) int64 {
	var sent struct {
		ID int64 `json:"message_id"`
	}
	if !telegramJSON(ctx, c.Token, "sendMessage", map[string]any{"chat_id": c.Chat, "text": text, "reply_parameters": replyParams(id)}, &sent) {
		return 0
	}
	return sent.ID
}

// telegramFinish replaces the loading message with text, or sends a new message if there is none.
func telegramFinish(ctx context.Context, c botConfig, r telegramReply, text string) {
	if text == "" {
		telegramDelete(ctx, c, r.Loading)
		return
	}
	if r.Loading != 0 && telegramJSON(ctx, c.Token, "editMessageText", map[string]any{"chat_id": c.Chat, "message_id": r.Loading, "text": text}, nil) {
		return
	}
	telegramMessage(ctx, c, r.Message, text)
}

func telegramDelete(ctx context.Context, c botConfig, id int64) {
	if id != 0 {
		telegramJSON(ctx, c.Token, "deleteMessage", map[string]any{"chat_id": c.Chat, "message_id": id}, nil)
	}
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
	r, status, name, title := *j.Telegram, j.Status, j.File, j.Title
	go func() {
		select {
		case uploads <- struct{}{}:
			defer func() { <-uploads }()
		case <-b.ctx.Done():
			return
		}
		msg := "Download " + status + "."
		if status == "complete" {
			msg = sendDocument(b.ctx, c, r.Message, name)
		}
		// Empty msg means the file was sent. Errors go out as their own message,
		// and the loading message is removed once every item in the batch is done.
		if msg != "" {
			if title != "" {
				msg = title + ": " + msg
			}
			telegramMessage(b.ctx, c, r.Message, msg)
		}
		if pendingDone(r.Loading) {
			telegramDelete(b.ctx, c, r.Loading)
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
	// Send as inline media where Telegram supports it, so it previews in full
	// instead of showing as a file attachment.
	method, field := "sendDocument", "document"
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		if info.Size() <= 10_000_000 { // Telegram's photo limit
			method, field = "sendPhoto", "photo"
		}
	case ".gif":
		method, field = "sendAnimation", "animation"
	case ".mp4", ".mov", ".m4v":
		method, field = "sendVideo", "video"
	case ".mp3", ".m4a":
		method, field = "sendAudio", "audio"
	}
	if uploadFile(ctx, c, id, method, field, name, f, info.Size()) {
		return ""
	}
	// Telegram can reject media (odd dimensions, codec): fall back to a plain file.
	if method != "sendDocument" && uploadFile(ctx, c, id, "sendDocument", "document", name, f, info.Size()) {
		return ""
	}
	return failed
}

func uploadFile(ctx context.Context, c botConfig, id int64, method, field, name string, f *os.File, size int64) bool {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false
	}
	// Stream the file between the multipart headers and closing boundary.
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	w.WriteField("chat_id", strconv.FormatInt(c.Chat, 10))
	reply, err := json.Marshal(replyParams(id))
	if err != nil || w.WriteField("reply_parameters", string(reply)) != nil {
		return false
	}
	if method == "sendVideo" {
		w.WriteField("supports_streaming", "true")
	}
	if _, err := w.CreateFormFile(field, name); err != nil {
		return false
	}
	n := buf.Len()
	w.Close()
	body := io.MultiReader(bytes.NewReader(buf.Bytes()[:n]), io.LimitReader(f, size), bytes.NewReader(buf.Bytes()[n:]))
	return telegramRequest(ctx, c.Token, method, w.FormDataContentType(), body, size+int64(buf.Len()), nil)
}
