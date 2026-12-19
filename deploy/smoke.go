// Run in a disposable container with --network none and a writable /tmp.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"time"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := os.Chdir("/tmp"); err != nil {
		log.Fatal(err)
	}
	l, err := net.Listen("unix", "/tmp/stash.sock")
	if err != nil {
		log.Fatal(err)
	}
	media := bytes.Repeat([]byte("stash"), 1024)
	image := append([]byte("\x89PNG\r\n\x1a\n"), media...)
	proxy := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.String() {
		case "http://example.org/test.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.Write(media)
		case "http://example.org/test.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(image)
		default:
			http.Error(w, "unexpected URL", 400)
		}
	})}
	go proxy.Serve(l)
	check := func(name string, want []byte, args ...string) []byte {
		cmd := exec.CommandContext(ctx, "/opt/stash/guard", args...)
		if name == "direct.mp4" {
			cmd.Stdin = bytes.NewBufferString(`{"id":"media","title":"media","extractor":"generic","extractor_key":"Generic","url":"http://example.org/test.mp4","webpage_url":"http://example.org/test.mp4","ext":"mp4","protocol":"http","format_id":"mp4","filesize":5120}`)
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			log.Fatalf("%s: %v %s", name, err, out)
		}
		data, err := os.ReadFile(name)
		if err != nil || !bytes.Equal(data, want) {
			log.Fatalf("%s: invalid output %v", name, err)
		}
		fmt.Println(name, "verified")
		return out
	}
	const addr = "http://127.0.0.1:18493"
	for _, engine := range []string{"native", "http:aria2c"} {
		name := engine + ".mp4"
		out := check(name, media, "yt-dlp", "--ignore-config", "--no-plugin-dirs", "--no-cache-dir", "--verbose", "--proxy", addr, "--downloader", engine, "--downloader-args", "aria2c:--no-conf=true --no-netrc=true --follow-metalink=false --follow-torrent=false", "--retries", "0", "-o", name, "--", "http://example.org/test.mp4")
		if bytes.Contains(out, []byte("Invoking aria2c downloader")) != (engine == "http:aria2c") {
			log.Fatal("unexpected downloader")
		}
	}
	check("direct.mp4", media, "yt-dlp", "--ignore-config", "--no-plugin-dirs", "--no-cache-dir", "--proxy", addr, "--no-simulate", "--load-info-json", "-", "-o", "direct.mp4")
	check("item.png", image, "gallery-dl", "--config-ignore", "--no-input", "--no-postprocessors", "--cache-file", ":memory:", "--proxy", addr, "-o", "extractor.proxy-env=false", "-o", "extractor.modules=directlink", "--no-mtime", "-D", ".", "-f", "item.png", "--", "http://example.org/test.png")
	proxy.Close()
	verifyServer(ctx)
}

func verifyServer(ctx context.Context) {
	server := exec.CommandContext(ctx, "stash")
	server.Stderr = os.Stderr
	if err := server.Start(); err != nil {
		log.Fatal(err)
	}
	defer func() { server.Process.Kill(); server.Wait() }()
	client := http.Client{Timeout: 3 * time.Second}
	for range 50 {
		res, err := client.Get("http://127.0.0.1:8080/events")
		if err != nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		defer res.Body.Close()
		var state struct{ Aria bool }
		line, err := bufio.NewReader(res.Body).ReadBytes('\n')
		if err != nil || json.Unmarshal(bytes.TrimPrefix(line, []byte("data: ")), &state) != nil || !state.Aria {
			log.Fatal("aria2c unavailable")
		}
		return
	}
	log.Fatal("Stash did not start")
}
