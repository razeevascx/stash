"""Exercise yt-dlp and real aria2c without any network access."""
import http.server
import json
import socketserver
import subprocess
import threading
import time
import urllib.request

payload = b"stash" * 1024


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        assert self.path == "http://example.org/test.mp4"
        self.send_response(200)
        self.send_header("Content-Type", "video/mp4")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)


with socketserver.UnixStreamServer("/tmp/stash.sock", Handler) as proxy:
    threading.Thread(target=proxy.serve_forever, daemon=True).start()
    result = subprocess.run([
        "/opt/stash/media-tool", "yt-dlp", "--ignore-config", "--no-plugin-dirs",
        "--no-cache-dir", "--verbose", "--proxy", "http://127.0.0.1:18493",
        "--downloader", "native", "--downloader", "http:aria2c",
        "--downloader-args", "aria2c:--no-conf=true --no-netrc=true --follow-metalink=false --follow-torrent=false",
        "--retries", "0", "-o", "/tmp/output.mp4", "--", "http://example.org/test.mp4",
    ], capture_output=True, text=True, timeout=30)
    if result.returncode:
        print(result.stderr, result.stdout)
    result.check_returncode()
    assert "Invoking aria2c downloader" in result.stderr
    with open("/tmp/output.mp4", "rb") as f:
        assert f.read() == payload
    proxy.shutdown()

# Check what the UI receives from the actual server in this image.
with subprocess.Popen(["stash"], cwd="/tmp") as server:
    try:
        for attempt in range(50):
            try:
                with urllib.request.urlopen("http://127.0.0.1:8080/events", timeout=3) as events:
                    assert json.loads(events.readline().removeprefix(b"data: "))["aria"]
                break
            except urllib.error.URLError:
                if server.poll() is not None or attempt == 49:
                    raise
                time.sleep(0.1)
    finally:
        server.terminate()
