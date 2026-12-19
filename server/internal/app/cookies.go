package app

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

const cookiePath = "state/cookies.txt"
const maxCookies = 4 << 20

func cookiesConfigured() bool {
	f, err := os.Lstat(cookiePath)
	return err == nil && f.Mode().IsRegular() && f.Size() > 0 && f.Size() <= maxCookies
}

// Reject the entire file before replacing a working jar. Never echo file contents.
func validCookies(data []byte) bool {
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return false
	}
	header, body, ok := strings.Cut(string(data), "\n")
	if !ok || (header != "# Netscape HTTP Cookie File" && header != "# HTTP Cookie File") {
		return false
	}
	found := false
	for line := range strings.SplitSeq(body, "\n") {
		if strings.HasPrefix(line, "#HttpOnly_") {
			line = strings.TrimPrefix(line, "#HttpOnly_")
		} else if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.SplitN(line, "\t", 8)
		if len(fields) != 7 || strings.ContainsRune(line, '\r') {
			return false
		}
		domain, subdomains, path, secure, expiry, name := fields[0], fields[1], fields[2], fields[3], fields[4], fields[5]
		if strings.Trim(domain, ".") == "" || strings.ContainsAny(domain, " /\\:@") || !strings.HasPrefix(path, "/") || name == "" {
			return false
		}
		if (subdomains != "TRUE" && subdomains != "FALSE") || (subdomains == "TRUE") != strings.HasPrefix(domain, ".") || (secure != "TRUE" && secure != "FALSE") {
			return false
		}
		if expiry != "" {
			if _, err := strconv.ParseUint(expiry, 10, 63); err != nil {
				return false
			}
		}
		found = true
	}
	return found
}

func uploadCookies(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCookies))
	if err != nil {
		http.Error(w, "Choose a cookies.txt file up to 4 MB.", 413)
		return
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	if !validCookies(data) {
		http.Error(w, "Choose a Netscape cookies.txt file with at least one valid cookie.", 400)
		return
	}
	if writePrivateFile(cookiePath, data) != nil {
		http.Error(w, "Could not save cookies. Check private storage.", 500)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func removeCookies(w http.ResponseWriter, r *http.Request) {
	if err := os.Remove(cookiePath); err != nil && !os.IsNotExist(err) {
		http.Error(w, "Could not remove cookies.", 500)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func cookieArguments(enabled bool) ([]string, func(), error) {
	cleanup := func() {}
	if !enabled {
		return nil, cleanup, nil
	}
	unavailable := errors.New("Server cookies are unavailable.")
	if !cookiesConfigured() {
		return nil, cleanup, unavailable
	}
	data, err := os.ReadFile(cookiePath)
	if err != nil {
		return nil, cleanup, unavailable
	}
	path, err := writeTempFile("", "stash-cookies-*", data)
	if err != nil {
		return nil, cleanup, unavailable
	}
	return []string{"--cookies", path}, func() { os.Remove(path) }, nil
}
