package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeEleven stands in for api.elevenlabs.io.
func fakeEleven(t *testing.T, outOfCredits *atomic.Bool, calls *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("xi-api-key") != "good-key" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"detail":{"status":"invalid_api_key"}}`))
			return
		}
		switch {
		case r.URL.Path == "/v1/user/subscription":
			_, _ = w.Write([]byte(`{"tier":"free","character_count":1200,"character_limit":10000,"next_character_count_reset_unix":1798761600}`))
		case r.URL.Path == "/v1/voices":
			_, _ = w.Write([]byte(`{"voices":[{"voice_id":"v1","name":"Aria","category":"premade","labels":{"accent":"australian","gender":"female"}}]}`))
		case strings.HasPrefix(r.URL.Path, "/v1/text-to-speech/v1"):
			calls.Add(1)
			if outOfCredits.Load() {
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"detail":{"status":"quota_exceeded","message":"This request exceeds your quota."}}`))
				return
			}
			var b struct {
				Text string `json:"text"`
			}
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &b)
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write([]byte("ID3-mp3-for:" + b.Text))
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestElevenLabs(t *testing.T) {
	var out atomic.Bool
	var calls atomic.Int32
	srv := fakeEleven(t, &out, &calls)
	defer srv.Close()
	app := newApp(loadConfig(t.TempDir()), newSupa())
	app.eleven.base = srv.URL
	ctx := context.Background()

	if _, err := app.TTS(ctx, "hello"); !errors.Is(err, errTTSUnavailable) {
		t.Fatal("no key: device voice")
	}
	bad, good, voice := "bad-key", "good-key", "v1"
	_ = app.SetEleven(ctx, &bad, nil)
	if st := app.ElevenStatus(); st["error"] != "ElevenLabs didn't accept the API key" || st["usable"] != false {
		t.Fatalf("bad key: %v", st)
	}
	_ = app.SetEleven(ctx, &good, nil)
	st := app.ElevenStatus()
	if st["error"] != "" || st["credits_limit"] != int64(10000) || len(st["voices"].([]ElevenVoice)) != 1 {
		t.Fatalf("good key: %v", st)
	}
	_ = app.SetEleven(ctx, nil, &voice)
	b, err := app.TTS(ctx, "Thirst 8 percent. Drink something")
	if err != nil || string(b) != "ID3-mp3-for:Thirst 8 percent. Drink something" {
		t.Fatalf("tts %q %v", b, err)
	}
	if _, err := app.TTS(ctx, "Thirst 8 percent. Drink something"); err != nil || calls.Load() != 1 {
		t.Fatalf("repeat should come from the cache: calls=%d %v", calls.Load(), err)
	}
	// credits run out: the page is told to use the device voice, and ElevenLabs isn't asked again for a while
	out.Store(true)
	if _, err := app.TTS(ctx, "Oxygen 10 percent"); !errors.Is(err, errTTSUnavailable) || !strings.Contains(err.Error(), "credits have run out") {
		t.Fatalf("quota: %v", err)
	}
	if _, err := app.TTS(ctx, "Health 15 percent"); !errors.Is(err, errTTSUnavailable) || calls.Load() != 2 {
		t.Fatalf("should pause after running out: calls=%d", calls.Load())
	}
	if app.ElevenStatus()["usable"] != false {
		t.Fatal("status should say unusable")
	}
	// cached phrases still play while out of credits
	if _, err := app.TTS(ctx, "Thirst 8 percent. Drink something"); err != nil {
		t.Fatal("cached phrase should still play")
	}
	// the key is never shown on the page
	raw, _ := json.Marshal(app.ElevenStatus())
	if strings.Contains(string(raw), "good-key") {
		t.Fatal("key leaked to the page")
	}
	// only Crew Link's own pages can ask for audio (spending credits)
	h := app.handler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/tts?text=hi", nil))
	if w.Code != 403 {
		t.Fatalf("tts without X-CrewLink: %d", w.Code)
	}
	req := httptest.NewRequest("GET", "/api/tts?text=Thirst+8+percent.+Drink+something", nil)
	req.Header.Set("X-CrewLink", "1")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 || w.Header().Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("tts: %d", w.Code)
	}
	if _, err := app.TTS(ctx, strings.Repeat("x", 300)); err == nil {
		t.Fatal("long text refused")
	}
}
