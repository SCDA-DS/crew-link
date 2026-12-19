package main

// Decoding of sc.game.telemetry.v1.TelemetryStreamResponse — only the parts Crew Link uses.

import "strings"

type Gauge struct {
	Current float64 `json:"current"`
	Max     float64 `json:"max"`
}

type Vitals struct {
	Health       *Gauge  `json:"health,omitempty"`
	Oxygen       *Gauge  `json:"oxygen,omitempty"`
	Hunger       *Gauge  `json:"hunger,omitempty"`
	Thirst       *Gauge  `json:"thirst,omitempty"`
	BodyTemp     *Gauge  `json:"body_temperature,omitempty"`
	HeartRate    float64 `json:"heart_rate"`
	Gravity      float64 `json:"gravity"`
	Pressure     float64 `json:"pressure"`
	Intoxication int64   `json:"intoxication_level"`
}

type Contract struct {
	// Revision changes whenever the contract or its progress changes. The game sends the details only on the frame
	// where the revision changes (SDK 5.0: "keep the last received details until the revision changes").
	Revision   uint64 `json:"revision"`
	HasDetails bool   `json:"-"`
	Title      string `json:"title"`
	Giver      string `json:"giver"`
	Objective  string `json:"objective"`
	Done       uint64 `json:"objectives_completed"`
	Total      uint64 `json:"objectives_total"`
	EndsAtMs   int64  `json:"ends_at_unix_ms,omitempty"`
}

type ActorState struct {
	Locomotion   string    `json:"locomotion"`
	CrewRole     string    `json:"crew_role"`
	SeatName     string    `json:"seat_name"`
	UECBalance   int64     `json:"uec_balance"` // read locally, never sent
	OperatorMode string    `json:"operator_mode"`
	Location     []string  `json:"location"`
	Jurisdiction string    `json:"jurisdiction"`
	Armistice    bool      `json:"armistice_zone"`
	Contract     *Contract `json:"tracked_contract,omitempty"`
	CrimeStat    uint64    `json:"crime_stat"`
	PlayerName   string    `json:"player_name"`
}

type Environment struct {
	ExternalTemp float64 `json:"external_temperature"`
	Radiation    float64 `json:"ambient_radiation_rate"`
	Breathable   bool    `json:"breathable_atmosphere"`
}

type Quantum struct {
	State       string  `json:"state"`
	Destination string  `json:"destination"`
	ETASeconds  float64 `json:"eta_seconds"`
	Spool       float64 `json:"spool_ratio"`
	Calibration float64 `json:"calibration_ratio"`
	RemainingM  float64 `json:"remaining_distance_m"`
}

type Vehicle struct {
	Name         string    `json:"name"`
	ClassName    string    `json:"class_name"`
	Manufacturer string    `json:"manufacturer"`
	Type         string    `json:"type"`
	Health       *float64  `json:"health,omitempty"`
	Shields      *float64  `json:"shields,omitempty"`
	ShieldFaces  []float64 `json:"shield_faces,omitempty"`
	Quantum      *Quantum  `json:"quantum_travel,omitempty"`
	// 4.10+: flight instruments and warning lights
	Landed       *bool    `json:"is_landed,omitempty"`
	Speed        *float64 `json:"speed,omitempty"`
	HydrogenFuel *float64 `json:"hydrogen_fuel,omitempty"`
	QuantumFuel  *float64 `json:"quantum_fuel,omitempty"`
	Altitude     *float64 `json:"altitude,omitempty"`
	Warnings     []string `json:"warnings,omitempty"` // e.g. "hit:major", "misl:minor"
}

type Frame struct {
	Sequence    uint64
	GameTimeMs  int64
	HasActor    bool
	Vitals      *Vitals
	State       *ActorState
	Environment *Environment
	HasVehicle  bool
	Vehicle     *Vehicle
	Events      []string
	GameState   string
	MenuOpen    bool
	GameMode    string
}

// Every decoder looks field numbers up by name in the current schema (see schema.go).

func decodeGauge(b []byte) *Gauge {
	m := sch().msg("Gauge")
	g := &Gauge{}
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case m["current"]:
			g.Current = f.float32()
		case m["max"]:
			g.Max = f.float32()
		}
	})
	return g
}

func decodeLocationName(b []byte) string {
	m := sch().msg("LocationName")
	id, name := "", ""
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case m["id"]:
			id = f.str()
		case m["display_name"]:
			name = f.str()
		}
	})
	if name != "" {
		return name
	}
	return id
}

func decodeVitals(b []byte) *Vitals {
	m := sch().msg("ActorVitals")
	v := &Vitals{}
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case m["health"]:
			v.Health = decodeGauge(f.bytes)
		case m["oxygen"]:
			v.Oxygen = decodeGauge(f.bytes)
		case m["hunger"]:
			v.Hunger = decodeGauge(f.bytes)
		case m["thirst"]:
			v.Thirst = decodeGauge(f.bytes)
		case m["body_temperature"]:
			v.BodyTemp = decodeGauge(f.bytes)
		case m["heart_rate"]:
			v.HeartRate = f.float32()
		case m["gravity"]:
			v.Gravity = f.float32()
		case m["pressure"]:
			v.Pressure = f.float32()
		case m["intoxication_level"]:
			v.Intoxication = int64(int32(f.varint))
		}
	})
	return v
}

func decodeContract(b []byte) *Contract {
	s := sch()
	ac, cd, co := s.msg("ActorContract"), s.msg("ContractDetails"), s.msg("ContractObjective")
	c := &Contract{}
	_ = eachField(b, func(f wireField) {
		if f.num == ac["revision"] {
			c.Revision = f.varint
		}
		if f.num != ac["details"] {
			return
		}
		c.HasDetails = true
		_ = eachField(f.bytes, func(g wireField) {
			switch g.num {
			case cd["title"]:
				c.Title = g.str()
			case cd["giver_name"]:
				c.Giver = g.str()
			case cd["ends_at_unix_ms"]:
				c.EndsAtMs = int64(g.varint)
			case cd["current_objective"]:
				_ = eachField(g.bytes, func(h wireField) {
					if h.num == co["text"] {
						c.Objective = h.str()
					}
				})
			case cd["objectives_completed"]:
				c.Done = g.varint
			case cd["objectives_total"]:
				c.Total = g.varint
			}
		})
	})
	return c
}

func decodeActorState(b []byte) *ActorState {
	sc := sch()
	m, loc := sc.msg("ActorState"), sc.msg("ActorLocation")
	s := &ActorState{}
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case m["locomotion"]:
			s.Locomotion = sc.enum("ActorLocomotionState", f.varint)
		case m["crew_role"]:
			s.CrewRole = sc.enum("ActorCrewRole", f.varint)
		case m["seat_name"]:
			s.SeatName = f.str()
		case m["uec_balance"]:
			s.UECBalance = int64(f.varint)
		case m["operator_mode"]:
			s.OperatorMode = sc.enum("ActorOperatorMode", f.varint)
		case m["location"]:
			_ = eachField(f.bytes, func(g wireField) {
				switch g.num {
				case loc["hierarchy"]:
					if n := decodeLocationName(g.bytes); n != "" {
						s.Location = append(s.Location, n)
					}
				case loc["jurisdiction"]:
					s.Jurisdiction = decodeLocationName(g.bytes)
				case loc["armistice_zone"]:
					s.Armistice = g.boolean()
				}
			})
		case m["tracked_contract"]:
			s.Contract = decodeContract(f.bytes)
		case m["crime_stat"]:
			s.CrimeStat = f.varint
		case m["player_name"]:
			s.PlayerName = f.str()
		}
	})
	return s
}

func decodeEnvironment(b []byte) *Environment {
	m := sch().msg("ActorEnvironment")
	e := &Environment{}
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case m["external_temperature"]:
			e.ExternalTemp = f.float32()
		case m["ambient_radiation_rate"]:
			e.Radiation = f.float32()
		case m["breathable_atmosphere"]:
			e.Breathable = f.boolean()
		}
	})
	return e
}

// warnings lists the annunciator lights that are on or flashing (e.g. "hit", "misl").
func decodeAnnunciators(b []byte) []string {
	sc := sch()
	m := sc.msg("VehicleAnnunciator")
	names := map[int]string{}
	for k, v := range m {
		names[v] = k
	}
	var out []string
	_ = eachField(b, func(f wireField) {
		st := sc.enum("AnnunciatorState", f.varint)
		if strings.HasPrefix(st, "minor") || strings.HasPrefix(st, "major") {
			if n := names[f.num]; n != "" {
				sev := "minor"
				if strings.HasPrefix(st, "major") {
					sev = "major"
				}
				out = append(out, n+":"+sev)
			}
		}
	})
	return out
}

func decodeFlight(b []byte, v *Vehicle) {
	sc := sch()
	m, fs, fi := sc.msg("VehicleFlight"), sc.msg("VehicleFlightState"), sc.msg("VehicleFlightInstruments")
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case m["state"]:
			_ = eachField(f.bytes, func(g wireField) {
				if g.num == fs["is_landed"] {
					x := g.boolean()
					v.Landed = &x
				}
			})
		case m["instruments"]:
			_ = eachField(f.bytes, func(g wireField) {
				x := g.float32()
				switch g.num {
				case fi["speed"]:
					v.Speed = &x
				case fi["hydrogen_fuel"]:
					v.HydrogenFuel = &x
				case fi["quantum_fuel"]:
					v.QuantumFuel = &x
				case fi["altitude"]:
					v.Altitude = &x
				}
			})
		}
	})
}

func decodeVehicleState(b []byte) *Vehicle {
	sc := sch()
	m, sh, qt := sc.msg("VehicleState"), sc.msg("VehicleShields"), sc.msg("VehicleQuantumTravel")
	v := &Vehicle{}
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case m["name"]:
			v.Name = f.str()
		case m["class_name"]:
			v.ClassName = f.str()
		case m["manufacturer"]:
			v.Manufacturer = f.str()
		case m["type"]:
			v.Type = sc.enum("VehicleType", f.varint)
		case m["annunciators"]:
			v.Warnings = decodeAnnunciators(f.bytes)
		case m["flight"]:
			decodeFlight(f.bytes, v)
		case m["shields"]:
			_ = eachField(f.bytes, func(g wireField) {
				switch g.num {
				case sh["level"]:
					x := g.float32()
					v.Shields = &x
				case sh["faces"]:
					v.ShieldFaces = append(v.ShieldFaces, g.floats()...)
				}
			})
		case m["health"]:
			x := f.float32()
			v.Health = &x
		case m["quantum_travel"]:
			q := &Quantum{}
			_ = eachField(f.bytes, func(g wireField) {
				switch g.num {
				case qt["state"]:
					q.State = sc.enum("QuantumTravelState", g.varint)
				case qt["destination"]:
					q.Destination = decodeLocationName(g.bytes)
				case qt["eta_seconds"]:
					q.ETASeconds = g.float32()
				case qt["spool_ratio"]:
					q.Spool = g.float32()
				case qt["calibration_ratio"]:
					q.Calibration = g.float32()
				case qt["remaining_distance_m"]:
					q.RemainingM = g.float64()
				}
			})
			v.Quantum = q
		}
	})
	return v
}

// decodeFrame reads one TelemetryStreamResponse. Sections the game left out stay nil (the stream sends partial frames).
func decodeFrame(b []byte) (*Frame, error) {
	sc := sch()
	top, hd, vf, ef, ge, af, gf := sc.msg("TelemetryStreamResponse"), sc.msg("FrameHeader"), sc.msg("VehicleFrame"),
		sc.msg("EventsFrame"), sc.msg("GameEvent"), sc.msg("ActorFrame"), sc.msg("GameFrame")
	fr := &Frame{}
	err := eachField(b, func(f wireField) {
		switch f.num {
		case top["header"]:
			_ = eachField(f.bytes, func(g wireField) {
				switch g.num {
				case hd["sequence"]:
					fr.Sequence = g.varint
				case hd["game_time_unix_ms"]:
					fr.GameTimeMs = int64(g.varint)
				}
			})
		case top["vehicle"]:
			fr.HasVehicle = true
			_ = eachField(f.bytes, func(g wireField) {
				if g.num == vf["state"] {
					fr.Vehicle = decodeVehicleState(g.bytes)
				}
			})
		case top["events"]:
			_ = eachField(f.bytes, func(g wireField) {
				if g.num != ef["events"] {
					return
				}
				_ = eachField(g.bytes, func(h wireField) {
					if h.num == ge["type"] {
						if name := sc.enum("GameEventType", h.varint); name != "" {
							fr.Events = append(fr.Events, name)
						}
					}
				})
			})
		case top["actor"]:
			fr.HasActor = true
			_ = eachField(f.bytes, func(g wireField) {
				switch g.num {
				case af["vitals"]:
					fr.Vitals = decodeVitals(g.bytes)
				case af["state"]:
					fr.State = decodeActorState(g.bytes)
				case af["environment"]:
					fr.Environment = decodeEnvironment(g.bytes)
				}
			})
		case top["game"]:
			_ = eachField(f.bytes, func(g wireField) {
				switch g.num {
				case gf["state"]:
					fr.GameState = sc.enum("GameState", g.varint)
				case gf["menu_open"]:
					fr.MenuOpen = g.boolean()
				case gf["game_mode"]:
					fr.GameMode = g.str()
				}
			})
		}
	})
	return fr, err
}
