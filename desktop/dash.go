package main

// Ship dashboard: everything the game reports about the ship you're seated in and its weapons, decoded for the
// dashboard on Crew Link's own page and the paired-tablet page. Local only — none of this is sent online.

import (
	"sync"
	"time"
)

// dashKinds says how to read each field. "?" marks fields that may be absent (shown as unknown, not 0).
var dashKinds = map[string]map[string]string{
	"VehicleState": {"name": "str", "class_name": "str", "manufacturer": "str", "type": "enum:VehicleType",
		"lights_enabled": "bool", "doors": "msg:VehicleDoorState?", "annunciators": "msg:VehicleAnnunciator?",
		"flight": "msg:VehicleFlight?", "power": "msg:VehiclePowerState?", "shields": "msg:VehicleShields?",
		"health": "f32?", "master_mode": "msg:VehicleMasterModeState?", "quantum_travel": "msg:VehicleQuantumTravel?"},
	"VehicleDoorState": {"open_state": "enum:DoorOpenState", "lock_state": "enum:DoorLockState"},
	"VehicleAnnunciator": {"pwr": "enum:AnnunciatorState", "wpn": "enum:AnnunciatorState", "thr": "enum:AnnunciatorState",
		"shld": "enum:AnnunciatorState", "cool": "enum:AnnunciatorState", "qdrv": "enum:AnnunciatorState",
		"radr": "enum:AnnunciatorState", "prox": "enum:AnnunciatorState", "hit": "enum:AnnunciatorState", "misl": "enum:AnnunciatorState"},
	"VehicleFlight":      {"state": "msg:VehicleFlightState?", "settings": "msg:VehicleFlightSettings?", "instruments": "msg:VehicleFlightInstruments?"},
	"VehicleFlightState": {"is_landed": "bool", "gear": "enum:VehicleComponentDeploymentState?", "vtol": "enum:VehicleComponentDeploymentState?", "transformation": "enum:VehicleComponentDeploymentState?"},
	"VehicleFlightSettings": {"ifcs_coupled": "msg:Availability?", "ifcs_esp": "msg:Availability?", "ifcs_gravity_compensation": "msg:Availability?",
		"ifcs_g_safe": "msg:Availability?", "ifcs_cruise_mode": "msg:Availability?", "ifcs_speed_limiter": "msg:Availability?",
		"ifcs_proximity_assist": "msg:Availability?", "ifcs_proximity_assist_landing": "msg:Availability?", "ifcs_stability": "msg:Availability?",
		"ifcs_core": "msg:Availability?", "ifcs_wind_compensation": "msg:Availability?", "ifcs_command_behaviour": "msg:Availability?",
		"ifcs_spacebreak_enables_boost": "bool", "ifcs_g_safe_disabled_by_boost": "bool", "course_prediction": "bool",
		"advanced_hud_enabled_scm": "bool", "advanced_hud_enabled_nav": "bool", "advanced_hud_labels": "bool", "flight_light_amplification": "bool"},
	"Availability": {"enabled": "bool", "active": "bool"},
	"VehicleFlightInstruments": {"speed": "f32", "hydrogen_fuel": "f32", "quantum_fuel": "f32?", "g_meter": "msg:Gauge?",
		"boost": "msg:VehicleThrusterBoost?", "altitude": "f32?", "radar_altitude": "f32", "vertical_speed_indicator": "f32",
		"atmospheric_density": "f32", "heading": "f32"},
	"Gauge":                  {"current": "f32", "max": "f32"},
	"VehicleThrusterBoost":   {"engaged": "bool", "output": "f32", "reserves": "f32", "critical": "bool"},
	"VehiclePowerState":      {"powerplants": "bool", "engines": "bool", "weapons": "bool", "coolers": "bool", "life_support": "bool", "gravity_generators": "bool", "sensors": "bool", "shield_generators": "bool", "shield_emitters": "bool"},
	"VehicleShields":         {"level": "f32", "faces": "rep_f32"},
	"VehicleMasterModeState": {"mode": "enum:VehicleMasterMode", "spooled": "bool"},
	"VehicleQuantumTravel": {"state": "enum:QuantumTravelState", "spool_ratio": "f32", "calibration_ratio": "f32",
		"destination": "msg:LocationName?", "eta_seconds": "f32?", "remaining_distance_m": "f64?"},
	"LocationName": {"id": "str", "display_name": "str"},
	"WeaponsFrame": {"settings": "msg:WeaponsSettings?", "preset_index": "u", "preset_name": "str",
		"weapons": "rep_msg:WeaponState", "countermeasures": "rep_msg:Countermeasures"},
	"WeaponsSettings": {"fallback_convergence_distance": "bool", "magnified_ui": "bool", "precision_lines": "bool", "staggered_fire": "bool",
		"use_lag_pips": "bool", "use_single_pips": "bool", "use_fading_pips": "bool", "gimbals_locked": "bool"},
	"GameFrame": {"state": "enum:GameState", "menu_open": "bool", "game_mode": "str", "debug": "msg:GameDebugInfo?"},
	"GameDebugInfo": {"fps": "f32", "frame_time_ms": "f32", "main_thread_ms": "f32", "render_thread_ms": "f32", "gpu_ms": "f32?",
		"vram": "msg:VideoMemory?", "network": "msg:NetworkStats?", "server": "msg:ServerPerformance?",
		"universe_time_unix_ms": "u", "shard_id": "str?", "shard_name": "str?"},
	"VideoMemory":       {"used_mb": "u", "budget_mb": "u"},
	"NetworkStats":      {"ping_ms": "f32", "packet_loss_percent": "f32", "bits_per_second_in": "u", "bits_per_second_out": "u"},
	"ServerPerformance": {"fps": "f32", "min_frame_time_ms": "f32", "max_frame_time_ms": "f32", "hitch_count": "u"},
	"WeaponState":       {"name": "str", "is_powered": "bool", "ready_to_fire": "bool", "contained_in_preset": "bool"},
	"Countermeasures":   {"type": "enum:CountermeasureType", "amount": "u"},
}

func splitKind(k string) (kind, arg string, optional bool) {
	if n := len(k); n > 0 && k[n-1] == '?' {
		k, optional = k[:n-1], true
	}
	for i := 0; i < len(k); i++ {
		if k[i] == ':' {
			return k[:i], k[i+1:], optional
		}
	}
	return k, "", optional
}

// decodeDashMsg reads a message into a map using dashKinds and the current schema's field numbers. Fields that are
// always present in proto3 (not "?") get their zero value when the game leaves them out.
func decodeDashMsg(b []byte, msg string) map[string]any {
	kinds := dashKinds[msg]
	sc := sch()
	byNum := map[int]string{}
	for name, num := range sc.msg(msg) {
		if _, ok := kinds[name]; ok {
			byNum[num] = name
		}
	}
	out := map[string]any{}
	for name, k := range kinds {
		kind, _, opt := splitKind(k)
		if opt {
			continue
		}
		switch kind {
		case "bool":
			out[name] = false
		case "f32", "f64", "u":
			out[name] = 0.0
		case "str", "enum":
			out[name] = ""
		case "rep_f32", "rep_msg":
			out[name] = []any{}
		}
	}
	_ = eachField(b, func(f wireField) {
		name := byNum[f.num]
		if name == "" {
			return
		}
		kind, arg, _ := splitKind(kinds[name])
		switch kind {
		case "bool":
			out[name] = f.boolean()
		case "f32":
			out[name] = round3(f.float32())
		case "f64":
			out[name] = round3(f.float64())
		case "u":
			out[name] = float64(f.varint)
		case "str":
			out[name] = f.str()
		case "enum":
			out[name] = sc.enum(arg, f.varint)
		case "msg":
			out[name] = decodeDashMsg(f.bytes, arg)
		case "rep_f32":
			l, _ := out[name].([]any)
			if f.typ == 2 {
				for _, x := range f.floats() {
					l = append(l, round3(x))
				}
			} else {
				l = append(l, round3(f.float32()))
			}
			out[name] = l
		case "rep_msg":
			l, _ := out[name].([]any)
			out[name] = append(l, decodeDashMsg(f.bytes, arg))
		}
	})
	return out
}

func round3(x float64) float64 {
	if x != x { // NaN
		return 0
	}
	return float64(int64(x*1000+copysignHalf(x))) / 1000
}

func copysignHalf(x float64) float64 {
	if x < 0 {
		return -0.5
	}
	return 0.5
}

// decodeGame pulls the GameFrame (state, mode and — with Game Telemetry Debug Info on — performance) out of a frame.
func decodeGame(frame []byte) map[string]any {
	top := sch().msg("TelemetryStreamResponse")
	var out map[string]any
	_ = eachField(frame, func(f wireField) {
		if f.num == top["game"] {
			out = decodeDashMsg(f.bytes, "GameFrame")
		}
	})
	return out
}

// decodeDashboard pulls the ship and weapons parts out of a whole TelemetryStreamResponse.
func decodeDashboard(frame []byte) (vehicle, weapons map[string]any) {
	sc := sch()
	top, vf := sc.msg("TelemetryStreamResponse"), sc.msg("VehicleFrame")
	_ = eachField(frame, func(f wireField) {
		switch f.num {
		case top["vehicle"]:
			_ = eachField(f.bytes, func(g wireField) {
				if g.num == vf["state"] {
					vehicle = decodeDashMsg(g.bytes, "VehicleState")
				}
			})
		case top["weapons"]:
			weapons = decodeDashMsg(f.bytes, "WeaponsFrame")
		}
	})
	return vehicle, weapons
}

// dashBook keeps the newest frame for the dashboard (decoded only when a dashboard asks).
type dashBook struct {
	mu    sync.Mutex
	frame []byte
	at    time.Time
}

func (d *dashBook) set(b []byte, now time.Time) {
	d.mu.Lock()
	d.frame, d.at = append(d.frame[:0], b...), now
	d.mu.Unlock()
}

// Dashboard is what /api/ship returns.
func (a *App) Dashboard() map[string]any {
	a.dash.mu.Lock()
	frame, at := append([]byte(nil), a.dash.frame...), a.dash.at
	a.dash.mu.Unlock()
	out := map[string]any{"connected": false, "context": a.tr.Context(time.Now())}
	a.mu.Lock()
	out["connected"] = a.conn == "connected"
	a.mu.Unlock()
	if frame == nil || time.Since(at) > 2*time.Second {
		return out
	}
	v, w := decodeDashboard(frame)
	if v != nil {
		out["vehicle"] = v
	}
	if w != nil {
		out["weapons"] = w
	}
	out["age_ms"] = time.Since(at).Milliseconds()
	return out
}
