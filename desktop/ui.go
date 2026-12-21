package main

// The local Crew Link page (http://127.0.0.1:47911). It only listens on this PC, and every change needs the
// X-CrewLink header, which other websites can't send to it.

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"
)

const uiAddr = "127.0.0.1:47911"

//go:embed ui/index.html
var indexHTML []byte

func (a *App) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; connect-src 'self'; media-src 'self' blob:")
		_, _ = w.Write(indexHTML)
	})
	serveAsset(mux)
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.State()) })
	mux.HandleFunc("GET /api/controls", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.Controls()) })
	mux.HandleFunc("GET /api/ship", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.Dashboard()) })
	mux.HandleFunc("GET /api/insights", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.Insights()) })
	mux.HandleFunc("GET /api/voice/eleven", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.ElevenStatus()) })
	mux.HandleFunc("GET /api/tts", func(w http.ResponseWriter, r *http.Request) {
		if !localOrigin(r) {
			http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
			return
		}
		a.serveTTS(w, r)
	})
	// Stream overlay: a transparent page for an OBS browser source on this PC.
	mux.HandleFunc("GET /overlay", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(overlayHTML)
	})
	mux.HandleFunc("GET /api/overlay", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.Overlay()) })

	post := func(path string, fn func(r *http.Request) (any, error)) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-CrewLink") != "1" || !localOrigin(r) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			out, err := fn(r)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				writeJSON(w, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, out)
		})
	}
	post("/api/share", func(r *http.Request) (any, error) {
		var s ShareGroups
		if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
			return nil, err
		}
		return nil, a.cfg.Update(func(c *Config) { c.Share = s })
	})
	post("/api/pause", func(r *http.Request) (any, error) {
		var b struct{ Paused bool }
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			return nil, err
		}
		return nil, a.cfg.Update(func(c *Config) { c.Paused = b.Paused })
	})
	post("/api/medic", func(r *http.Request) (any, error) {
		var b struct{ On bool }
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			return nil, err
		}
		a.tr.SetMedic(b.On, time.Now())
		return nil, nil
	})
	post("/api/link/start", func(r *http.Request) (any, error) { return a.StartLink() })
	post("/api/link/cancel", func(r *http.Request) (any, error) { a.CancelLink(); return nil, nil })
	post("/api/unlink", func(r *http.Request) (any, error) { a.Unlink(); return nil, nil })
	post("/api/device-name", func(r *http.Request) (any, error) {
		var b struct{ Name string }
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			return nil, err
		}
		n := strings.TrimSpace(b.Name)
		if len(n) > 60 {
			n = n[:60]
		}
		return nil, a.cfg.Update(func(c *Config) { c.DeviceName = n })
	})
	post("/api/game-dir", func(r *http.Request) (any, error) {
		var b struct{ Dir string }
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			return nil, err
		}
		err := a.cfg.Update(func(c *Config) { c.GameDir = strings.TrimSpace(b.Dir) })
		a.refreshGame()
		return nil, err
	})
	post("/api/passphrase", func(r *http.Request) (any, error) {
		var b struct{ Passphrase string }
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			return nil, err
		}
		p := strings.TrimSpace(b.Passphrase)
		if len(p) > 200 {
			return nil, errors.New("that passphrase is too long")
		}
		return nil, a.cfg.Update(func(c *Config) { c.Passphrase = p })
	})
	post("/api/enable-telemetry", func(r *http.Request) (any, error) {
		a.refreshGame()
		a.mu.Lock()
		chs := append([]GameChannel(nil), a.chans...)
		a.mu.Unlock()
		done, err := enableTelemetry(chs)
		return map[string]any{"done": done}, err
	})
	// Game actions: only from a button press on this page (POST with X-CrewLink from this page's own origin).
	post("/api/trigger", func(r *http.Request) (any, error) {
		var b struct {
			Name   string
			HoldMs uint32
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			return nil, err
		}
		return nil, a.Trigger(b.Name, b.HoldMs)
	})
	post("/api/favourite", func(r *http.Request) (any, error) {
		var b struct {
			Name string
			On   bool
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			return nil, err
		}
		return nil, a.ToggleFavourite(b.Name, b.On)
	})
	post("/api/voice/eleven", func(r *http.Request) (any, error) {
		var b struct{ Key, Voice *string }
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			return nil, err
		}
		return a.ElevenStatus(), a.SetEleven(r.Context(), b.Key, b.Voice)
	})
	post("/api/alert-rules", func(r *http.Request) (any, error) {
		var b AlertRules
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			return nil, err
		}
		if b.QuantumLead < 3 || b.QuantumLead > 60 {
			b.QuantumLead = 10
		}
		return nil, a.cfg.Update(func(c *Config) { c.Alerts = &b })
	})
	post("/api/update/check", func(r *http.Request) (any, error) { a.checkUpdate(r.Context()); return nil, nil })
	post("/api/update/apply", func(r *http.Request) (any, error) { return nil, a.ApplyUpdate() })
	post("/api/remote", func(r *http.Request) (any, error) {
		var b struct{ On bool }
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			return nil, err
		}
		return nil, a.cfg.Update(func(c *Config) { c.Remote = b.On })
	})
	post("/api/remote/code", func(r *http.Request) (any, error) {
		code, err := a.NewPairingCode()
		return map[string]string{"code": code}, err
	})
	post("/api/remote/remove", func(r *http.Request) (any, error) {
		var b struct{ ID string }
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			return nil, err
		}
		return nil, a.RemoveDevice(b.ID)
	})
	post("/api/import-logs", func(r *http.Request) (any, error) { return nil, a.ImportOldLogs() })
	post("/api/open-web", func(r *http.Request) (any, error) { a.openURL(a.web); return nil, nil })
	post("/api/quit", func(r *http.Request) (any, error) {
		go func() { time.Sleep(200 * time.Millisecond); a.Quit() }()
		return nil, nil
	})
	return mux
}

func localOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return o == "" || o == "http://"+uiAddr || o == "http://localhost:47911"
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

// serveUI starts the local page. If another Crew Link is already running, it returns false.
func (a *App) serveUI(ctx context.Context) (bool, error) {
	ln, err := net.Listen("tcp", uiAddr)
	if err != nil {
		return false, nil
	}
	srv := &http.Server{Handler: a.handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	go func() { _ = srv.Serve(ln) }()
	return true, nil
}
