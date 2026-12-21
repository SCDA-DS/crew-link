package main

// Turns the telemetry stream into the small status Crew Link shares — only the groups the player switched on.

import (
	"math"
	"sync"
	"time"
)

// ShareGroups are the switches on the Crew Link page. Anything not listed here is never sent (e.g. your aUEC balance).
type ShareGroups struct {
	Vitals      bool `json:"vitals"`      // health, heart rate, oxygen, body temperature
	Status      bool `json:"status"`      // alive / downed / dead, on foot / seated, crew role, seat
	Location    bool `json:"location"`    // planet / moon / station / zone, armistice
	Ship        bool `json:"ship"`        // ship name, hull, shields, quantum travel
	Environment bool `json:"environment"` // outside temperature, radiation, breathable air
	Contract    bool `json:"contract"`    // tracked contract title and objective
	CrimeStat   bool `json:"crimestat"`   // CrimeStat level
	Contracts   bool `json:"contracts"`   // contract results, payouts and blueprints → your own contract log (not shared with the org)
	Shard       bool `json:"shard"`       // the server (shard) you're on, so your org can see who's on the same one
}

func defaultShare() ShareGroups {
	return ShareGroups{Vitals: true, Status: true, Location: true, Ship: true, Contracts: true, Shard: true}
}

type Event struct {
	Kind   string         `json:"kind"`
	Detail map[string]any `json:"detail,omitempty"`
	At     time.Time      `json:"-"`
}

type Tracker struct {
	mu           sync.Mutex
	vitals       *Vitals
	state        *ActorState
	env          *Environment
	vehicle      *Vehicle
	vehicleSeen  time.Time
	gameState    string
	menuOpen     bool
	life         string // alive, downed, dead
	downedHealth float64
	vitalsAt     time.Time // when the last vitals arrived
	lifeSince    time.Time
	medic        bool // player pressed "Need medic"
	lastFrame    time.Time
	frames       uint64
	pending      []Event
	recent       []Event // for the local page
	logFacts     LogFacts
	shard        string                          // from the game's debug info (Game Telemetry Debug Info)
	onEvent      func(kind string, at time.Time) // session stats
}

// SetShard records the shard the game reports (needs Game Telemetry Debug Info switched on in game).
func (t *Tracker) SetShard(s string) {
	t.mu.Lock()
	t.shard = s
	t.mu.Unlock()
}

// SetLogFacts gives the tracker the Game.log fallbacks (4.10 telemetry has no name or location).
func (t *Tracker) SetLogFacts(f LogFacts) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.logFacts = f
}

func newTracker() *Tracker { return &Tracker{life: "alive"} }

func (t *Tracker) addEvent(kind string, detail map[string]any, now time.Time) {
	e := Event{Kind: kind, Detail: detail, At: now}
	if t.onEvent != nil {
		t.onEvent(kind, now)
	}
	t.pending = append(t.pending, e)
	if len(t.pending) > 20 {
		t.pending = t.pending[len(t.pending)-20:]
	}
	t.recent = append([]Event{e}, t.recent...)
	if len(t.recent) > 15 {
		t.recent = t.recent[:15]
	}
}

func (t *Tracker) where() map[string]any {
	if t.state != nil && len(t.state.Location) > 0 {
		return map[string]any{"location": t.state.Location[len(t.state.Location)-1]}
	}
	if t.logFacts.Jurisdiction != "" {
		return map[string]any{"location": t.logFacts.Jurisdiction}
	}
	return nil
}

// Apply merges one frame. The game sends partial frames, so missing sections keep their last value —
// except the ship, which is dropped once it has been missing for 3 seconds (you left the seat).
func (t *Tracker) Apply(fr *Frame, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lastFrame = now
	t.frames++
	if fr.Vitals != nil {
		t.vitals, t.vitalsAt = fr.Vitals, now
	}
	if fr.State != nil {
		// A frame that only repeats the contract revision keeps the details we already have for it.
		if c := fr.State.Contract; c != nil && !c.HasDetails && t.state != nil && t.state.Contract != nil &&
			t.state.Contract.Revision == c.Revision {
			fr.State.Contract = t.state.Contract
		}
		t.state = fr.State
	}
	if fr.Environment != nil {
		t.env = fr.Environment
	}
	if fr.HasVehicle && fr.Vehicle != nil && fr.Vehicle.Name != "" {
		t.vehicle = fr.Vehicle
		t.vehicleSeen = now
	} else if t.vehicle != nil && now.Sub(t.vehicleSeen) > 3*time.Second {
		t.vehicle = nil
	}
	if fr.GameState != "" {
		t.gameState = fr.GameState
	}
	t.menuOpen = fr.MenuOpen
	for _, ev := range fr.Events {
		switch ev {
		case "downed":
			t.life, t.lifeSince = "downed", now
			if t.vitals != nil && t.vitals.Health != nil {
				t.downedHealth = t.vitals.Health.Current
			}
			t.addEvent("downed", t.where(), now)
		case "dead":
			t.life, t.lifeSince, t.medic = "dead", now, false
			t.addEvent("dead", t.where(), now)
		case "spawn", "respawn":
			t.life, t.lifeSince, t.medic = "alive", now, false
			t.addEvent(ev, t.where(), now)
		case "enter_seat", "leave_seat":
			t.addEvent(ev, nil, now)
		}
	}
	// The respawn event can be missed (the game may pause the feed while it loads you in at a med bed). Living
	// vitals arriving a little after the death mean you've respawned.
	if t.life == "dead" && fr.Vitals != nil && t.vitals.Health != nil && t.vitals.Health.Current > 0 &&
		now.Sub(t.lifeSince) > 2*time.Second {
		t.life, t.lifeSince, t.medic = "alive", now, false
		t.addEvent("respawn", t.where(), now)
	}
	// No "revived" event exists: if a downed player's health climbs clearly, treat them as back up.
	if t.life == "downed" && t.vitals != nil && t.vitals.Health != nil && t.vitals.Health.Current >= t.downedHealth+10 {
		t.life, t.lifeSince = "alive", now
	}
}

// SetMedic records the player's "Need medic" / "I'm OK" button.
func (t *Tracker) SetMedic(on bool, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.medic = on
	if on {
		t.addEvent("need_medic", t.where(), now)
	} else {
		t.addEvent("ok", nil, now)
	}
}

func pct(g *Gauge) *float64 {
	if g == nil || g.Max <= 0 {
		return nil
	}
	v := math.Round(g.Current/g.Max*1000) / 10
	return &v
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// fuelPct: the game reports fuel as a 0–1 fraction.
func fuelPct(v *float64) *float64 {
	if v == nil || *v < 0 || *v > 1.0001 {
		return nil
	}
	p := round1(*v * 100)
	return &p
}

// Payload builds exactly what is sent, given the switches. It is also shown on the local page.
func (t *Tracker) Payload(s ShareGroups, now time.Time) map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := map[string]any{"v": 1, "game_state": t.gameState}
	if s.Shard && t.shard != "" {
		p["shard"] = t.shard
	}
	if t.state != nil && t.state.PlayerName != "" {
		p["player_name"] = t.state.PlayerName
	} else if t.logFacts.Handle != "" {
		p["player_name"] = t.logFacts.Handle
	}
	if s.Status {
		p["life"] = t.life
		if !t.lifeSince.IsZero() {
			p["life_since"] = t.lifeSince.UTC().Format(time.RFC3339)
		}
		p["need_medic"] = t.medic
		p["menu_open"] = t.menuOpen
		if t.state != nil {
			p["locomotion"] = t.state.Locomotion
			p["crew_role"] = t.state.CrewRole
			p["seat"] = t.state.SeatName
			p["operator_mode"] = t.state.OperatorMode
		}
	}
	if s.Vitals && t.vitals != nil {
		v := map[string]any{"heart_rate": round1(t.vitals.HeartRate)}
		if t.vitals.Health != nil {
			v["health"] = round1(t.vitals.Health.Current)
			v["health_max"] = round1(t.vitals.Health.Max)
			v["health_pct"] = pct(t.vitals.Health)
		}
		v["oxygen_pct"] = pct(t.vitals.Oxygen)
		if t.vitals.BodyTemp != nil {
			v["body_temp"] = round1(t.vitals.BodyTemp.Current)
		}
		v["hunger_pct"] = pct(t.vitals.Hunger)
		v["thirst_pct"] = pct(t.vitals.Thirst)
		v["intoxication"] = t.vitals.Intoxication
		p["vitals"] = v
	}
	if s.Location {
		if t.state != nil && len(t.state.Location) > 0 {
			p["location"] = map[string]any{"path": t.state.Location, "jurisdiction": t.state.Jurisdiction, "armistice": t.state.Armistice}
		} else if t.logFacts.Jurisdiction != "" || t.logFacts.Armistice {
			// 4.10: only the jurisdiction you last entered and armistice, from Game.log
			loc := map[string]any{"jurisdiction": t.logFacts.Jurisdiction, "armistice": t.logFacts.Armistice}
			if t.logFacts.Jurisdiction != "" {
				loc["path"] = []string{t.logFacts.Jurisdiction}
			}
			p["location"] = loc
		}
	}
	if s.Ship && t.vehicle != nil {
		sh := map[string]any{"name": t.vehicle.Name, "manufacturer": t.vehicle.Manufacturer, "type": t.vehicle.Type}
		if t.vehicle.Health != nil {
			sh["hull_pct"] = round1(*t.vehicle.Health * 100)
		}
		if t.vehicle.Shields != nil {
			sh["shields_pct"] = round1(*t.vehicle.Shields * 100)
		}
		if n := len(t.vehicle.ShieldFaces); n == 1 || n == 2 || n == 4 { // Front, Back, Left, Right
			faces := make([]float64, n)
			for i, f := range t.vehicle.ShieldFaces {
				faces[i] = math.Round(f * 100)
			}
			sh["shield_faces_pct"] = faces
		}
		if t.vehicle.Landed != nil {
			sh["landed"] = *t.vehicle.Landed
		}
		if t.vehicle.Speed != nil {
			sh["speed"] = math.Round(*t.vehicle.Speed)
		}
		if t.vehicle.Altitude != nil {
			sh["altitude"] = math.Round(*t.vehicle.Altitude)
		}
		if p := fuelPct(t.vehicle.HydrogenFuel); p != nil {
			sh["h2_fuel_pct"] = *p
		}
		if p := fuelPct(t.vehicle.QuantumFuel); p != nil {
			sh["qt_fuel_pct"] = *p
		}
		if len(t.vehicle.Warnings) > 0 {
			sh["warnings"] = t.vehicle.Warnings
		}
		if q := t.vehicle.Quantum; q != nil && q.State != "" && q.State != "off" && q.State != "idle" {
			qm := map[string]any{"state": q.State, "destination": q.Destination, "eta_seconds": math.Round(q.ETASeconds)}
			if q.RemainingM > 0 {
				qm["remaining_km"] = math.Round(q.RemainingM / 1000)
			}
			if q.State == "aligning" {
				qm["spool_pct"] = math.Round(q.Spool * 100)
			}
			sh["quantum"] = qm
		}
		p["ship"] = sh
	}
	if s.Environment && t.env != nil {
		p["environment"] = map[string]any{"temp": round1(t.env.ExternalTemp), "radiation": round1(t.env.Radiation), "breathable": t.env.Breathable}
	}
	if s.Contract && t.state != nil && t.state.Contract != nil && t.state.Contract.HasDetails {
		c := t.state.Contract
		cm := map[string]any{"title": c.Title, "giver": c.Giver, "objective": c.Objective, "done": c.Done, "total": c.Total}
		if c.EndsAtMs > 0 {
			cm["ends_at"] = c.EndsAtMs
		}
		p["contract"] = cm
	}
	if s.CrimeStat && t.state != nil {
		p["crimestat"] = t.state.CrimeStat
	}
	return p
}

// TakeEvents returns and clears events waiting to be sent. Events only go out when "status" sharing is on.
func (t *Tracker) TakeEvents(s ShareGroups) []Event {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.pending
	t.pending = nil
	if !s.Status {
		return nil
	}
	if !s.Location {
		for i := range out {
			out[i].Detail = nil
		}
	}
	return out
}

func (t *Tracker) Snapshot() (frames uint64, last time.Time, recent []Event, local map[string]any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	local = map[string]any{}
	if t.vitals != nil {
		local["vitals"] = t.vitals
	}
	if t.state != nil {
		local["state"] = t.state
	}
	if t.env != nil {
		local["environment"] = t.env
	}
	if t.vehicle != nil {
		local["vehicle"] = t.vehicle
	}
	local["game_state"] = t.gameState
	local["from_game_log"] = t.logFacts
	return t.frames, t.lastFrame, append([]Event(nil), t.recent...), local
}

// Context says where the player is, so the controls can show what's relevant: "ship" (seated in a vehicle),
// "foot" (on foot or EVA), "menu" (front end / loading / a menu open) or "" (no recent game data).
func (t *Tracker) Context(now time.Time) map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[string]any{"mode": ""}
	if t.lastFrame.IsZero() || now.Sub(t.lastFrame) > 3*time.Second {
		return out
	}
	if t.gameState != "" && t.gameState != "in_game" {
		out["mode"] = "menu"
		return out
	}
	if t.state != nil {
		out["locomotion"], out["role"], out["operator"], out["seat"] =
			t.state.Locomotion, t.state.CrewRole, t.state.OperatorMode, t.state.SeatName
	}
	if t.vehicle != nil {
		out["vehicle"], out["vehicle_type"] = t.vehicle.Name, t.vehicle.Type
	}
	switch {
	case t.vehicle != nil || (t.state != nil && t.state.Locomotion == "seated"):
		out["mode"] = "ship"
	case t.state != nil && (t.state.Locomotion == "on_foot" || t.state.Locomotion == "eva"):
		out["mode"] = "foot"
	}
	if t.menuOpen {
		out["menu_open"] = true
	}
	return out
}
