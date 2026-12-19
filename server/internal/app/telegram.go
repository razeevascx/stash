package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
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
	Temporary bool
	Session   string
	Message   int64 // the user's original message
	Loading   int64 // our "Downloading…" message, replaced when the job finishes
}

const queued = "Queued in Stash."

// pending counts unfinished jobs per loading message (guarded by botMu), so the
// loading message is removed only when the last item of a batch is done.
type loadingKey struct {
	session string
	id      int64
}

func (r telegramReply) key() loadingKey { return loadingKey{r.Session, r.Loading} }

var pending = map[loadingKey]int{}

func pendingAdd(key loadingKey, delta int) {
	if key.id == 0 {
		return
	}
	botMu.Lock()
	defer botMu.Unlock()
	pending[key] += delta
}

// pendingDone records one finished job and reports whether the batch is complete.
func pendingDone(key loadingKey) bool {
	if key.id == 0 {
		return false
	}
	botMu.Lock()
	defer botMu.Unlock()
	n, ok := pending[key]
	if !ok || n <= 1 {
		delete(pending, key)
		return true
	}
	pending[key] = n - 1
	return false
}

const loadingText = "⏳ Downloading…"

type botConfig struct {
	Paused                         bool
	Temporary                      bool
	Token, Username, Session, Code string
	Chat, Offset, Expires          int64
}
type telegramBot struct {
	resume   chan struct{}
	stopPoll context.CancelFunc
	config   botConfig
	ctx      context.Context
	cancel   context.CancelFunc
	offline  bool
}

var botMu sync.Mutex
var bot *telegramBot
var tokenPattern = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]{20,200}$`)
var telegramClient = &http.Client{Transport: outbound.Transport, Timeout: 3 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func storeBot(c botConfig) bool {
	data, err := json.Marshal(c)
	if err != nil || writePrivateFile(telegramPath, data) != nil {
		log.Print("telegram: cannot save settings")
		return false
	}
	return true
}

func startTelegram() {
	data, err := os.ReadFile(telegramPath)
	var c botConfig
	if err == nil && json.Unmarshal(data, &c) == nil && tokenPattern.MatchString(c.Token) && c.Session != "" {
		var offset int64
		if err := db.QueryRow("SELECT offset FROM bot_checkpoint WHERE session=?", c.Session).Scan(&offset); err != nil && !errors.Is(err, sql.ErrNoRows) {
			log.Fatal("Cannot read bot checkpoint")
		}
		c.Offset = max(c.Offset, offset)
		recovered := resumeDeliveries(c.Session)
		botMu.Lock()
		runBot(c)
		botMu.Unlock()
		for _, j := range recovered {
			notifyTelegram(j)
		}
	}
}
func runBot(c botConfig) {
	ctx, cancel := context.WithCancel(context.Background())
	bot = &telegramBot{config: c, ctx: ctx, cancel: cancel, resume: make(chan struct{}, 1)}
	go bot.poll(c)
}

// Never propagate HTTP errors. Telegram embeds the token in the request URL.
// Log only the underlying cause (without the URL) so failures are diagnosable.
func telegramRequest(ctx context.Context, token, method, kind string, body io.Reader, size int64, out any, retry *time.Duration) bool {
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
	if res.StatusCode == http.StatusTooManyRequests && retry != nil {
		var limit struct {
			Parameters struct {
				Seconds int32 `json:"retry_after"`
			}
		}
		if json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&limit) != nil || limit.Parameters.Seconds < 1 {
			limit.Parameters.Seconds = 1
		}
		*retry = time.Duration(limit.Parameters.Seconds) * time.Second
		return false
	}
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
	return err == nil && telegramRequest(ctx, token, method, "application/json", bytes.NewReader(data), int64(len(data)), out, nil)
}

func telegramSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		Action, Token string
		Temporary     bool
	}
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
			clear(pending)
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
	case "storage", "pause", "resume":
		if bot == nil {
			http.Error(w, "Connect a bot first.", 409)
			return
		}
		c := bot.config
		if input.Action == "storage" {
			c.Temporary = input.Temporary
		} else {
			c.Paused = input.Action == "pause"
			if c.Paused {
				c.Code = ""
				c.Expires = 0
			}
		}
		if !storeBot(c) {
			http.Error(w, "Could not save bot settings.", 500)
			return
		}
		bot.config = c
		if c.Paused && bot.stopPoll != nil {
			bot.stopPoll()
		}
		if input.Action == "resume" {
			select {
			case bot.resume <- struct{}{}:
			default:
			}
		}
	case "status":
	default:
		http.Error(w, "Unknown Telegram action.", 400)
		return
	}
	status := map[string]any{}
	if bot != nil {
		c := &bot.config
		status["temporary"] = c.Temporary
		status["username"] = c.Username
		status["paused"] = c.Paused
		status["offline"] = !c.Paused && bot.offline
		status["paired"] = c.Chat != 0
		if c.Chat == 0 && !c.Paused {
			if time.Now().Unix() >= c.Expires {
				c.Code = rand.Text()
				c.Expires = time.Now().Add(10 * time.Minute).Unix()
			}
			status["code"] = c.Code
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
		botMu.Lock()
		if b.config.Paused {
			botMu.Unlock()
			select {
			case <-b.ctx.Done():
				return
			case <-b.resume:
				continue
			}
		}
		pollCtx, stop := context.WithCancel(b.ctx)
		b.stopPoll = stop
		botMu.Unlock()
		var updates []telegramUpdate
		ok := telegramJSON(pollCtx, c.Token, "getUpdates", map[string]any{"offset": c.Offset, "timeout": 18, "limit": 10, "allowed_updates": []string{"message"}}, &updates)
		botMu.Lock()
		b.stopPoll = nil
		interrupted := pollCtx.Err() != nil
		stop()
		b.offline = !ok && !interrupted
		botMu.Unlock()
		if interrupted {
			continue
		}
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
			if !b.receive(u) {
				botMu.Lock()
				paused := b.config.Paused
				botMu.Unlock()
				if paused {
					break
				}
				select {
				case <-b.ctx.Done():
					return
				case <-time.After(5 * time.Second):
				}
				break
			}
			c.Offset = u.ID + 1
		}
	}
}

func (b *telegramBot) receive(u telegramUpdate) bool {
	m := u.Message
	if m.Chat.Type != "private" || m.From.Bot || m.From.ID != m.Chat.ID || m.Chat.ID <= 0 || m.Text == "" {
		return true
	}
	text := strings.TrimSpace(m.Text)
	botMu.Lock()
	c := b.config
	if c.Paused {
		botMu.Unlock()
		return false
	}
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
			telegramMessage(b.ctx, r, m.ID, "Pairing code expired or invalid. Copy a new command from Stash settings.")
		}
		return true
	}
	links := telegramLinks(text)
	if !pairing && len(links) > 0 {
		botMu.Unlock()
		reply := telegramReply{Temporary: c.Temporary, Session: c.Session, Message: m.ID, Loading: telegramSend(b.ctx, c, m.ID, loadingText)}
		entries, notice := resolveEntries(b.ctx, links, inspectPost(false), "", 0)
		if len(entries) > 0 {
			problem := commitTelegram(b.ctx, entries, reply, u.ID+1)
			if problem == queueWriteError {
				telegramDelete(b.ctx, c, reply.Loading)
				return false
			}
			if problem == queued {
				botMu.Lock()
				b.config.Offset = u.ID + 1
				botMu.Unlock()
				if notice != "" {
					telegramMessage(b.ctx, c, m.ID, notice)
				}
				return true
			}
			notice = problem
		}
		telegramFinish(b.ctx, c, reply, notice)
		botMu.Lock()
		c = b.config
		if b.ctx.Err() != nil {
			botMu.Unlock()
			return false
		}
	}
	c.Offset = u.ID + 1
	saved := storeBot(c)
	if saved {
		b.config = c
	}
	botMu.Unlock()
	if !saved || (!pairing && len(links) > 0) {
		return saved
	}
	msg := "Send public links or playlists, one link per line. Files over 50 MB stay in your Stash library."
	if c.Temporary {
		msg = "Send public links or playlists, one link per line. Files are temporary and deleted after the upload attempt. Maximum size: 50 MB."
	}
	telegramMessage(b.ctx, c, m.ID, msg)
	return true
}

func telegramLinks(text string) []string {
	links := strings.Fields(text)
	for _, link := range links {
		if _, ok := outbound.MediaURL(link); !ok {
			return nil
		}
	}
	return links
}

const queueWriteError = "Could not save the download."

func commitTelegram(ctx context.Context, entries []mediaEntry, reply telegramReply, offset int64) string {
	mu.Lock()
	defer mu.Unlock()
	if ctx.Err() != nil {
		return ""
	}
	if free() < reserve {
		return low
	}
	active := activeSources("")
	batch := make([]*Job, 0, len(entries))
	now := time.Now()
	var options DownloadOptions
	if !reply.Temporary {
		options.Folder = "Telegram"
	}
	for i, e := range entries {
		if active[e.link] {
			continue
		}
		active[e.link] = true
		r := reply
		j := newJob(now, i, e.link, clean(e.title), e.mode, options)
		j.Telegram = &r
		batch = append(batch, j)
	}
	if len(batch) == 0 {
		return "This link is already in the queue."
	}
	tx, err := db.Begin()
	if err != nil {
		return queueWriteError
	}
	defer tx.Rollback()
	if offset > 0 {
		if _, err = tx.Exec("INSERT OR REPLACE INTO bot_checkpoint VALUES(?,?)", reply.Session, offset); err != nil {
			return queueWriteError
		}
	}
	if writeJobs(tx, batch) != nil || ctx.Err() != nil || tx.Commit() != nil {
		return queueWriteError
	}
	pendingAdd(reply.key(), len(batch))
	jobs = append(jobs, batch...)
	signal()
	return queued
}

func resumeDeliveries(session string) []*Job {
	for _, j := range jobs {
		if r := j.Telegram; r != nil && r.Session == session && j.active() {
			pendingAdd(r.key(), 1)
		}
	}
	rows, err := db.Query("SELECT id,message,loading,path,title FROM deliveries WHERE session=?", session)
	if err != nil {
		log.Fatal("Cannot read pending uploads")
	}
	defer rows.Close()
	var recovered []*Job
	for rows.Next() {
		r := &telegramReply{Session: session}
		j := &Job{Telegram: r, Status: "complete"}
		if rows.Scan(&j.ID, &r.Message, &r.Loading, &j.File, &j.Title) != nil {
			log.Fatal("Invalid pending upload")
		}
		pendingAdd(r.key(), 1)
		recovered = append(recovered, j)
	}
	if rows.Err() != nil {
		log.Fatal("Cannot restore pending uploads")
	}
	return recovered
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

const uploadsPerSecond = 4

var uploads = make(chan struct{}, uploadsPerSecond)

// All upload attempts share one clock, including retries and document fallback.
type uploadPacer struct {
	mu   sync.Mutex
	next time.Time
}

var uploadClock uploadPacer

func (p *uploadPacer) wait(ctx context.Context) bool {
	for ctx.Err() == nil {
		p.mu.Lock()
		delay := time.Until(p.next)
		if delay <= 0 {
			p.next = time.Now().Add(time.Second / uploadsPerSecond)
			p.mu.Unlock()
			return true
		}
		p.mu.Unlock()
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
	}
	return false
}

func (p *uploadPacer) deferUntil(t time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if t.After(p.next) {
		p.next = t
	}
}

func notifyTelegram(j *Job) {
	if j.Telegram != nil {
		id, r, status, name, title, store := j.ID, *j.Telegram, j.Status, j.File, j.Title, db
		go func() {
			deliverTelegram(context.Background(), r, status, name, title, "")
			if status == "complete" && !r.Temporary {
				if _, err := store.Exec("DELETE FROM deliveries WHERE id=? AND session=?", id, r.Session); err != nil {
					log.Print("Could not acknowledge Telegram delivery")
				}
			}
		}()
	}
}

func deliverTelegram(jobCtx context.Context, r telegramReply, status, name, title, stagedPath string) {
	botMu.Lock()
	b := bot
	if b == nil || b.config.Session != r.Session || b.config.Chat == 0 {
		botMu.Unlock()
		return
	}
	c := b.config
	botMu.Unlock()
	select {
	case uploads <- struct{}{}:
		defer func() { <-uploads }()
	case <-b.ctx.Done():
		return
	case <-jobCtx.Done():
		return
	}
	msg := "Download " + status + "."
	if status == "complete" {
		ctx, cancel := context.WithCancel(b.ctx)
		defer cancel()
		stop := context.AfterFunc(jobCtx, cancel)
		defer stop()
		msg = sendDocument(ctx, c, r.Message, name, stagedPath)
		if jobCtx.Err() != nil {
			return
		}
	}
	// Empty msg means the file was sent. Errors go out as their own message,
	// and the loading message is removed once every item in the batch is done.
	if msg != "" {
		if title != "" {
			msg = title + ": " + msg
		}
		telegramMessage(b.ctx, c, r.Message, msg)
	}
	if pendingDone(r.key()) {
		telegramDelete(b.ctx, c, r.Loading)
	}
}

func sendDocument(ctx context.Context, c botConfig, id int64, name, stagedPath string) string {
	failed := "Could not send the file. Check your Stash library."
	tooLarge := "This file exceeds Telegram’s 50 MB limit. It’s saved in your Stash library."
	var f *os.File
	var err error
	if stagedPath != "" {
		failed = "Could not send the file. Temporary downloads are not saved."
		tooLarge = "This file exceeds Telegram’s 50 MB limit. Temporary downloads are not saved."
		f, err = os.Open(stagedPath)
	} else {
		f, err = os.OpenInRoot(media, name)
	}
	name = filepath.Base(name)
	if err != nil {
		return failed
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return failed
	}
	if info.Size() > telegramLimit {
		return tooLarge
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
	for uploadClock.wait(ctx) {
		body := io.MultiReader(bytes.NewReader(buf.Bytes()[:n]), io.NewSectionReader(f, 0, size), bytes.NewReader(buf.Bytes()[n:]))
		var retry time.Duration
		ok := telegramRequest(ctx, c.Token, method, w.FormDataContentType(), body, size+int64(buf.Len()), nil, &retry)
		if retry == 0 {
			return ok
		}
		uploadClock.deferUntil(time.Now().Add(retry))
	}
	return false
}
