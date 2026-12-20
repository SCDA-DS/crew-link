package main

// The telemetry schema, by NAME. Crew Link reads the real schema from your own StarCitizen.exe at start-up (the game
// embeds it) and matches fields by name, so if CIG renumbers fields in a patch (e.g. when 5.0 reaches LIVE) the app keeps
// working without an update. If the exe can't be read, the built-in numbers below (4.10 LIVE / 5.0 preview) are used.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

type Schema struct {
	Fields map[string]map[string]int    `json:"fields"` // message -> field name -> number
	Enums  map[string]map[uint64]string `json:"enums"`  // enum -> number -> short lower-case name
	Source string                       `json:"source"`
	// Strings lists each message's string fields, so a passphrase field in the stream request is found by name.
	Strings map[string][]string `json:"strings,omitempty"`
}

func (s *Schema) msg(name string) map[string]int { return s.Fields[name] }

func (s *Schema) enum(name string, v uint64) string { return s.Enums[name][v] }

var current atomic.Pointer[Schema]

func sch() *Schema {
	if s := current.Load(); s != nil {
		return s
	}
	return builtinSchema
}

func f(names ...string) map[string]int {
	m := map[string]int{}
	for i, n := range names {
		if n != "" {
			m[n] = i + 1
		}
	}
	return m
}

func en(names ...string) map[uint64]string {
	m := map[uint64]string{}
	for i, n := range names {
		m[uint64(i+1)] = n
	}
	return m
}

// builtinSchema: field numbers and names from the 4.10 LIVE schema and the 5.0 PTU schema (build 5.0-13359551+,
// checked against the descriptors embedded in its StarCitizen.exe).
var builtinSchema = &Schema{
	Source: "built-in (4.10 LIVE / 5.0 PTU)",
	Fields: map[string]map[string]int{
		"TelemetryStreamResponse": {"header": 1, "vehicle": 3, "weapons": 4, "events": 5, "actor": 6, "turret": 8, "game": 9},
		"VehicleDoorState":        f("open_state", "lock_state"),
		"VehicleFlightSettings": f("ifcs_coupled", "ifcs_esp", "ifcs_gravity_compensation", "ifcs_g_safe", "ifcs_cruise_mode",
			"ifcs_spacebreak_enables_boost", "ifcs_speed_limiter", "ifcs_proximity_assist", "ifcs_proximity_assist_landing",
			"ifcs_stability", "ifcs_core", "advanced_hud_enabled_scm", "advanced_hud_enabled_nav", "advanced_hud_labels",
			"course_prediction", "ifcs_wind_compensation", "ifcs_g_safe_disabled_by_boost", "ifcs_command_behaviour",
			"flight_light_amplification"),
		"WeaponsFrame":    f("settings", "preset_index", "preset_name", "weapons", "countermeasures"),
		"WeaponsSettings": f("fallback_convergence_distance", "magnified_ui", "precision_lines", "staggered_fire", "use_lag_pips", "use_single_pips", "use_fading_pips", "gimbals_locked"),
		"TurretFrame":     f("light_amplification"),
		// Game actions (5.0+)
		"TriggerGameActionRequest":       f("action_name", "hold_ms"),
		"TriggerGameActionResponse":      f("status", "message"),
		"TriggerableAction":              f("action_name", "category", "holdable"),
		"ListTriggerableActionsResponse": f("actions"),
		"FrameHeader":                    f("sequence", "game_time_unix_ms"),
		"Gauge":                          f("current", "max"),
		"Availability":                   f("enabled", "active"),
		"LocationName":                   f("id", "display_name"),
		"ActorFrame":                     f("vitals", "state", "environment"),
		"ActorVitals":                    f("health", "oxygen", "hunger", "thirst", "body_temperature", "", "heart_rate", "gravity", "pressure", "intoxication_level"),
		"ActorState":                     f("locomotion", "crew_role", "seat_name", "uec_balance", "operator_mode", "location", "tracked_contract", "crime_stat", "player_name"),
		"ActorLocation":                  f("hierarchy", "jurisdiction", "armistice_zone"),
		"ActorContract":                  f("revision", "details"),
		"ContractDetails":                f("contract_id", "title", "giver_name", "current_objective", "objectives_completed", "objectives_total", "ends_at_unix_ms"),
		"ContractObjective":              f("text"),
		"ActorEnvironment":               f("external_temperature", "ambient_radiation_rate", "breathable_atmosphere"),
		"VehicleFrame":                   {"state": 2},
		"VehicleState":                   f("name", "class_name", "manufacturer", "type", "lights_enabled", "doors", "annunciators", "flight", "power", "shields", "health", "master_mode", "quantum_travel"),
		"VehicleShields":                 f("level", "faces"),
		"VehicleQuantumTravel":           f("state", "spool_ratio", "calibration_ratio", "destination", "eta_seconds", "remaining_distance_m"),
		"VehicleFlight":                  f("state", "settings", "instruments"),
		"VehicleFlightState":             f("is_landed", "gear", "vtol", "transformation"),
		"VehicleFlightInstruments":       f("speed", "hydrogen_fuel", "quantum_fuel", "g_meter", "boost", "altitude", "radar_altitude", "vertical_speed_indicator", "atmospheric_density", "heading"),
		"VehicleAnnunciator":             f("pwr", "wpn", "thr", "shld", "cool", "qdrv", "radr", "prox", "hit", "misl"),
		"VehicleThrusterBoost":           f("engaged", "output", "reserves", "critical"),
		"VehicleMasterModeState":         f("mode", "spooled"),
		"WeaponState":                    f("name", "is_powered", "ready_to_fire", "contained_in_preset"),
		"Countermeasures":                f("type", "amount"),
		"VehiclePowerState":              f("powerplants", "engines", "weapons", "coolers", "life_support", "gravity_generators", "sensors", "shield_generators", "shield_emitters"),
		"EventsFrame":                    f("events"),
		"GameEvent":                      f("type"),
		"GameFrame":                      {"state": 1, "menu_open": 2, "game_mode": 3, "debug": 5},
		"GameDebugInfo": f("fps", "frame_time_ms", "main_thread_ms", "render_thread_ms", "gpu_ms", "vram", "network", "server",
			"universe_time_unix_ms", "shard_id", "shard_name"),
		"VideoMemory":       f("used_mb", "budget_mb"),
		"NetworkStats":      f("ping_ms", "packet_loss_percent", "bits_per_second_in", "bits_per_second_out"),
		"ServerPerformance": f("fps", "min_frame_time_ms", "max_frame_time_ms", "hitch_count"),
	},
	Enums: map[string]map[uint64]string{
		"ActorLocomotionState":            en("on_foot", "eva", "seated"),
		"ActorCrewRole":                   en("pilot", "gunner", "crew"),
		"ActorOperatorMode":               en("inactive", "flight", "combat", "turret", "missile", "scanning", "mining", "quantum_navigation", "refuel", "", "salvage"),
		"VehicleType":                     en("spaceship", "ground", "gravlev", "boat"),
		"QuantumTravelState":              en("off", "idle", "aligning", "traveling", "cooldown"),
		"GameState":                       en("front_end", "loading", "in_game"),
		"GameEventType":                   en("spawn", "dead", "enter_seat", "leave_seat", "respawn", "downed"),
		"DoorOpenState":                   en("opened", "closed"),
		"DoorLockState":                   en("unlocked", "locked"),
		"VehicleComponentDeploymentState": en("retracted", "deploying", "deployed", "retracting"),
		"TriggerGameActionStatus":         en("ok", "unknown_action", "map_inactive", "rate_limited", "failed", "hold_not_allowed", "filtered"),
		"VehicleMasterMode":               en("navigation", "scm", "stealth"),
		"CountermeasureType":              en("decoy", "noise"),
		"AnnunciatorState":                en("nominal", "off", "minor_flashing", "minor_on", "major_flashing", "major_on"),
	},
}

// ---------------------------------------------------------------- reading the schema embedded in StarCitizen.exe

const protoPrefix = "sc/game/telemetry/v1/"

// shortEnumName turns "ACTOR_LOCOMOTION_STATE_SEATED" into "seated" given the enum's other value names, and makes
// event names match Crew Link's ("GAME_EVENT_TYPE_ACTOR_DOWNED" -> "downed").
func shortEnumNames(values map[uint64]string) map[uint64]string {
	var names []string
	for _, v := range values {
		names = append(names, v)
	}
	prefix := ""
	if len(names) > 1 {
		prefix = names[0]
		for _, n := range names[1:] {
			for !strings.HasPrefix(n, prefix) {
				prefix = prefix[:len(prefix)-1]
			}
		}
		if i := strings.LastIndex(prefix, "_"); i >= 0 {
			prefix = prefix[:i+1]
		} else {
			prefix = ""
		}
	}
	out := map[uint64]string{}
	for k, v := range values {
		s := strings.ToLower(strings.TrimPrefix(v, prefix))
		s = strings.TrimPrefix(s, "actor_")
		if strings.HasSuffix(s, "unspecified") {
			continue
		}
		out[k] = s
	}
	return out
}

func readEnum(b []byte, into map[string]map[uint64]string) {
	name := ""
	vals := map[uint64]string{}
	_ = eachField(b, func(fl wireField) {
		switch fl.num {
		case 1:
			name = fl.str()
		case 2:
			vn, num := "", uint64(0)
			_ = eachField(fl.bytes, func(g wireField) {
				switch g.num {
				case 1:
					vn = g.str()
				case 2:
					num = g.varint
				}
			})
			vals[num] = vn
		}
	})
	if name != "" {
		into[name] = shortEnumNames(vals)
	}
}

func readMessage(b []byte, s *Schema) {
	name := ""
	fields := map[string]int{}
	var strs []string
	var nested [][]byte
	_ = eachField(b, func(fl wireField) {
		switch fl.num {
		case 1:
			name = fl.str()
		case 2:
			fn, num, typ := "", 0, 0
			_ = eachField(fl.bytes, func(g wireField) {
				switch g.num {
				case 1:
					fn = g.str()
				case 3:
					num = int(g.varint)
				case 5:
					typ = int(g.varint)
				}
			})
			if fn != "" && num > 0 {
				fields[fn] = num
				if typ == 9 { // TYPE_STRING
					strs = append(strs, fn)
				}
			}
		case 3:
			nested = append(nested, fl.bytes)
		case 4:
			readEnum(fl.bytes, s.Enums)
		}
	})
	if name != "" {
		s.Fields[name] = fields
		if len(strs) > 0 {
			if s.Strings == nil {
				s.Strings = map[string][]string{}
			}
			s.Strings[name] = strs
		}
	}
	for _, n := range nested {
		readMessage(n, s)
	}
}

// parseFileDescriptor reads a serialized FileDescriptorProto from the start of b. The descriptor is embedded with no
// length marker, so it reads fields while they look like a FileDescriptorProto and stops at the first one that doesn't.
func parseFileDescriptor(b []byte, s *Schema) (name string, ok bool) {
	for len(b) > 0 {
		key, n, err := readVarint(b)
		if err != nil {
			break
		}
		num, typ := int(key>>3), int(key&7)
		if num < 1 || num > 14 {
			break
		}
		if typ == 0 {
			_, m, err := readVarint(b[n:])
			if err != nil {
				break
			}
			b = b[n+m:]
			continue
		}
		if typ != 2 {
			break
		}
		l, m, err := readVarint(b[n:])
		if err != nil || uint64(len(b)-n-m) < l {
			break
		}
		body := b[n+m : n+m+int(l)]
		b = b[n+m+int(l):]
		switch num {
		case 1:
			name = string(body)
		case 4:
			readMessage(body, s)
		case 5:
			readEnum(body, s.Enums)
		}
	}
	return name, strings.HasPrefix(name, protoPrefix)
}

// schemaFromExe scans StarCitizen.exe for the embedded telemetry .proto descriptors.
func schemaFromExe(exe string) (*Schema, error) {
	fh, err := os.Open(exe)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	s := &Schema{Fields: map[string]map[string]int{}, Enums: map[string]map[uint64]string{}}
	needle := []byte(protoPrefix)
	const chunk = 8 << 20
	const overlap = 256
	buf := make([]byte, chunk+overlap)
	var off int64
	files := map[string]bool{}
	for {
		n, err := fh.ReadAt(buf, off)
		if n == 0 && err != nil {
			break
		}
		data := buf[:n]
		for i := 0; ; {
			j := bytes.Index(data[i:], needle)
			if j < 0 {
				break
			}
			pos := off + int64(i+j)
			i += j + 1
			// a serialized descriptor starts: 0x0a <len> "sc/game/telemetry/v1/xxx.proto"
			if pos < 2 {
				continue
			}
			head := make([]byte, 2)
			if _, err := fh.ReadAt(head, pos-2); err != nil || head[0] != 0x0a {
				continue
			}
			blob := make([]byte, 256<<10)
			m, _ := fh.ReadAt(blob, pos-2)
			name, ok := parseFileDescriptor(blob[:m], s)
			if ok && strings.HasSuffix(name, ".proto") && int(head[1]) == len(name) {
				files[name] = true
			}
		}
		if err == io.EOF || n < len(buf) {
			break
		}
		off += chunk
	}
	if len(files) == 0 || s.Fields["ActorVitals"] == nil {
		return nil, errors.New("telemetry schema not found in the game exe")
	}
	var names []string
	for k := range files {
		names = append(names, filepath.Base(k))
	}
	s.Source = fmt.Sprintf("read from %s (%s)", filepath.Base(exe), strings.Join(names, ", "))
	return s, nil
}

// mergeSchema keeps built-in entries for anything the exe didn't describe.
func mergeSchema(base, over *Schema) *Schema {
	out := &Schema{Fields: map[string]map[string]int{}, Enums: map[string]map[uint64]string{}, Source: over.Source,
		Strings: over.Strings}
	for k, v := range base.Fields {
		out.Fields[k] = v
	}
	for k, v := range over.Fields {
		out.Fields[k] = v
	}
	for k, v := range base.Enums {
		out.Enums[k] = v
	}
	for k, v := range over.Enums {
		out.Enums[k] = v
	}
	return out
}

// loadSchema reads the schema for the newest installed channel, using a cache keyed by the exe's size and date.
func loadSchema(chs []GameChannel, cacheDir string) (*Schema, error) {
	var exe string
	var st os.FileInfo
	for _, c := range chs {
		p := filepath.Join(c.Dir, "Bin64", "StarCitizen.exe")
		if fi, err := os.Stat(p); err == nil && (st == nil || fi.ModTime().After(st.ModTime())) {
			exe, st = p, fi
		}
	}
	if exe == "" {
		return nil, errors.New("StarCitizen.exe not found")
	}
	cache := filepath.Join(cacheDir, fmt.Sprintf("schema-%d-%d.json", st.Size(), st.ModTime().Unix()))
	if b, err := os.ReadFile(cache); err == nil {
		var s Schema
		if json.Unmarshal(b, &s) == nil && s.Fields["ActorVitals"] != nil {
			return mergeSchema(builtinSchema, &s), nil
		}
	}
	s, err := schemaFromExe(exe)
	if err != nil {
		return nil, err
	}
	if b, err := json.Marshal(s); err == nil {
		_ = os.MkdirAll(cacheDir, 0o700)
		_ = os.WriteFile(cache, b, 0o600)
	}
	return mergeSchema(builtinSchema, s), nil
}
