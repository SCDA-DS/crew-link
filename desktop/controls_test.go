package main

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func avail(enabled, active bool) []byte {
	var b []byte
	if enabled {
		b = append(b, fVarint(1, 1)...)
	}
	if active {
		b = append(b, fVarint(2, 1)...)
	}
	return b
}

func controlsOf(t *testing.T, c *controlState) map[string]*bool {
	t.Helper()
	out := map[string]*bool{}
	for _, d := range controlDefs {
		if on, ok := d.read(c); ok {
			v := on
			out[d.id] = &v
		}
	}
	return out
}

func TestDecodeControls(t *testing.T) {
	power := fBytes(9, fVarint(1, 1), fVarint(2, 1), fVarint(3, 1), fVarint(4, 1), fVarint(5, 1)) // shields off
	doors := fBytes(6, fVarint(1, 1), fVarint(2, 2))                                              // opened, locked
	flight := fBytes(8,
		fBytes(1, fVarint(2, 3)), // gear deployed
		fBytes(2, fBytes(1, avail(true, true)), fBytes(7, avail(true, true)), fBytes(3, avail(true, false))),
	)
	frame := append(fBytes(3, fBytes(2, fVarint(5, 1), doors, flight, power)), // vehicle
		fBytes(4, fBytes(1, fVarint(8, 1)))...) // weapons: gimbals locked
	got := controlsOf(t, decodeControls(frame))
	want := map[string]bool{
		"pwr_engines": true, "pwr_shields": false, "pwr_all": false, "lights": true,
		"doors_open": true, "doors_lock": true, "gear": true,
		"ifcs_coupled":       false, // coupled is on, so "Decoupled" is off
		"ifcs_speed_limiter": true, "ifcs_gravity_comp": false,
		"wpn_gimbal": true, "wpn_stagger": false,
	}
	for id, w := range want {
		if got[id] == nil || *got[id] != w {
			t.Errorf("%s: got %v, want %v", id, got[id], w)
		}
	}
	if got["vtol"] != nil || got["ifcs_esp"] != nil {
		t.Error("things the frame didn't report should be unknown")
	}
	// On foot: nothing about the ship is known.
	if g := controlsOf(t, decodeControls(fBytes(6, nil))); len(g) != 0 {
		t.Fatalf("on foot: %v", g)
	}
}

// fakeGame answers ListTriggerableActions and TriggerGameAction like the 5.0 service.
type fakeGame struct {
	mu   sync.Mutex
	got  []string
	hold []uint64
}

func (g *fakeGame) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/grpc")
	if r.Header.Get("authorization") != "Bearer pw" {
		w.Header().Set("Grpc-Status", "16")
		return
	}
	body, _ := io.ReadAll(r.Body)
	msg := body[5:]
	var out []byte
	switch {
	case strings.HasSuffix(r.URL.Path, "/ListTriggerableActions"):
		out = append(fBytes(1, fStr(1, "v_lights"), fStr(2, "Lights")),
			fBytes(1, fStr(1, "v_invoke_ping"), fStr(2, "Seat and operator modes"), fVarint(3, 1))...)
	case strings.HasSuffix(r.URL.Path, "/TriggerGameAction"):
		name, hold := "", uint64(0)
		_ = eachField(msg, func(f wireField) {
			switch f.num {
			case 1:
				name = f.str()
			case 2:
				hold = f.varint
			}
		})
		g.mu.Lock()
		g.got, g.hold = append(g.got, name), append(g.hold, hold)
		n := len(g.got)
		g.mu.Unlock()
		status := uint64(1) // OK
		if n == 3 {
			status = 4 // RATE_LIMITED
		}
		out = fVarint(1, status)
	}
	w.Header().Set("Trailer", "Grpc-Status")
	head := make([]byte, 5)
	binary.BigEndian.PutUint32(head[1:], uint32(len(out)))
	_, _ = w.Write(append(head, out...))
	w.Header().Set("Grpc-Status", "0")
}

func startFakeGame(t *testing.T, g *fakeGame) int {
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(g.serve))
	srv.Config.Protocols = &p
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().(*net.TCPAddr).Port
}

func TestListAndTriggerActions(t *testing.T) {
	g := &fakeGame{}
	port := startFakeGame(t, g)
	ctx, c := context.Background(), newH2CClient()
	if _, err := listActions(ctx, c, port, "wrong"); err != errNeedPassphrase {
		t.Fatalf("wrong passphrase: %v", err)
	}
	list, err := listActions(ctx, c, port, "pw")
	if err != nil || len(list) != 2 || list[0].Name != "v_lights" || !list[1].Holdable {
		t.Fatalf("list: %v %v", list, err)
	}
	if s, err := triggerAction(ctx, c, port, "pw", "v_lights", 0); s != "ok" || err != nil {
		t.Fatalf("trigger: %s %v", s, err)
	}
	if _, err := triggerAction(ctx, c, port, "pw", "v_invoke_ping", 60000); err != nil {
		t.Fatal(err)
	}
	if s, err := triggerAction(ctx, c, port, "pw", "v_lights", 0); s != "rate_limited" || err == nil || !strings.Contains(err.Error(), "too quick") {
		t.Fatalf("rate limited: %s %v", s, err)
	}
	if g.hold[1] != 10000 || g.hold[0] != 0 {
		t.Fatalf("hold sent: %v (capped at the game's 10 s)", g.hold)
	}
}

func TestAppTriggerOnlyOfferedActionsWhenConnected(t *testing.T) {
	g := &fakeGame{}
	port := startFakeGame(t, g)
	app := newApp(loadConfig(t.TempDir()), newSupa())
	_ = app.cfg.Update(func(c *Config) { c.Passphrase = "pw" })
	if err := app.Trigger("v_lights", 0); err == nil {
		t.Fatal("must refuse while not connected")
	}
	app.set(func() { app.port, app.conn = port, "connected" })
	app.refreshActions(true)
	deadline := time.Now().Add(3 * time.Second)
	for len(app.Controls()["actions"].([]GameAction)) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if err := app.Trigger("v_toggle_quantum_mode", 0); err == nil {
		t.Fatal("must refuse an action the game didn't offer")
	}
	if err := app.Trigger("v_lights", 5000); err != nil {
		t.Fatal(err)
	}
	if g.hold[0] != 0 {
		t.Fatal("hold time must not be sent for a non-holdable action")
	}
	// Controls hide the paired buttons the game doesn't offer.
	ctl := app.Controls()["controls"].([]Control)
	if len(ctl) != 1 || ctl[0].Action != "v_lights" {
		t.Fatalf("controls: %+v", ctl)
	}
	// Only this PC's own page can trigger.
	h := app.handler()
	req := httptest.NewRequest("POST", "/api/trigger", strings.NewReader(`{"Name":"v_lights"}`))
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("X-CrewLink", "1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 403 || len(g.got) != 1 {
		t.Fatalf("another site triggered an action: %d", w.Code)
	}
}

func TestFavourites(t *testing.T) {
	app := newApp(loadConfig(t.TempDir()), newSupa())
	_ = app.ToggleFavourite("v_lights", true)
	_ = app.ToggleFavourite("v_toggle_all_doors", true)
	_ = app.ToggleFavourite("v_lights", false)
	if f := app.cfg.Get().Favourites; len(f) != 1 || f[0] != "v_toggle_all_doors" {
		t.Fatalf("%v", f)
	}
}

func TestContextForControls(t *testing.T) {
	tr, now := newTracker(), time.Now()
	if tr.Context(now)["mode"] != "" {
		t.Fatal("no data yet")
	}
	tr.Apply(&Frame{State: &ActorState{Locomotion: "on_foot"}}, now)
	if c := tr.Context(now); c["mode"] != "foot" {
		t.Fatalf("on foot: %v", c)
	}
	tr.Apply(&Frame{State: &ActorState{Locomotion: "seated", CrewRole: "pilot", OperatorMode: "mining"}, HasVehicle: true, Vehicle: &Vehicle{Name: "Prospector"}}, now)
	if c := tr.Context(now); c["mode"] != "ship" || c["operator"] != "mining" || c["vehicle"] != "Prospector" {
		t.Fatalf("mining: %v", c)
	}
	if tr.Context(now.Add(5 * time.Second))["mode"] != "" {
		t.Fatal("stale data should give no context")
	}
}
