package app

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestCookieUpload(t *testing.T) {
	setup(t)
	must(t, os.Mkdir("state", 0700))
	jar := "# Netscape HTTP Cookie File\n#HttpOnly_.example.org\tTRUE\t/\tTRUE\t0\tfixture\tsample\n"
	upload := func(body string) int { return request("POST", "/api/cookies", body).Code }
	r := httptest.NewRequest("POST", "/api/cookies", strings.NewReader(jar))
	w := httptest.NewRecorder()
	routes(os.DirFS(".")).ServeHTTP(w, r)
	if w.Code != 403 || cookiesConfigured() {
		t.Fatal("accepted upload without Stash header")
	}
	if upload("\ufeff"+strings.ReplaceAll(jar, "\n", "\r\n")) != 204 || !cookiesConfigured() {
		t.Fatal("upload failed")
	}
	info, err := os.Stat(cookiePath)
	must(t, err)
	if info.Mode().Perm()&0077 != 0 {
		t.Fatal("cookie file permissions")
	}
	for _, bad := range []string{"", "# Netscape HTTP Cookie File\n", jar + "incomplete", strings.Replace(jar, "TRUE", "FALSE", 1), strings.Repeat("x", maxCookies+1)} {
		if upload(bad) < 400 {
			t.Fatal("invalid replacement accepted")
		}
		data, err := os.ReadFile(cookiePath)
		must(t, err)
		if string(data) != jar {
			t.Fatal("invalid upload changed existing file")
		}
	}
	if upload(strings.Replace(jar, "sample", "replacement", 1)) != 204 {
		t.Fatal("replacement failed")
	}
	if request("POST", "/api/remove-cookies", "{}").Code != 204 || cookiesConfigured() {
		t.Fatal("removal failed")
	}
}
