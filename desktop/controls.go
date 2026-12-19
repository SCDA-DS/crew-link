package main

// Ship controls (5.0+): buttons on Crew Link's own page that trigger game actions through the telemetry API's
// TriggerGameAction, next to the live state each one changes.
//
// Rules this follows (Star Citizen Developer Terms §4 and the SDK telemetry docs):
//   - an action is sent only when the player presses a button on this PC's page — never from the website, never from
//     telemetry, a timer or a loop;
//   - only actions the game lists in ListTriggerableActions are offered (it lists non-combat actions only);
//   - the game must have Options → FOIP → Game Telemetry Actions switched on;
//   - nothing about controls is sent online.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"
)

// Control is one state-paired button. The pairs come from CIG's SDK field catalog
// (crates/sc-field-catalog/fields.toml), so the state shown is the one the action changes.
type Control struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Group  string `json:"group"`
	Action string `json:"action"`
	On     *bool  `json:"on"` // nil: unknown right now (not in a seat that reports it)
	Busy   bool   `json:"busy,omitempty"`
	Avail  *bool  `json:"available,omitempty"`
}

type controlDef struct {
	id, label, group, action string
	read                     func(c *controlState) (on, ok bool)
}

// controlState is what the latest frame says about the things the controls change.
type controlState struct {
	power    map[string]bool // nil when the frame has no power state
	lights   *bool
	doorOpen string
	doorLock string
	gear     string
	vtol     string
	xform    string
	settings map[string][2]bool // name -> {enabled, active}; plain bools are stored as {true, value}
	weapons  map[string]bool
	turretLA *bool
}

func pwr(name string) func(c *controlState) (bool, bool) {
	return func(c *controlState) (bool, bool) {
		if c.power == nil {
			return false, false
		}
		return c.power[name], true
	}
}

func setting(name string, invert bool) func(c *controlState) (bool, bool) {
	return func(c *controlState) (bool, bool) {
		v, ok := c.settings[name]
		if !ok {
			return false, false
		}
		return v[1] != invert, true
	}
}

func weapon(name string) func(c *controlState) (bool, bool) {
	return func(c *controlState) (bool, bool) {
		v, ok := c.weapons[name]
		return v, ok
	}
}

func deployed(get func(c *controlState) string) func(c *controlState) (bool, bool) {
	return func(c *controlState) (bool, bool) {
		s := get(c)
		return s == "deployed" || s == "deploying", s != ""
	}
}

var controlDefs = []controlDef{
	// Engineering
	{"pwr_all", "All power", "Engineering", "v_power_toggle", func(c *controlState) (bool, bool) {
		if c.power == nil {
			return false, false
		}
		for _, n := range []string{"powerplants", "engines", "weapons", "coolers", "life_support", "shield_generators"} {
			if !c.power[n] {
				return false, true
			}
		}
		return true, true
	}},
	{"pwr_engines", "Engines", "Engineering", "v_power_toggle_thrusters", pwr("engines")},
	{"pwr_weapons", "Weapons power", "Engineering", "v_power_toggle_weapons", pwr("weapons")},
	{"pwr_shields", "Shields", "Engineering", "v_power_toggle_shields", pwr("shield_generators")},
	// Doors & lights
	{"lights", "Exterior lights", "Doors & lights", "v_lights", func(c *controlState) (bool, bool) {
		if c.lights == nil {
			return false, false
		}
		return *c.lights, true
	}},
	{"doors_open", "Doors open", "Doors & lights", "v_toggle_all_doors", func(c *controlState) (bool, bool) {
		return c.doorOpen == "opened", c.doorOpen != ""
	}},
	{"doors_lock", "Doors locked", "Doors & lights", "v_toggle_all_doorlocks", func(c *controlState) (bool, bool) {
		return c.doorLock == "locked", c.doorLock != ""
	}},
	{"light_amp", "Light amplification", "Doors & lights", "v_light_amplification_toggle", func(c *controlState) (bool, bool) {
		if c.turretLA != nil {
			return *c.turretLA, true
		}
		v, ok := c.settings["flight_light_amplification"]
		return v[1], ok
	}},
	// Flight
	{"gear", "Landing gear", "Flight", "v_toggle_landing_system", deployed(func(c *controlState) string { return c.gear })},
	{"vtol", "VTOL", "Flight", "v_vtol_toggle", deployed(func(c *controlState) string { return c.vtol })},
	{"ifcs_coupled", "Decoupled", "Flight", "v_ifcs_vector_decoupling_toggle", setting("ifcs_coupled", true)},
	{"ifcs_cruise", "Cruise control", "Flight", "v_ifcs_throttle_swap_mode", setting("ifcs_cruise_mode", false)},
	{"ifcs_speed_limiter", "Speed limiter", "Flight", "v_ifcs_speed_limiter_toggle", setting("ifcs_speed_limiter", false)},
	{"ifcs_gravity_comp", "Gravity compensation", "Flight", "v_ifcs_gravity_compensation_toggle", setting("ifcs_gravity_compensation", false)},
	{"ifcs_g_safe", "G-Safe", "Flight", "v_ifcs_toggle_gforce_safety", setting("ifcs_g_safe", false)},
	{"ifcs_esp", "ESP", "Flight", "v_ifcs_toggle_esp", setting("ifcs_esp", false)},
	{"ifcs_prox_assist", "Proximity assist", "Flight", "v_ifcs_proximity_assist_toggle", setting("ifcs_proximity_assist", false)},
	{"ifcs_stability", "Stability assist", "Flight", "v_ifcs_stability_toggle", setting("ifcs_stability", false)},
	{"ifcs_wind_comp", "Wind compensation", "Flight", "v_ifcs_wind_compensation_toggle", setting("ifcs_wind_compensation", false)},
	{"ifcs_core", "IFCS core", "Flight", "v_ifcs_core_toggle", setting("ifcs_core", false)},
	{"ifcs_command", "Command behaviour", "Flight", "v_ifcs_command_toggle", setting("ifcs_command_behaviour", false)},
	// Weapon settings (aiming aids and UI only; the game doesn't offer firing)
	{"wpn_gimbal", "Gimbals locked", "Weapon settings", "v_weapon_gimbals_state_toggle", weapon("gimbals_locked")},
	{"wpn_stagger", "Staggered fire", "Weapon settings", "v_weapon_staggered_fire_toggle", weapon("staggered_fire")},
	{"wpn_prec_lines", "Precision lines", "Weapon settings", "v_weapon_pip_prec_line_toggle", weapon("precision_lines")},
	{"wpn_single_pip", "Single pip", "Weapon settings", "v_weapon_pip_combination_type_toggle", weapon("use_single_pips")},
	{"wpn_lag_pip", "Lag pips", "Weapon settings", "v_weapon_pip_toggle_lead_lag", weapon("use_lag_pips")},
	{"wpn_pip_fade", "Fading pips", "Weapon settings", "v_weapon_pip_fade_toggle", weapon("use_fading_pips")},
	{"wpn_magnified", "Magnified weapon UI", "Weapon settings", "v_weapon_ui_scale_toggle", weapon("magnified_ui")},
}

// decodeControls reads the controls' state from a whole TelemetryStreamResponse.
func decodeControls(b []byte) *controlState {
	sc := sch()
	top, vf, vs, ds, fl, fs, ws, wf, tf, av := sc.msg("TelemetryStreamResponse"), sc.msg("VehicleFrame"),
		sc.msg("VehicleState"), sc.msg("VehicleDoorState"), sc.msg("VehicleFlight"), sc.msg("VehicleFlightState"),
		sc.msg("WeaponsSettings"), sc.msg("WeaponsFrame"), sc.msg("TurretFrame"), sc.msg("Availability")
	c := &controlState{settings: map[string][2]bool{}}
	byNum := func(m map[string]int) map[int]string {
		out := map[int]string{}
		for k, v := range m {
			out[v] = k
		}
		return out
	}
	settingNames, powerNames, weaponNames := byNum(sc.msg("VehicleFlightSettings")), byNum(sc.msg("VehiclePowerState")), byNum(ws)
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case top["vehicle"]:
			_ = eachField(f.bytes, func(g wireField) {
				if g.num != vf["state"] {
					return
				}
				_ = eachField(g.bytes, func(h wireField) {
					switch h.num {
					case vs["lights_enabled"]:
						v := h.boolean()
						c.lights = &v
					case vs["power"]:
						c.power = map[string]bool{}
						_ = eachField(h.bytes, func(p wireField) {
							if n := powerNames[p.num]; n != "" {
								c.power[n] = p.boolean()
							}
						})
					case vs["doors"]:
						_ = eachField(h.bytes, func(d wireField) {
							switch d.num {
							case ds["open_state"]:
								c.doorOpen = sc.enum("DoorOpenState", d.varint)
							case ds["lock_state"]:
								c.doorLock = sc.enum("DoorLockState", d.varint)
							}
						})
					case vs["flight"]:
						_ = eachField(h.bytes, func(x wireField) {
							switch x.num {
							case fl["state"]:
								_ = eachField(x.bytes, func(s wireField) {
									st := sc.enum("VehicleComponentDeploymentState", s.varint)
									switch s.num {
									case fs["gear"]:
										c.gear = st
									case fs["vtol"]:
										c.vtol = st
									case fs["transformation"]:
										c.xform = st
									}
								})
							case fl["settings"]:
								_ = eachField(x.bytes, func(s wireField) {
									n := settingNames[s.num]
									if n == "" {
										return
									}
									if s.typ == 2 { // Availability
										var e, a bool
										_ = eachField(s.bytes, func(q wireField) {
											switch q.num {
											case av["enabled"]:
												e = q.boolean()
											case av["active"]:
												a = q.boolean()
											}
										})
										c.settings[n] = [2]bool{e, a}
									} else {
										c.settings[n] = [2]bool{true, s.boolean()}
									}
								})
							}
						})
					}
				})
			})
		case top["weapons"]:
			_ = eachField(f.bytes, func(g wireField) {
				if g.num != wf["settings"] {
					return
				}
				c.weapons = map[string]bool{}
				for _, n := range weaponNames { // proto3: a missing bool is false
					c.weapons[n] = false
				}
				_ = eachField(g.bytes, func(s wireField) {
					if n := weaponNames[s.num]; n != "" {
						c.weapons[n] = s.boolean()
					}
				})
			})
		case top["turret"]:
			v := false
			_ = eachField(f.bytes, func(g wireField) {
				if g.num == tf["light_amplification"] {
					v = g.boolean()
				}
			})
			c.turretLA = &v
		}
	})
	return c
}

// ---------------------------------------------------------------- the action list and triggering

// GameAction is one entry from ListTriggerableActions.
type GameAction struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	Holdable bool   `json:"holdable"`
}

type actionBook struct {
	mu      sync.Mutex
	list    []GameAction
	at      time.Time
	err     string
	state   *controlState
	stateAt time.Time
	busy    map[string]time.Time
}

func newActionBook() *actionBook { return &actionBook{busy: map[string]time.Time{}} }

// setFrame keeps the controls' state from the newest frame.
func (k *actionBook) setFrame(b []byte, now time.Time) {
	c := decodeControls(b)
	k.mu.Lock()
	k.state, k.stateAt = c, now
	k.mu.Unlock()
}

// grpcUnary calls a unary method on the game's telemetry service and returns the response message.
func grpcUnary(ctx context.Context, client *http.Client, port int, pass, method string, msg []byte) ([]byte, error) {
	body := make([]byte, 5, 5+len(msg))
	binary.BigEndian.PutUint32(body[1:], uint32(len(msg)))
	body = append(body, msg...)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		fmt.Sprintf("http://127.0.0.1:%d/sc.game.telemetry.v1.GameTelemetryService/%s", port, method), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("TE", "trailers")
	for k, v := range authHeaders(pass) {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if s := res.Header.Get("Grpc-Status"); s != "" && s != "0" {
		return nil, actionErr(s, res.Header.Get("Grpc-Message"))
	}
	var head [5]byte
	if _, err := io.ReadFull(res.Body, head[:]); err != nil {
		if s := res.Trailer.Get("Grpc-Status"); s != "" && s != "0" {
			return nil, actionErr(s, res.Trailer.Get("Grpc-Message"))
		}
		return nil, err
	}
	n := binary.BigEndian.Uint32(head[1:])
	if n > 1<<20 {
		return nil, errors.New("game sent an oversized reply")
	}
	out := make([]byte, n)
	if _, err := io.ReadFull(res.Body, out); err != nil {
		return nil, err
	}
	_, _ = io.ReadFull(res.Body, make([]byte, 1)) // reach the trailers
	if s := res.Trailer.Get("Grpc-Status"); s != "" && s != "0" {
		return nil, actionErr(s, res.Trailer.Get("Grpc-Message"))
	}
	return out, nil
}

func actionErr(status, message string) error {
	switch status {
	case "7", "9": // PERMISSION_DENIED, FAILED_PRECONDITION
		return fmt.Errorf("switch on Options → FOIP → Game Telemetry Actions in game (%s)", message)
	}
	return grpcErr("game", status, message)
}

// listActions asks the game which actions it accepts.
func listActions(ctx context.Context, client *http.Client, port int, pass string) ([]GameAction, error) {
	b, err := grpcUnary(ctx, client, port, pass, "ListTriggerableActions", nil)
	if err != nil {
		return nil, err
	}
	sc := sch()
	r, ta := sc.msg("ListTriggerableActionsResponse"), sc.msg("TriggerableAction")
	var out []GameAction
	err = eachField(b, func(f wireField) {
		if f.num != r["actions"] {
			return
		}
		var a GameAction
		_ = eachField(f.bytes, func(g wireField) {
			switch g.num {
			case ta["action_name"]:
				a.Name = g.str()
			case ta["category"]:
				a.Category = g.str()
			case ta["holdable"]:
				a.Holdable = g.boolean()
			}
		})
		if a.Name != "" {
			out = append(out, a)
		}
	})
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].Name < out[j].Name
	})
	return out, err
}

// triggerRequest encodes TriggerGameActionRequest.
func triggerRequest(name string, holdMs uint32) []byte {
	m := sch().msg("TriggerGameActionRequest")
	var b []byte
	b = binary.AppendUvarint(b, uint64(m["action_name"])<<3|2)
	b = binary.AppendUvarint(b, uint64(len(name)))
	b = append(b, name...)
	if holdMs > 0 {
		b = binary.AppendUvarint(b, uint64(m["hold_ms"])<<3)
		b = binary.AppendUvarint(b, uint64(holdMs))
	}
	return b
}

// actionStatusText turns the game's answer into something a player can act on.
var actionStatusText = map[string]string{
	"ok":               "",
	"unknown_action":   "the game doesn't know that action",
	"map_inactive":     "not available right now (for example a ship control while on foot)",
	"rate_limited":     "too quick — wait a moment",
	"failed":           "the game couldn't do it",
	"hold_not_allowed": "that action can't be held",
	"filtered":         "blocked by the game right now (cutscene or menu open)",
}

// triggerAction sends one player-pressed action. holdMs is capped at the game's 10 s limit.
func triggerAction(ctx context.Context, client *http.Client, port int, pass, name string, holdMs uint32) (string, error) {
	if holdMs > 10000 {
		holdMs = 10000
	}
	b, err := grpcUnary(ctx, client, port, pass, "TriggerGameAction", triggerRequest(name, holdMs))
	if err != nil {
		return "", err
	}
	sc := sch()
	r := sc.msg("TriggerGameActionResponse")
	status, msg := "", ""
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case r["status"]:
			status = sc.enum("TriggerGameActionStatus", f.varint)
		case r["message"]:
			msg = f.str()
		}
	})
	if status == "ok" {
		return "ok", nil
	}
	text, known := actionStatusText[status]
	if !known || text == "" {
		text = "the game didn't accept it"
	}
	if msg != "" {
		text += " (" + msg + ")"
	}
	return status, errors.New(text)
}

// ---------------------------------------------------------------- the app side

const actionListTTL = time.Minute

// refreshActions fetches the game's action list in the background when it's missing or old.
func (a *App) refreshActions(force bool) {
	k := a.acts
	k.mu.Lock()
	if k.busy["__list"].After(time.Now().Add(-5*time.Second)) || (!force && len(k.list) > 0 && time.Since(k.at) < actionListTTL) {
		k.mu.Unlock()
		return
	}
	k.busy["__list"] = time.Now()
	k.mu.Unlock()
	a.mu.Lock()
	port, conn := a.port, a.conn
	a.mu.Unlock()
	if port == 0 || conn != "connected" {
		k.mu.Lock()
		delete(k.busy, "__list")
		k.mu.Unlock()
		return
	}
	go func() {
		pass, _ := a.passphrase()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		list, err := listActions(ctx, a.actsClient, port, pass)
		k.mu.Lock()
		defer k.mu.Unlock()
		delete(k.busy, "__list")
		k.at = time.Now()
		if err != nil {
			k.err = err.Error()
			return
		}
		k.list, k.err = list, ""
		if len(list) == 0 {
			k.err = "the game offered no actions — switch on Options → FOIP → Game Telemetry Actions"
		}
	}()
}

// Controls is what the Ship controls panel shows.
func (a *App) Controls() map[string]any {
	a.refreshActions(false)
	k := a.acts
	k.mu.Lock()
	defer k.mu.Unlock()
	known := map[string]bool{}
	for _, x := range k.list {
		known[x.Name] = true
	}
	fresh := k.state != nil && time.Since(k.stateAt) < 2*time.Second
	var ctls []Control
	for _, d := range controlDefs {
		c := Control{ID: d.id, Label: d.label, Group: d.group, Action: d.action}
		if len(k.list) > 0 && !known[d.action] {
			continue // this game version doesn't offer it
		}
		if fresh {
			if on, ok := d.read(k.state); ok {
				c.On = &on
			}
		}
		c.Busy = k.busy[d.action].After(time.Now().Add(-time.Second))
		ctls = append(ctls, c)
	}
	a.mu.Lock()
	connected := a.conn == "connected"
	a.mu.Unlock()
	return map[string]any{
		"connected":  connected,
		"error":      k.err,
		"controls":   ctls,
		"actions":    k.list,
		"favourites": a.cfg.Get().Favourites,
		"context":    a.tr.Context(time.Now()),
	}
}

// Trigger sends one action the player pressed on this PC's page.
func (a *App) Trigger(name string, holdMs uint32) error {
	a.mu.Lock()
	port, conn := a.port, a.conn
	a.mu.Unlock()
	if conn != "connected" || port == 0 {
		return errors.New("Crew Link isn't connected to the game")
	}
	k := a.acts
	k.mu.Lock()
	ok, holdable := false, false
	for _, x := range k.list {
		if x.Name == name {
			ok, holdable = true, x.Holdable
		}
	}
	k.mu.Unlock()
	if !ok {
		a.refreshActions(true)
		return errors.New("the game doesn't offer that action right now")
	}
	if !holdable {
		holdMs = 0
	}
	k.mu.Lock()
	k.busy[name] = time.Now()
	k.mu.Unlock()
	pass, _ := a.passphrase()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_, err := triggerAction(ctx, a.actsClient, port, pass, name, holdMs)
	return err
}

// ToggleFavourite pins or unpins an action.
func (a *App) ToggleFavourite(name string, on bool) error {
	return a.cfg.Update(func(c *Config) {
		out := []string{}
		for _, f := range c.Favourites {
			if f != name {
				out = append(out, f)
			}
		}
		if on && len(out) < 48 {
			out = append(out, name)
		}
		c.Favourites = out
	})
}
