package main

// Insights: alerts (survival, quantum arrival, contract timer), a performance history and per-session stats.
// Everything here stays on this PC (the app's page, the paired tablet and the stream overlay). Nothing is sent online.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------- alerts

// Alert is one active warning. Level: "info", "warn" or "critical".
type Alert struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"` // survival | quantum | contract | ship
	Level string `json:"level"`
	Text  string `json:"text"`
	Since int64  `json:"since"`
}

// AlertRules are the thresholds; players can switch kinds off on the page.
type AlertRules struct {
	Survival bool `json:"survival"`
	Quantum  bool `json:"quantum"`
	Contract bool `json:"contract"`
	Sound    bool `json:"sound"`
	// QuantumLead is how many seconds before arrival to warn.
	QuantumLead int `json:"quantum_lead"`
	// Ship warning lamps (nil = on, so older settings get them too).
	Missile *bool `json:"missile,omitempty"`
	Hit     *bool `json:"hit,omitempty"`
	Prox    *bool `json:"prox,omitempty"`
	Systems *bool `json:"systems,omitempty"`
}

func on(b *bool) bool { return b == nil || *b }

var systemNames = map[string]string{"pwr": "Power", "wpn": "Weapons", "thr": "Thrusters", "shld": "Shields", "cool": "Cooling", "qdrv": "Quantum drive", "radr": "Radar"}

// shipAlerts turns the ship's warning lamps ("hit:major", "misl:minor" …) into alerts.
func shipAlerts(warnings []string, r AlertRules) []Alert {
	var out []Alert
	add := func(id, level, text string) { out = append(out, Alert{ID: id, Kind: "ship", Level: level, Text: text}) }
	for _, w := range warnings {
		lamp, sev, _ := strings.Cut(w, ":")
		major := sev == "major"
		switch lamp {
		case "misl":
			if on(r.Missile) {
				if major {
					add("misl", "critical", "Missile incoming — countermeasures!")
				} else {
					add("misl", "warn", "Missile warning")
				}
			}
		case "hit":
			if on(r.Hit) {
				if major {
					add("hit", "critical", "Taking heavy hits")
				} else {
					add("hit", "warn", "Taking hits")
				}
			}
		case "prox":
			if on(r.Prox) {
				if major {
					add("prox", "critical", "Collision warning")
				} else {
					add("prox", "warn", "Proximity")
				}
			}
		default:
			if name := systemNames[lamp]; name != "" && on(r.Systems) {
				if major {
					add("sys_"+lamp, "critical", name+" failure")
				} else {
					add("sys_"+lamp, "warn", name+" warning")
				}
			}
		}
	}
	return out
}

func defaultAlertRules() AlertRules {
	return AlertRules{Survival: true, Quantum: true, Contract: true, Sound: true, QuantumLead: 10}
}

func ratio(g *Gauge) (float64, bool) {
	if g == nil || g.Max <= 0 {
		return 0, false
	}
	return g.Current / g.Max, true
}

// survivalAlerts checks the player's vitals and surroundings. Hunger and thirst count down from 100 (full), oxygen is
// 0–1, body temperature is °C (36.5 normal) — as the 4.10 / 5.0 feed reports them.
func survivalAlerts(v *Vitals, env *Environment, life string) []Alert {
	if v == nil || life == "dead" {
		return nil
	}
	var out []Alert
	add := func(id, level, text string) {
		out = append(out, Alert{ID: id, Kind: "survival", Level: level, Text: text})
	}
	if r, ok := ratio(v.Health); ok && life != "downed" {
		switch {
		case r <= 0.2:
			add("health", "critical", fmt.Sprintf("Health %d%% — heal now", int(math.Round(r*100))))
		case r <= 0.4:
			add("health", "warn", fmt.Sprintf("Health %d%%", int(math.Round(r*100))))
		}
	}
	if r, ok := ratio(v.Oxygen); ok && (env == nil || !env.Breathable) {
		switch {
		case r <= 0.15:
			add("oxygen", "critical", fmt.Sprintf("Oxygen %d%% — find air or a refill", int(math.Round(r*100))))
		case r <= 0.35:
			add("oxygen", "warn", fmt.Sprintf("Oxygen %d%%", int(math.Round(r*100))))
		}
	}
	for _, x := range []struct {
		id, what, fix string
		g             *Gauge
	}{{"hunger", "Hunger", "eat something", v.Hunger}, {"thirst", "Thirst", "drink something", v.Thirst}} {
		if r, ok := ratio(x.g); ok {
			switch {
			case r <= 0.1:
				add(x.id, "critical", fmt.Sprintf("%s %d%% — %s", x.what, int(math.Round(r*100)), x.fix))
			case r <= 0.25:
				add(x.id, "warn", fmt.Sprintf("%s %d%% — %s soon", x.what, int(math.Round(r*100)), x.fix))
			}
		}
	}
	if v.BodyTemp != nil && v.BodyTemp.Current > 0 {
		t := v.BodyTemp.Current
		switch {
		case t <= 34:
			add("cold", "critical", fmt.Sprintf("Body temperature %.1f °C — get warm", t))
		case t <= 35.5:
			add("cold", "warn", fmt.Sprintf("Body temperature %.1f °C — getting cold", t))
		case t >= 40:
			add("hot", "critical", fmt.Sprintf("Body temperature %.1f °C — get cool", t))
		case t >= 38.5:
			add("hot", "warn", fmt.Sprintf("Body temperature %.1f °C — getting hot", t))
		}
	}
	if env != nil && env.Radiation > 0.5 {
		lvl := "warn"
		if env.Radiation > 5 {
			lvl = "critical"
		}
		add("radiation", lvl, fmt.Sprintf("Radiation %.1f — move away or suit up", env.Radiation))
	}
	if v.Intoxication >= 3 {
		add("intox", "warn", fmt.Sprintf("Intoxication level %d", v.Intoxication))
	}
	return out
}

// quantumAlert warns shortly before arrival.
func quantumAlert(q *Quantum, lead int) *Alert {
	if q == nil || q.State != "traveling" || q.ETASeconds <= 0 {
		return nil
	}
	if q.ETASeconds > float64(lead) {
		return nil
	}
	dest := q.Destination
	if dest == "" {
		dest = "destination"
	}
	return &Alert{ID: "qt", Kind: "quantum", Level: "info", Text: fmt.Sprintf("Arriving at %s in %ds", dest, int(math.Ceil(q.ETASeconds)))}
}

// contractAlert warns when the tracked contract is about to run out of time.
func contractAlert(c *Contract, now time.Time) *Alert {
	if c == nil || !c.HasDetails || c.EndsAtMs <= 0 {
		return nil
	}
	left := time.UnixMilli(c.EndsAtMs).Sub(now)
	if left <= 0 || left > 5*time.Minute {
		return nil
	}
	lvl := "warn"
	if left <= time.Minute {
		lvl = "critical"
	}
	return &Alert{ID: "contract", Kind: "contract", Level: lvl, Text: fmt.Sprintf("%s: %s left", c.Title, shortDur(left))}
}

func shortDur(d time.Duration) string {
	s := int(d.Round(time.Second).Seconds())
	if s < 60 {
		return fmt.Sprintf("%ds", s)
	}
	if s < 3600 {
		return fmt.Sprintf("%dm %02ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh %02dm", s/3600, (s%3600)/60)
}

// ---------------------------------------------------------------- performance history

// PerfSample is one second of the game's debug info (needs Options → FOIP → Game Telemetry Debug Info).
type PerfSample struct {
	T         int64   `json:"t"`
	FPS       float64 `json:"fps"`
	FrameMs   float64 `json:"frame_ms"`
	MainMs    float64 `json:"main_ms"`
	RenderMs  float64 `json:"render_ms"`
	GPUMs     float64 `json:"gpu_ms,omitempty"`
	VRAMUsed  float64 `json:"vram_used_mb,omitempty"`
	VRAMMax   float64 `json:"vram_budget_mb,omitempty"`
	Ping      float64 `json:"ping_ms"`
	Loss      float64 `json:"loss_pct"`
	InKbps    float64 `json:"in_kbps"`
	OutKbps   float64 `json:"out_kbps"`
	ServerFPS float64 `json:"server_fps,omitempty"`
	Hitches   float64 `json:"server_hitches,omitempty"`
	Shard     string  `json:"shard,omitempty"`
}

func num(m map[string]any, k string) float64 {
	if m == nil {
		return 0
	}
	f, _ := m[k].(float64)
	return f
}

func sub(m map[string]any, k string) map[string]any {
	if m == nil {
		return nil
	}
	x, _ := m[k].(map[string]any)
	return x
}

// perfFromGame turns a decoded GameFrame into a sample; nil when debug info is off.
func perfFromGame(g map[string]any, now time.Time) *PerfSample {
	d := sub(g, "debug")
	if d == nil {
		return nil
	}
	p := &PerfSample{T: now.UnixMilli(), FPS: num(d, "fps"), FrameMs: num(d, "frame_time_ms"), MainMs: num(d, "main_thread_ms"),
		RenderMs: num(d, "render_thread_ms"), GPUMs: num(d, "gpu_ms")}
	if v := sub(d, "vram"); v != nil {
		p.VRAMUsed, p.VRAMMax = num(v, "used_mb"), num(v, "budget_mb")
	}
	if n := sub(d, "network"); n != nil {
		p.Ping, p.Loss = num(n, "ping_ms"), num(n, "packet_loss_percent")
		p.InKbps, p.OutKbps = math.Round(num(n, "bits_per_second_in")/1000), math.Round(num(n, "bits_per_second_out")/1000)
	}
	if s := sub(d, "server"); s != nil {
		p.ServerFPS, p.Hitches = num(s, "fps"), num(s, "hitch_count")
	}
	if s, _ := d["shard_name"].(string); s != "" {
		p.Shard = s
	} else if s, _ := d["shard_id"].(string); s != "" {
		p.Shard = s
	}
	return p
}

// ---------------------------------------------------------------- sessions

// Session is one stretch of play, from the first frame to the game closing (or 10 minutes without frames).
type Session struct {
	Start      int64              `json:"start"`
	End        int64              `json:"end"`
	Ships      map[string]float64 `json:"ships"` // seconds seated per ship
	Deaths     int                `json:"deaths"`
	Downed     int                `json:"downed"`
	Respawns   int                `json:"respawns"`
	Jumps      int                `json:"quantum_jumps"`
	Contracts  int                `json:"contracts_done"`
	Failed     int                `json:"contracts_failed"`
	Earned     int64              `json:"aUEC_earned"`
	Blueprints int                `json:"blueprints"`
	Shards     []string           `json:"shards,omitempty"`
	FPSSum     float64            `json:"-"`
	FPSN       int                `json:"-"`
	AvgFPS     float64            `json:"avg_fps,omitempty"`
	PingSum    float64            `json:"-"`
	AvgPing    float64            `json:"avg_ping,omitempty"`
}

const sessionGap = 10 * time.Minute

type insights struct {
	mu       sync.Mutex
	dir      string
	perf     []PerfSample
	lastPerf time.Time
	cur      *Session
	past     []Session
	lastTick time.Time
	lastShip string
	qtState  string
	alerts   map[string]Alert
	shard    string
}

func newInsights(dir string) *insights {
	in := &insights{dir: dir, alerts: map[string]Alert{}}
	if b, err := os.ReadFile(in.file()); err == nil {
		_ = json.Unmarshal(b, &in.past)
	}
	return in
}

func (in *insights) file() string { return filepath.Join(in.dir, "sessions.json") }

func (in *insights) saveLocked() {
	if in.dir == "" {
		return
	}
	list := in.past
	if in.cur != nil {
		list = append([]Session{*in.cur}, in.past...)
	}
	if len(list) > 100 {
		list = list[:100]
	}
	b, _ := json.Marshal(list)
	_ = os.WriteFile(in.file(), b, 0o600)
}

func (in *insights) session(now time.Time) *Session {
	if in.cur != nil && now.Sub(time.UnixMilli(in.cur.End)) > sessionGap {
		in.closeLocked()
	}
	if in.cur == nil {
		in.cur = &Session{Start: now.UnixMilli(), End: now.UnixMilli(), Ships: map[string]float64{}}
	}
	return in.cur
}

func (in *insights) closeLocked() {
	if in.cur == nil {
		return
	}
	if in.cur.End-in.cur.Start >= 60_000 { // ignore blips under a minute
		in.past = append([]Session{*in.cur}, in.past...)
	}
	in.cur = nil
	in.saveLocked()
}

// tick runs about twice a second with the latest game state.
func (in *insights) tick(now time.Time, snap insightSnap, rules AlertRules) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if !snap.live {
		if in.cur != nil && now.Sub(time.UnixMilli(in.cur.End)) > sessionGap {
			in.closeLocked()
		}
		in.alerts = map[string]Alert{}
		return
	}
	s := in.session(now)
	dt := 0.0
	if !in.lastTick.IsZero() {
		dt = math.Min(now.Sub(in.lastTick).Seconds(), 5)
	}
	in.lastTick = now
	s.End = now.UnixMilli()
	if snap.ship != "" {
		s.Ships[snap.ship] += dt
	}
	if snap.qt != nil {
		if snap.qt.State == "traveling" && in.qtState != "traveling" {
			s.Jumps++
		}
		in.qtState = snap.qt.State
	} else {
		in.qtState = ""
	}
	if snap.perf != nil && now.Sub(in.lastPerf) >= time.Second {
		in.lastPerf = now
		in.perf = append(in.perf, *snap.perf)
		if len(in.perf) > 900 { // 15 minutes
			in.perf = in.perf[len(in.perf)-900:]
		}
		if snap.perf.FPS > 0 {
			s.FPSSum += snap.perf.FPS
			s.FPSN++
			s.AvgFPS = math.Round(s.FPSSum/float64(s.FPSN)*10) / 10
			s.PingSum += snap.perf.Ping
			s.AvgPing = math.Round(s.PingSum / float64(s.FPSN))
		}
		if snap.perf.Shard != "" {
			in.shard = snap.perf.Shard
			if len(s.Shards) == 0 || s.Shards[len(s.Shards)-1] != snap.perf.Shard {
				s.Shards = append(s.Shards, snap.perf.Shard)
			}
		}
	}
	// alerts
	next := map[string]Alert{}
	keep := func(a Alert) {
		if old, ok := in.alerts[a.ID]; ok && old.Level == a.Level {
			a.Since = old.Since
		} else {
			a.Since = now.UnixMilli()
		}
		next[a.ID] = a
	}
	if rules.Survival {
		for _, a := range survivalAlerts(snap.vitals, snap.env, snap.life) {
			keep(a)
		}
	}
	for _, a := range shipAlerts(snap.warnings, rules) {
		keep(a)
	}
	if rules.Quantum {
		if a := quantumAlert(snap.qt, rules.QuantumLead); a != nil {
			keep(*a)
		}
	}
	if rules.Contract {
		if a := contractAlert(snap.contract, now); a != nil {
			keep(*a)
		}
	}
	in.alerts = next
	if int(now.Unix())%30 == 0 {
		in.saveLocked()
	}
}

// onEvent counts deaths, downs and respawns.
func (in *insights) onEvent(kind string, now time.Time) {
	in.mu.Lock()
	defer in.mu.Unlock()
	s := in.session(now)
	switch kind {
	case "dead":
		s.Deaths++
	case "downed":
		s.Downed++
	case "respawn":
		s.Respawns++
	}
}

// onLog counts contract results from Game.log.
func (in *insights) onLog(e LogEntry, now time.Time) {
	in.mu.Lock()
	defer in.mu.Unlock()
	s := in.session(now)
	switch e.Kind {
	case "completed":
		s.Contracts++
	case "failed", "abandoned":
		s.Failed++
	case "reward":
		var n int64
		_, _ = fmt.Sscan(e.Amount, &n)
		s.Earned += n
	case "blueprint":
		s.Blueprints++
	}
}

func (in *insights) Alerts() []Alert {
	in.mu.Lock()
	defer in.mu.Unlock()
	out := make([]Alert, 0, len(in.alerts))
	for _, a := range in.alerts {
		out = append(out, a)
	}
	rank := map[string]int{"critical": 0, "warn": 1, "info": 2}
	sort.Slice(out, func(i, j int) bool {
		if rank[out[i].Level] != rank[out[j].Level] {
			return rank[out[i].Level] < rank[out[j].Level]
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (in *insights) Perf() []PerfSample {
	in.mu.Lock()
	defer in.mu.Unlock()
	return append([]PerfSample(nil), in.perf...)
}

func (in *insights) Shard() string {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.shard
}

func (in *insights) Sessions() (cur *Session, past []Session) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.cur != nil {
		c := *in.cur
		cur = &c
	}
	return cur, append([]Session(nil), in.past...)
}

// ---------------------------------------------------------------- what the tick needs from the tracker

type insightSnap struct {
	live     bool
	vitals   *Vitals
	env      *Environment
	life     string
	ship     string
	qt       *Quantum
	warnings []string
	contract *Contract
	perf     *PerfSample
}

func (t *Tracker) insightSnap(now time.Time) insightSnap {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := insightSnap{live: !t.lastFrame.IsZero() && now.Sub(t.lastFrame) < 5*time.Second && (t.gameState == "" || t.gameState == "in_game")}
	if !s.live {
		return s
	}
	s.vitals, s.env, s.life = t.vitals, t.env, t.life
	if t.vehicle != nil {
		s.ship = t.vehicle.Name
		s.qt = t.vehicle.Quantum
		s.warnings = t.vehicle.Warnings
	}
	if t.state != nil {
		s.contract = t.state.Contract
	}
	return s
}

// ---------------------------------------------------------------- stream overlay

// Overlay is what the OBS overlay page shows: your own game state, on this PC only.
func (a *App) Overlay() map[string]any {
	now := time.Now()
	out := map[string]any{"live": false, "alerts": a.ins.Alerts()}
	t := a.tr
	t.mu.Lock()
	live := !t.lastFrame.IsZero() && now.Sub(t.lastFrame) < 5*time.Second
	out["live"] = live
	if live {
		if t.state != nil {
			if n := len(t.state.Location); n > 0 {
				out["location"] = t.state.Location[n-1]
				if n > 1 {
					out["location_parent"] = t.state.Location[n-2]
				}
			}
			if c := t.state.Contract; c != nil && c.HasDetails {
				cm := map[string]any{"title": c.Title, "objective": c.Objective, "done": c.Done, "total": c.Total}
				if c.EndsAtMs > 0 {
					cm["ends_at"] = c.EndsAtMs
				}
				out["contract"] = cm
			}
		}
		if out["location"] == nil && t.logFacts.Jurisdiction != "" {
			out["location"] = t.logFacts.Jurisdiction
		}
		out["life"] = t.life
	}
	t.mu.Unlock()
	if live {
		if v, _ := decodeDashboard(a.dashFrame()); v != nil {
			ship := map[string]any{"name": v["name"], "health": v["health"]}
			if sh, _ := v["shields"].(map[string]any); sh != nil {
				ship["shields"], ship["faces"] = sh["level"], sh["faces"]
			}
			if fl, _ := v["flight"].(map[string]any); fl != nil {
				if in, _ := fl["instruments"].(map[string]any); in != nil {
					ship["speed"], ship["altitude"], ship["hydrogen"], ship["quantum_fuel"] = in["speed"], in["altitude"], in["hydrogen_fuel"], in["quantum_fuel"]
				}
			}
			if mm, _ := v["master_mode"].(map[string]any); mm != nil {
				ship["mode"] = mm["mode"]
			}
			if q, _ := v["quantum_travel"].(map[string]any); q != nil {
				ship["quantum"] = q
			}
			out["ship"] = ship
		}
		if p := a.ins.Perf(); len(p) > 0 && now.UnixMilli()-p[len(p)-1].T < 3000 {
			out["perf"] = p[len(p)-1]
		}
	}
	return out
}

func (a *App) dashFrame() []byte {
	a.dash.mu.Lock()
	defer a.dash.mu.Unlock()
	if time.Since(a.dash.at) > 2*time.Second {
		return nil
	}
	return append([]byte(nil), a.dash.frame...)
}
