package main

// ElevenLabs voices for spoken alerts (optional). The player pastes their own ElevenLabs API key into this PC's
// Crew Link page; it stays in this PC's settings and is only ever sent to api.elevenlabs.io. Each phrase is turned into
// audio once and kept in a cache folder, so repeated alerts cost nothing and play instantly. When the key is missing or
// wrong, the credits run out or ElevenLabs can't be reached, /api/tts says so and the page falls back to the device's
// own voice.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	elevenAPI       = "https://api.elevenlabs.io"
	elevenModel     = "eleven_flash_v2_5" // fast and the cheapest per character
	elevenMaxText   = 220
	elevenPerMinute = 20 // new (uncached) phrases per minute, so nothing can burn through credits
)

// ElevenVoice is one voice in the player's ElevenLabs library.
type ElevenVoice struct {
	ID       string `json:"voice_id"`
	Name     string `json:"name"`
	Category string `json:"category,omitempty"`
	Accent   string `json:"accent,omitempty"`
	Gender   string `json:"gender,omitempty"`
	Preview  string `json:"preview_url,omitempty"`
}

type elevenState struct {
	mu        sync.Mutex
	client    *http.Client
	base      string
	voices    []ElevenVoice
	used      int64
	limit     int64
	resetAt   int64
	tier      string
	err       string    // last problem, in words
	exhausted time.Time // out of credits (or key refused): don't try again until this time
	checked   time.Time
	recent    []time.Time // uncached requests, for the per-minute limit
}

func newEleven() *elevenState {
	return &elevenState{client: &http.Client{Timeout: 20 * time.Second}, base: elevenAPI}
}

func (a *App) ttsDir() string { return filepath.Join(configDirFor(a.cfg), "tts") }

// elevenErr turns an ElevenLabs reply into plain words, and says whether to stop using it for a while.
func elevenErr(status int, body []byte) (msg string, pause time.Duration) {
	var j struct {
		Detail json.RawMessage `json:"detail"`
	}
	_ = json.Unmarshal(body, &j)
	detail := strings.ToLower(string(j.Detail))
	switch {
	case strings.Contains(detail, "quota_exceeded") || strings.Contains(detail, "credits") || status == 402:
		return "your ElevenLabs credits have run out for this month — using the device voice until they reset", time.Hour
	case status == 401:
		return "ElevenLabs didn't accept the API key", 24 * time.Hour
	case strings.Contains(detail, "missing_permissions"):
		return "the ElevenLabs key needs the Text to Speech and Voices (read) permissions", 24 * time.Hour
	case status == 429:
		return "ElevenLabs is busy — using the device voice for a moment", time.Minute
	case strings.Contains(detail, "voice_not_found"):
		return "that ElevenLabs voice isn't in your library any more — pick another", 24 * time.Hour
	}
	return fmt.Sprintf("ElevenLabs error %d", status), 5 * time.Minute
}

func (e *elevenState) do(ctx context.Context, key, method, path string, body any) ([]byte, int, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, e.base+path, rd)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("xi-api-key", key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := e.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return b, res.StatusCode, err
}

// refresh reads the player's credits and voice list.
func (a *App) elevenRefresh(ctx context.Context) {
	cfg := a.cfg.Get()
	e := a.eleven
	if cfg.ElevenKey == "" {
		e.mu.Lock()
		e.voices, e.err, e.limit, e.used = nil, "", 0, 0
		e.mu.Unlock()
		return
	}
	sub, st, err := e.do(ctx, cfg.ElevenKey, "GET", "/v1/user/subscription", nil)
	var s struct {
		Tier      string `json:"tier"`
		Used      int64  `json:"character_count"`
		Limit     int64  `json:"character_limit"`
		NextReset int64  `json:"next_character_count_reset_unix"`
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.checked = time.Now()
	if err != nil {
		e.err = "can't reach ElevenLabs — using the device voice"
		return
	}
	if st == 200 && json.Unmarshal(sub, &s) == nil {
		e.used, e.limit, e.resetAt, e.tier = s.Used, s.Limit, s.NextReset, s.Tier
		if s.Limit > 0 && s.Used >= s.Limit {
			e.err, e.exhausted = "your ElevenLabs credits have run out for this month — using the device voice until they reset", time.Now().Add(time.Hour)
		} else if time.Now().After(e.exhausted) || e.err == "" {
			e.err = ""
		}
	} else if st == 401 {
		msg, pause := elevenErr(st, sub)
		e.err, e.exhausted = msg, time.Now().Add(pause)
		return
	}
	e.mu.Unlock()
	vb, vst, err := e.do(ctx, cfg.ElevenKey, "GET", "/v1/voices", nil)
	e.mu.Lock()
	if err == nil && vst == 200 {
		var v struct {
			Voices []struct {
				ID       string            `json:"voice_id"`
				Name     string            `json:"name"`
				Category string            `json:"category"`
				Labels   map[string]string `json:"labels"`
				Preview  string            `json:"preview_url"`
			} `json:"voices"`
		}
		if json.Unmarshal(vb, &v) == nil {
			e.voices = e.voices[:0]
			for _, x := range v.Voices {
				e.voices = append(e.voices, ElevenVoice{ID: x.ID, Name: x.Name, Category: x.Category, Accent: x.Labels["accent"], Gender: x.Labels["gender"], Preview: x.Preview})
			}
		}
	} else if vst != 0 && vst != 200 {
		msg, _ := elevenErr(vst, vb)
		e.err = msg
	}
}

// ElevenStatus is shown on the page (never the key itself).
func (a *App) ElevenStatus() map[string]any {
	cfg := a.cfg.Get()
	e := a.eleven
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]any{"has_key": cfg.ElevenKey != "", "voice": cfg.ElevenVoice, "error": e.err,
		"usable": cfg.ElevenKey != "" && cfg.ElevenVoice != "" && time.Now().After(e.exhausted)}
	if e.limit > 0 {
		out["credits_used"], out["credits_limit"], out["tier"] = e.used, e.limit, e.tier
		if e.resetAt > 0 {
			out["resets_at"] = e.resetAt * 1000
		}
	}
	if cfg.ElevenKey != "" {
		out["voices"] = append([]ElevenVoice(nil), e.voices...)
	}
	return out
}

// elevenLoop keeps the credit count fresh while a key is set.
func (a *App) elevenLoop(ctx context.Context) {
	for ctx.Err() == nil {
		if a.cfg.Get().ElevenKey != "" {
			c, cancel := context.WithTimeout(ctx, 20*time.Second)
			a.elevenRefresh(c)
			cancel()
		}
		sleep(ctx, 10*time.Minute)
	}
}

var errTTSUnavailable = errors.New("unavailable")

// TTS returns MP3 audio for a phrase: from the cache, else from ElevenLabs. errTTSUnavailable (with a reason) means
// "use the device voice".
func (a *App) TTS(ctx context.Context, text string) ([]byte, error) {
	text = strings.TrimSpace(text)
	if text == "" || len([]rune(text)) > elevenMaxText {
		return nil, fmt.Errorf("%w: text must be 1–%d characters", errTTSUnavailable, elevenMaxText)
	}
	cfg := a.cfg.Get()
	if cfg.ElevenKey == "" || cfg.ElevenVoice == "" {
		return nil, fmt.Errorf("%w: no ElevenLabs key or voice", errTTSUnavailable)
	}
	sum := sha256.Sum256([]byte(cfg.ElevenVoice + "\x00" + elevenModel + "\x00" + text))
	path := filepath.Join(a.ttsDir(), hex.EncodeToString(sum[:16])+".mp3")
	if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
		return b, nil // cached: free
	}
	e := a.eleven
	e.mu.Lock()
	if time.Now().Before(e.exhausted) {
		why := e.err
		e.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", errTTSUnavailable, why)
	}
	cut := time.Now().Add(-time.Minute)
	keep := e.recent[:0]
	for _, t := range e.recent {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	e.recent = keep
	if len(e.recent) >= elevenPerMinute {
		e.mu.Unlock()
		return nil, fmt.Errorf("%w: too many new phrases this minute", errTTSUnavailable)
	}
	e.recent = append(e.recent, time.Now())
	e.mu.Unlock()

	body := map[string]any{"text": text, "model_id": elevenModel}
	b, st, err := e.do(ctx, cfg.ElevenKey, "POST", "/v1/text-to-speech/"+cfg.ElevenVoice+"?output_format=mp3_44100_64", body)
	if err != nil {
		e.mu.Lock()
		e.err, e.exhausted = "can't reach ElevenLabs — using the device voice", time.Now().Add(time.Minute)
		e.mu.Unlock()
		return nil, fmt.Errorf("%w: %v", errTTSUnavailable, err)
	}
	if st != 200 {
		msg, pause := elevenErr(st, b)
		e.mu.Lock()
		e.err, e.exhausted = msg, time.Now().Add(pause)
		e.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", errTTSUnavailable, msg)
	}
	e.mu.Lock()
	e.used += int64(len([]rune(text)))
	if e.err != "" && !strings.Contains(e.err, "permissions") {
		e.err = ""
	}
	e.mu.Unlock()
	_ = os.MkdirAll(a.ttsDir(), 0o700)
	_ = os.WriteFile(path, b, 0o600)
	return b, nil
}

// SetEleven saves (or clears) the key and voice, then checks them.
func (a *App) SetEleven(ctx context.Context, key, voice *string) error {
	if key != nil {
		k := strings.TrimSpace(*key)
		if len(k) > 200 || strings.ContainsAny(k, " \t\r\n") {
			return errors.New("that doesn't look like an ElevenLabs API key")
		}
		if err := a.cfg.Update(func(c *Config) {
			if c.ElevenKey != k {
				c.ElevenVoice = ""
			}
			c.ElevenKey = k
		}); err != nil {
			return err
		}
		a.eleven.mu.Lock()
		a.eleven.exhausted, a.eleven.err = time.Time{}, ""
		a.eleven.mu.Unlock()
	}
	if voice != nil {
		v := strings.TrimSpace(*voice)
		if len(v) > 64 || strings.ContainsAny(v, "/?#&% ") {
			return errors.New("bad voice id")
		}
		if err := a.cfg.Update(func(c *Config) { c.ElevenVoice = v }); err != nil {
			return err
		}
		a.eleven.mu.Lock()
		if strings.Contains(a.eleven.err, "voice") {
			a.eleven.exhausted, a.eleven.err = time.Time{}, ""
		}
		a.eleven.mu.Unlock()
	}
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	a.elevenRefresh(c)
	return nil
}

// serveTTS answers /api/tts for this PC's page and paired tablets. A GET with the X-CrewLink header (which other
// websites can't send) so nothing else can spend the player's credits.
func (a *App) serveTTS(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-CrewLink") != "1" {
		http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
		return
	}
	b, err := a.TTS(r.Context(), r.URL.Query().Get("text"))
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": strings.TrimPrefix(err.Error(), "unavailable: ")})
		return
	}
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}
