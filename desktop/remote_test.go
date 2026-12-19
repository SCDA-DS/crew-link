package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewerVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.8.0", "0.7.0", true}, {"0.10.0", "0.9.9", true}, {"0.7.0", "0.7.0", false}, {"0.6.1", "0.7.0", false}, {"1.0", "0.99.9", true}} {
		if newerVersion(c.a, c.b) != c.want {
			t.Errorf("%s > %s should be %v", c.a, c.b, c.want)
		}
	}
}

func TestUpdateDownloadIsVerified(t *testing.T) {
	exe := []byte("MZ new crew link")
	sum := sha256.Sum256(exe)
	good := hex.EncodeToString(sum[:])
	published := good
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/download/version.json":
			_, _ = w.Write([]byte(`{"version":"9.9.9","sha256":"` + published + `","file":"CrewLink.exe"}`))
		case "/download/CrewLink.exe":
			_, _ = w.Write(exe)
		}
	}))
	defer srv.Close()
	base := srv.URL + "/download/"
	r, err := fetchRelease(context.Background(), base)
	if err != nil || r.Version != "9.9.9" {
		t.Fatal(r, err)
	}
	if b, err := downloadVerified(context.Background(), base, r); err != nil || string(b) != string(exe) {
		t.Fatal(err)
	}
	r.SHA256 = strings.Repeat("0", 64)
	if _, err := downloadVerified(context.Background(), base, r); err == nil {
		t.Fatal("a download that doesn't match the published hash must be refused")
	}
	published = "../evil"
	if _, err := fetchRelease(context.Background(), base); err == nil {
		t.Fatal("bad version.json accepted")
	}

	app := newApp(loadConfig(t.TempDir()), newSupa())
	app.web = srv.URL
	published = good
	app.checkUpdate(context.Background())
	if !app.update.Available || app.update.Latest != "9.9.9" {
		t.Fatalf("%+v", app.update)
	}
}

func TestSwapExe(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "CrewLink.exe")
	_ = os.WriteFile(exe, []byte("old"), 0o755)
	if err := swapExe(exe, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Fatal("not swapped")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "CrewLink.old.exe")); string(b) != "old" {
		t.Fatal("old version not kept for cleanup")
	}
}

func TestTabletPairing(t *testing.T) {
	app := newApp(loadConfig(t.TempDir()), newSupa())
	h := app.remoteHandler()
	do := func(method, path, body, from, cookie, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://192.168.1.5:47912"+path, strings.NewReader(body))
		req.RemoteAddr = from + ":5555"
		if method == "POST" {
			req.Header.Set("X-CrewLink", "1")
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: remoteCookie, Value: cookie})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	const tab = "192.168.1.20"
	if w := do("GET", "/", "", "203.0.113.9", "", ""); w.Code != 403 {
		t.Fatalf("internet address answered: %d", w.Code)
	}
	if w := do("GET", "/api/controls", "", tab, "", ""); w.Code != 401 {
		t.Fatalf("unpaired controls: %d", w.Code)
	}
	if w := do("POST", "/api/trigger", `{"Name":"v_lights"}`, tab, "", ""); w.Code != 401 {
		t.Fatalf("unpaired trigger: %d", w.Code)
	}
	// No code until the PC makes one (and only with tablet access on).
	if _, err := app.NewPairingCode(); err == nil {
		t.Fatal("code made while tablet access is off")
	}
	_ = app.cfg.Update(func(c *Config) { c.Remote = true })
	code, _ := app.NewPairingCode()
	for i := 0; i < codeTries; i++ {
		if w := do("POST", "/api/remote/pair", `{"Code":"000000x","Name":"x"}`, tab, "", ""); w.Code != 400 {
			t.Fatalf("wrong code accepted: %d", w.Code)
		}
	}
	if w := do("POST", "/api/remote/pair", `{"Code":"`+code+`","Name":"Chair tablet"}`, tab, "", ""); w.Code != 400 {
		t.Fatal("code should be dead after too many wrong tries")
	}
	code, _ = app.NewPairingCode()
	if w := do("POST", "/api/remote/pair", `{"Code":"`+code+`"}`, tab, "", "http://evil.example"); w.Code != 403 {
		t.Fatalf("pairing from another site: %d", w.Code)
	}
	w := do("POST", "/api/remote/pair", `{"Code":"`+code+`","Name":"Chair tablet"}`, tab, "", "http://192.168.1.5:47912")
	if w.Code != 200 {
		t.Fatalf("pair: %d %s", w.Code, w.Body)
	}
	var token string
	for _, c := range w.Result().Cookies() {
		if c.Name == remoteCookie {
			token = c.Value
			if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
				t.Fatal("cookie must be HttpOnly and SameSite=Strict")
			}
		}
	}
	if len(token) != 64 {
		t.Fatal("no token")
	}
	devs := app.cfg.Get().RemoteDevices
	if len(devs) != 1 || devs[0].Name != "Chair tablet" || strings.Contains(devs[0].Hash, token) {
		t.Fatalf("stored: %+v", devs)
	}
	if w := do("POST", "/api/remote/pair", `{"Code":"`+code+`"}`, "192.168.1.21", "", ""); w.Code != 400 {
		t.Fatal("a code pairs one device only")
	}
	if w := do("GET", "/api/controls", "", tab, token, ""); w.Code != 200 {
		t.Fatalf("paired controls: %d", w.Code)
	}
	if w := do("POST", "/api/trigger", `{"Name":"v_lights"}`, tab, token, "http://evil.example"); w.Code != 403 {
		t.Fatalf("cross-site trigger: %d", w.Code)
	}
	if w := do("POST", "/api/trigger", `{"Name":"v_lights"}`, tab, token, ""); w.Code != 400 || !strings.Contains(w.Body.String(), "isn't connected") {
		t.Fatalf("trigger should reach the app (not connected here): %d %s", w.Code, w.Body)
	}
	_ = app.RemoveDevice(devs[0].ID)
	if w := do("GET", "/api/controls", "", tab, token, ""); w.Code != 401 {
		t.Fatal("removed device still works")
	}
	// The tablet page never exposes the PC page's settings.
	for _, p := range []string{"/api/state", "/api/share", "/api/unlink", "/api/remote", "/api/remote/code"} {
		if w := do("POST", p, `{}`, tab, token, ""); w.Code != 404 && w.Code != 405 {
			t.Fatalf("%s reachable from the tablet: %d", p, w.Code)
		}
	}
}
