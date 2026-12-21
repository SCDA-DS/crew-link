package main

// Tablet mode: an opt-in second page on the home network (port 47912) with only the Ship controls, so a tablet or
// phone can be a button box. Off by default. A device must be paired first with a 6-digit code shown on this PC's
// Crew Link page (valid 5 minutes, 5 tries); pairing gives it a random token kept as a cookie, and only its hash is
// stored here. Only private (home-network) addresses are answered. The game connection stays on 127.0.0.1 — the tablet
// talks to Crew Link, never to the game — and every action is still a button press by the player.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	remotePort   = 47912
	remoteCookie = "crewlink_remote"
	codeLife     = 5 * time.Minute
	codeTries    = 5
)

//go:embed ui/remote.html
var remoteHTML []byte

//go:embed ui/controls.js
var controlsJS []byte

//go:embed ui/controls.css
var controlsCSS []byte

//go:embed ui/dash.js
var dashJS []byte

//go:embed ui/dash.css
var dashCSS []byte

//go:embed ui/overlay.html
var overlayHTML []byte

//go:embed ui/insights.js
var insightsJS []byte

//go:embed ui/hud.js
var hudJS []byte

// RemoteDevice is a paired tablet or phone. Only the token's hash is kept.
type RemoteDevice struct {
	ID    string    `json:"id"`
	Hash  string    `json:"hash"`
	Name  string    `json:"name"`
	Added time.Time `json:"added"`
}

type remoteHub struct {
	mu       sync.Mutex
	code     string
	codeExp  time.Time
	tries    int
	srv      *http.Server
	listenOK bool
	err      string
}

func hashToken(t string) string { s := sha256.Sum256([]byte(t)); return hex.EncodeToString(s[:]) }

func (a *App) hub() *remoteHub { return a.remote } // set in newApp; never takes a.mu (State holds it)

// lanAddresses lists this PC's home-network IPv4 addresses, for the URL to type on the tablet.
func lanAddresses() []string {
	var out []string
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, ad := range addrs {
			if n, ok := ad.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
				out = append(out, n.IP.String())
			}
		}
	}
	return out
}

// homeNetwork reports whether a request comes from this PC or a private (home-network) address.
func homeNetwork(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast())
}

// remoteState is shown on this PC's page.
func (a *App) remoteState() map[string]any {
	h := a.hub()
	cfg := a.cfg.Get()
	h.mu.Lock()
	defer h.mu.Unlock()
	devs := []map[string]any{}
	for _, d := range cfg.RemoteDevices {
		devs = append(devs, map[string]any{"id": d.ID, "name": d.Name, "added": d.Added.Format(time.RFC3339)})
	}
	urls := []string{}
	if cfg.Remote {
		for _, ip := range lanAddresses() {
			urls = append(urls, fmt.Sprintf("http://%s:%d", ip, remotePort))
		}
	}
	st := map[string]any{"on": cfg.Remote, "listening": h.listenOK, "error": h.err, "urls": urls, "devices": devs}
	if h.code != "" && time.Now().Before(h.codeExp) {
		st["code"], st["code_seconds"] = h.code, int(time.Until(h.codeExp).Seconds())
	}
	return st
}

// NewPairingCode makes a fresh 6-digit code (replacing any earlier one).
func (a *App) NewPairingCode() (string, error) {
	if !a.cfg.Get().Remote {
		return "", errors.New("switch on tablet access first")
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	h := a.hub()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.code, h.codeExp, h.tries = fmt.Sprintf("%06d", n.Int64()), time.Now().Add(codeLife), 0
	return h.code, nil
}

// pair checks a code from a tablet and, if right, returns a new device token.
func (a *App) pair(code, name string) (string, error) {
	h := a.hub()
	h.mu.Lock()
	if h.code == "" || time.Now().After(h.codeExp) {
		h.mu.Unlock()
		return "", errors.New("no pairing code is active — make one on the PC's Crew Link page")
	}
	h.tries++
	ok := subtle.ConstantTimeCompare([]byte(strings.TrimSpace(code)), []byte(h.code)) == 1
	if !ok {
		if h.tries >= codeTries {
			h.code = ""
		}
		h.mu.Unlock()
		return "", errors.New("wrong code")
	}
	h.code = "" // one device per code
	h.mu.Unlock()

	tb := make([]byte, 32)
	if _, err := rand.Read(tb); err != nil {
		return "", err
	}
	token := hex.EncodeToString(tb)
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Tablet"
	}
	if len(name) > 40 {
		name = name[:40]
	}
	hash := hashToken(token)
	err := a.cfg.Update(func(c *Config) {
		if len(c.RemoteDevices) >= 10 {
			c.RemoteDevices = c.RemoteDevices[1:]
		}
		c.RemoteDevices = append(c.RemoteDevices, RemoteDevice{ID: hash[:8], Hash: hash, Name: name, Added: time.Now()})
	})
	return token, err
}

// pairedDevice returns the paired device a request comes from, if any.
func (a *App) pairedDevice(r *http.Request) *RemoteDevice {
	c, err := r.Cookie(remoteCookie)
	if err != nil || len(c.Value) != 64 {
		return nil
	}
	hash := hashToken(c.Value)
	for _, d := range a.cfg.Get().RemoteDevices {
		if subtle.ConstantTimeCompare([]byte(d.Hash), []byte(hash)) == 1 {
			d := d
			return &d
		}
	}
	return nil
}

// RemoveDevice unpairs a device.
func (a *App) RemoveDevice(id string) error {
	return a.cfg.Update(func(c *Config) {
		out := c.RemoteDevices[:0]
		for _, d := range c.RemoteDevices {
			if d.ID != id {
				out = append(out, d)
			}
		}
		c.RemoteDevices = out
	})
}

func serveAsset(mux *http.ServeMux) {
	mux.HandleFunc("GET /controls.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(controlsJS)
	})
	mux.HandleFunc("GET /controls.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(controlsCSS)
	})
	mux.HandleFunc("GET /dash.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(dashJS)
	})
	mux.HandleFunc("GET /hud.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(hudJS)
	})
	mux.HandleFunc("GET /insights.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(insightsJS)
	})
	mux.HandleFunc("GET /dash.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(dashCSS)
	})
}

// remoteHandler serves the tablet page. Changes need the X-CrewLink header, a same-origin request and a paired device.
func (a *App) remoteHandler() http.Handler {
	mux := http.NewServeMux()
	serveAsset(mux)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; connect-src 'self'; media-src 'self' blob:")
		_, _ = w.Write(remoteHTML)
	})
	mux.HandleFunc("GET /api/remote/me", func(w http.ResponseWriter, r *http.Request) {
		d := a.pairedDevice(r)
		if d == nil {
			writeJSON(w, map[string]any{"paired": false})
			return
		}
		writeJSON(w, map[string]any{"paired": true, "name": d.Name})
	})
	mux.HandleFunc("GET /api/controls", func(w http.ResponseWriter, r *http.Request) {
		if a.pairedDevice(r) == nil {
			http.Error(w, `{"error":"not paired"}`, http.StatusUnauthorized)
			return
		}
		writeJSON(w, a.Controls())
	})
	mux.HandleFunc("GET /api/voice/eleven", func(w http.ResponseWriter, r *http.Request) {
		if a.pairedDevice(r) == nil {
			http.Error(w, `{"error":"not paired"}`, http.StatusUnauthorized)
			return
		}
		st := a.ElevenStatus()
		delete(st, "voices")
		writeJSON(w, st)
	})
	mux.HandleFunc("GET /api/tts", func(w http.ResponseWriter, r *http.Request) {
		if a.pairedDevice(r) == nil {
			http.Error(w, `{"error":"not paired"}`, http.StatusUnauthorized)
			return
		}
		a.serveTTS(w, r)
	})
	mux.HandleFunc("GET /api/overlay", func(w http.ResponseWriter, r *http.Request) {
		if a.pairedDevice(r) == nil {
			http.Error(w, `{"error":"not paired"}`, http.StatusUnauthorized)
			return
		}
		writeJSON(w, a.Overlay())
	})
	mux.HandleFunc("GET /api/insights", func(w http.ResponseWriter, r *http.Request) {
		if a.pairedDevice(r) == nil {
			http.Error(w, `{"error":"not paired"}`, http.StatusUnauthorized)
			return
		}
		writeJSON(w, a.Insights())
	})
	mux.HandleFunc("GET /api/ship", func(w http.ResponseWriter, r *http.Request) {
		if a.pairedDevice(r) == nil {
			http.Error(w, `{"error":"not paired"}`, http.StatusUnauthorized)
			return
		}
		writeJSON(w, a.Dashboard())
	})
	post := func(path string, needPaired bool, fn func(w http.ResponseWriter, r *http.Request) (any, error)) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			if o := r.Header.Get("Origin"); r.Header.Get("X-CrewLink") != "1" || (o != "" && o != "http://"+r.Host) {
				http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
				return
			}
			if needPaired && a.pairedDevice(r) == nil {
				http.Error(w, `{"error":"this device isn't paired any more — pair it again"}`, http.StatusUnauthorized)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			v, err := fn(w, r)
			if err != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, v)
		})
	}
	post("/api/remote/pair", false, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Code, Name string }
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			return nil, err
		}
		token, err := a.pair(b.Code, b.Name)
		if err != nil {
			return nil, err
		}
		http.SetCookie(w, &http.Cookie{Name: remoteCookie, Value: token, Path: "/", HttpOnly: true,
			SameSite: http.SameSiteStrictMode, MaxAge: 365 * 24 * 3600})
		return map[string]any{"paired": true}, nil
	})
	post("/api/trigger", true, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Name   string
			HoldMs uint32
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			return nil, err
		}
		return nil, a.Trigger(b.Name, b.HoldMs)
	})
	post("/api/favourite", true, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Name string
			On   bool
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			return nil, err
		}
		return nil, a.ToggleFavourite(b.Name, b.On)
	})
	// Home network only.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !homeNetwork(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// remoteLoop starts or stops the tablet page to match the setting.
func (a *App) remoteLoop(ctx context.Context) {
	h := a.hub()
	for ctx.Err() == nil {
		want := a.cfg.Get().Remote
		h.mu.Lock()
		running := h.srv != nil
		h.mu.Unlock()
		switch {
		case want && !running:
			ln, err := net.Listen("tcp", fmt.Sprintf(":%d", remotePort))
			h.mu.Lock()
			if err != nil {
				h.err, h.listenOK = "couldn't open the tablet page: "+err.Error(), false
			} else {
				h.srv = &http.Server{Handler: a.remoteHandler(), ReadHeaderTimeout: 5 * time.Second}
				h.err, h.listenOK = "", true
				go func(s *http.Server) { _ = s.Serve(ln) }(h.srv)
			}
			h.mu.Unlock()
		case !want && running:
			h.mu.Lock()
			_ = h.srv.Close()
			h.srv, h.listenOK, h.code = nil, false, ""
			h.mu.Unlock()
		}
		sleep(ctx, 2*time.Second)
	}
	h.mu.Lock()
	if h.srv != nil {
		_ = h.srv.Close()
	}
	h.mu.Unlock()
}
