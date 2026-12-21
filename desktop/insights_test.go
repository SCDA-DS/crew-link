package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func ids(as []Alert) string {
	var s []string
	for _, a := range as {
		s = append(s, a.ID+":"+a.Level)
	}
	return strings.Join(s, ",")
}

func TestSurvivalAlerts(t *testing.T) {
	g := func(c, m float64) *Gauge { return &Gauge{Current: c, Max: m} }
	fine := &Vitals{Health: g(98, 100), Oxygen: g(1, 1), Hunger: g(72, 100), Thirst: g(58, 100), BodyTemp: g(36.5, 100)} // his real on-foot sample
	if a := survivalAlerts(fine, &Environment{Breathable: true, ExternalTemp: 21}, "alive"); len(a) != 0 {
		t.Fatalf("healthy player warned: %v", ids(a))
	}
	bad := &Vitals{Health: g(15, 100), Oxygen: g(0.1, 1), Hunger: g(20, 100), Thirst: g(5, 100), BodyTemp: g(34.9, 100), Intoxication: 3}
	got := ids(survivalAlerts(bad, &Environment{Radiation: 8}, "alive"))
	if got != "health:critical,oxygen:critical,hunger:warn,thirst:critical,cold:warn,radiation:critical,intox:warn" {
		t.Fatalf("got %s", got)
	}
	// oxygen isn't a worry in breathable air; nothing for the dead; downed has its own screen
	if strings.Contains(ids(survivalAlerts(bad, &Environment{Breathable: true}, "alive")), "oxygen") {
		t.Fatal("oxygen warned in breathable air")
	}
	if survivalAlerts(bad, nil, "dead") != nil {
		t.Fatal("dead players get no survival alerts")
	}
	if strings.Contains(ids(survivalAlerts(bad, nil, "downed")), "health") {
		t.Fatal("downed players already know their health")
	}
}

func TestQuantumAndContractAlerts(t *testing.T) {
	if quantumAlert(&Quantum{State: "traveling", ETASeconds: 40, Destination: "Hurston"}, 10) != nil {
		t.Fatal("too early")
	}
	a := quantumAlert(&Quantum{State: "traveling", ETASeconds: 7.2, Destination: "Hurston"}, 10)
	if a == nil || a.Text != "Arriving at Hurston in 8s" {
		t.Fatalf("%+v", a)
	}
	if quantumAlert(&Quantum{State: "aligning", ETASeconds: 5}, 10) != nil {
		t.Fatal("only while traveling")
	}
	now := time.Now()
	c := &Contract{HasDetails: true, Title: "Data Heist", EndsAtMs: now.Add(4*time.Minute + 5*time.Second).UnixMilli()}
	if a := contractAlert(c, now); a == nil || a.Level != "warn" || a.Text != "Data Heist: 4m 05s left" {
		t.Fatalf("%+v", a)
	}
	c.EndsAtMs = now.Add(40 * time.Second).UnixMilli()
	if a := contractAlert(c, now); a == nil || a.Level != "critical" {
		t.Fatalf("%+v", a)
	}
	c.EndsAtMs = now.Add(time.Hour).UnixMilli()
	if contractAlert(c, now) != nil {
		t.Fatal("an hour left is fine")
	}
}

func TestSessionStatsAndPerf(t *testing.T) {
	in := newInsights(t.TempDir())
	t0 := time.Now()
	game := map[string]any{"debug": map[string]any{"fps": 60.0, "frame_time_ms": 16.6, "gpu_ms": 12.0, "shard_name": "pub_euw1b_9573427_110",
		"network": map[string]any{"ping_ms": 42.0, "packet_loss_percent": 0.0, "bits_per_second_in": 250000.0}, "server": map[string]any{"fps": 9.0, "hitch_count": 2.0}}}
	p := perfFromGame(game, t0)
	if p == nil || p.Shard != "pub_euw1b_9573427_110" || p.InKbps != 250 || p.ServerFPS != 9 {
		t.Fatalf("perf %+v", p)
	}
	if perfFromGame(map[string]any{"state": "in_game"}, t0) != nil {
		t.Fatal("no debug info, no sample")
	}
	rules := defaultAlertRules()
	snap := insightSnap{live: true, ship: "Cutlass Black", perf: p, qt: &Quantum{State: "idle"}}
	for i := 0; i < 5; i++ {
		in.tick(t0.Add(time.Duration(i)*time.Second), snap, rules)
	}
	snap.qt = &Quantum{State: "traveling", ETASeconds: 5, Destination: "Hurston"}
	in.tick(t0.Add(5*time.Second), snap, rules)
	in.tick(t0.Add(6*time.Second), snap, rules) // still the same jump
	if a := in.Alerts(); len(a) != 1 || a[0].Kind != "quantum" {
		t.Fatalf("alerts %+v", a)
	}
	in.onEvent("dead", t0.Add(7*time.Second))
	in.onEvent("respawn", t0.Add(8*time.Second))
	in.onLog(LogEntry{Kind: "completed"}, t0.Add(9*time.Second))
	in.onLog(LogEntry{Kind: "reward", Amount: "28875"}, t0.Add(9*time.Second))
	cur, _ := in.Sessions()
	if cur.Jumps != 1 || cur.Deaths != 1 || cur.Respawns != 1 || cur.Contracts != 1 || cur.Earned != 28875 || cur.AvgFPS != 60 || cur.AvgPing != 42 {
		t.Fatalf("session %+v", cur)
	}
	if s := cur.Ships["Cutlass Black"]; s < 5.9 || s > 6.1 {
		t.Fatalf("seat time %v", s)
	}
	if len(cur.Shards) != 1 || in.Shard() != "pub_euw1b_9573427_110" {
		t.Fatal("shard")
	}
	// a long gap closes the session and it's kept on disk
	in.tick(t0.Add(70*time.Second), snap, rules)
	in.tick(t0.Add(20*time.Minute), insightSnap{live: true}, rules)
	_, past := in.Sessions()
	if len(past) != 1 || past[0].Contracts != 1 {
		t.Fatalf("past %+v", past)
	}
	again := newInsights(in.dir)
	if _, p2 := again.Sessions(); len(p2) < 1 {
		t.Fatal("sessions not saved")
	}
}

func TestShardShared(t *testing.T) {
	tr, now := newTracker(), time.Now()
	tr.Apply(&Frame{State: &ActorState{Locomotion: "on_foot"}}, now)
	tr.SetShard("pub_euw1b_9573427_110")
	if tr.Payload(defaultShare(), now)["shard"] != "pub_euw1b_9573427_110" {
		t.Fatal("shard not shared")
	}
	off := defaultShare()
	off.Shard = false
	if _, ok := tr.Payload(off, now)["shard"]; ok {
		t.Fatal("shard shared while switched off")
	}
}

func TestInsightsPagesServed(t *testing.T) {
	app := newApp(loadConfig(t.TempDir()), newSupa())
	h := app.handler()
	for _, p := range []string{"/overlay", "/insights.js", "/api/insights", "/api/overlay"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d", p, w.Code)
		}
	}
	// alert switches are saved
	req := httptest.NewRequest("POST", "/api/alert-rules", strings.NewReader(`{"survival":false,"quantum":true,"contract":true,"sound":false,"quantum_lead":99}`))
	req.Header.Set("X-CrewLink", "1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if r := app.alertRules(); w.Code != 200 || r.Survival || r.Sound || r.QuantumLead != 10 {
		t.Fatalf("%d %+v", w.Code, r)
	}
}

func TestShieldFacesShared(t *testing.T) {
	tr, now := newTracker(), time.Now()
	lvl := 0.5
	tr.Apply(&Frame{State: &ActorState{Locomotion: "seated"}, HasVehicle: true, Vehicle: &Vehicle{Name: "Cutlass Black", Shields: &lvl, ShieldFaces: []float64{0.9, 0.4, 0.1, 0.55}}}, now)
	ship, _ := tr.Payload(defaultShare(), now)["ship"].(map[string]any)
	if f, _ := ship["shield_faces_pct"].([]float64); len(f) != 4 || f[0] != 90 || f[3] != 55 {
		t.Fatalf("faces %v", ship)
	}
}

func TestShipWarningAlerts(t *testing.T) {
	r := defaultAlertRules()
	got := ids(shipAlerts([]string{"misl:major", "hit:minor", "prox:minor", "cool:major", "qdrv:minor"}, r))
	if got != "misl:critical,hit:warn,prox:warn,sys_cool:critical,sys_qdrv:warn" {
		t.Fatalf("got %s", got)
	}
	off := false
	r.Prox, r.Systems = &off, &off
	if got := ids(shipAlerts([]string{"prox:major", "cool:major", "hit:major"}, r)); got != "hit:critical" {
		t.Fatalf("switched off: %s", got)
	}
	// older settings without these switches get them all on
	var old AlertRules
	if len(shipAlerts([]string{"misl:minor"}, old)) != 1 {
		t.Fatal("missing switch should mean on")
	}
	// they reach the alert list through the tracker snapshot
	in := newInsights(t.TempDir())
	in.tick(time.Now(), insightSnap{live: true, warnings: []string{"misl:major"}}, defaultAlertRules())
	if a := in.Alerts(); len(a) != 1 || a[0].Text != "Missile incoming — countermeasures!" {
		t.Fatalf("%+v", a)
	}
}
