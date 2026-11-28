package main

// Decoding of sc.game.telemetry.v1.TelemetryStreamResponse — only the parts Crew Link uses.
// Field numbers follow the schema embedded in StarCitizen.exe (types.proto / api.proto).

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
	Title     string `json:"title"`
	Giver     string `json:"giver"`
	Objective string `json:"objective"`
	Done      uint64 `json:"objectives_completed"`
	Total     uint64 `json:"objectives_total"`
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

var (
	locomotionNames = map[uint64]string{1: "on_foot", 2: "eva", 3: "seated"}
	crewRoleNames   = map[uint64]string{1: "pilot", 2: "gunner", 3: "crew"}
	operatorNames   = map[uint64]string{1: "inactive", 2: "flight", 3: "combat", 4: "turret", 5: "missile", 6: "scanning", 7: "mining", 8: "quantum", 9: "refuel", 11: "salvage"}
	vehicleTypes    = map[uint64]string{1: "spaceship", 2: "ground", 3: "gravlev", 4: "boat"}
	quantumStates   = map[uint64]string{1: "off", 2: "idle", 3: "aligning", 4: "traveling", 5: "cooldown"}
	gameStates      = map[uint64]string{1: "front_end", 2: "loading", 3: "in_game"}
	eventNames      = map[uint64]string{1: "spawn", 2: "dead", 3: "enter_seat", 4: "leave_seat", 5: "respawn", 6: "downed"}
)

func decodeGauge(b []byte) *Gauge {
	g := &Gauge{}
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case 1:
			g.Current = f.float32()
		case 2:
			g.Max = f.float32()
		}
	})
	return g
}

func decodeLocationName(b []byte) string {
	id, name := "", ""
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case 1:
			id = f.str()
		case 2:
			name = f.str()
		}
	})
	if name != "" {
		return name
	}
	return id
}

func decodeVitals(b []byte) *Vitals {
	v := &Vitals{}
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case 1:
			v.Health = decodeGauge(f.bytes)
		case 2:
			v.Oxygen = decodeGauge(f.bytes)
		case 3:
			v.Hunger = decodeGauge(f.bytes)
		case 4:
			v.Thirst = decodeGauge(f.bytes)
		case 5:
			v.BodyTemp = decodeGauge(f.bytes)
		case 7:
			v.HeartRate = f.float32()
		case 8:
			v.Gravity = f.float32()
		case 9:
			v.Pressure = f.float32()
		case 10:
			v.Intoxication = int64(int32(f.varint))
		}
	})
	return v
}

func decodeContract(b []byte) *Contract {
	var c *Contract
	_ = eachField(b, func(f wireField) {
		if f.num != 2 {
			return
		}
		c = &Contract{}
		_ = eachField(f.bytes, func(g wireField) {
			switch g.num {
			case 2:
				c.Title = g.str()
			case 3:
				c.Giver = g.str()
			case 4:
				_ = eachField(g.bytes, func(h wireField) {
					if h.num == 1 {
						c.Objective = h.str()
					}
				})
			case 5:
				c.Done = g.varint
			case 6:
				c.Total = g.varint
			}
		})
	})
	return c
}

func decodeActorState(b []byte) *ActorState {
	s := &ActorState{}
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case 1:
			s.Locomotion = locomotionNames[f.varint]
		case 2:
			s.CrewRole = crewRoleNames[f.varint]
		case 3:
			s.SeatName = f.str()
		case 4:
			s.UECBalance = int64(f.varint)
		case 5:
			s.OperatorMode = operatorNames[f.varint]
		case 6:
			_ = eachField(f.bytes, func(g wireField) {
				switch g.num {
				case 1:
					if n := decodeLocationName(g.bytes); n != "" {
						s.Location = append(s.Location, n)
					}
				case 2:
					s.Jurisdiction = decodeLocationName(g.bytes)
				case 3:
					s.Armistice = g.boolean()
				}
			})
		case 7:
			s.Contract = decodeContract(f.bytes)
		case 8:
			s.CrimeStat = f.varint
		case 9:
			s.PlayerName = f.str()
		}
	})
	return s
}

func decodeEnvironment(b []byte) *Environment {
	e := &Environment{}
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case 1:
			e.ExternalTemp = f.float32()
		case 2:
			e.Radiation = f.float32()
		case 3:
			e.Breathable = f.boolean()
		}
	})
	return e
}

func decodeVehicleState(b []byte) *Vehicle {
	v := &Vehicle{}
	_ = eachField(b, func(f wireField) {
		switch f.num {
		case 1:
			v.Name = f.str()
		case 2:
			v.ClassName = f.str()
		case 3:
			v.Manufacturer = f.str()
		case 4:
			v.Type = vehicleTypes[f.varint]
		case 10:
			_ = eachField(f.bytes, func(g wireField) {
				switch g.num {
				case 1:
					x := g.float32()
					v.Shields = &x
				case 2:
					v.ShieldFaces = append(v.ShieldFaces, g.floats()...)
				}
			})
		case 11:
			x := f.float32()
			v.Health = &x
		case 13:
			q := &Quantum{}
			_ = eachField(f.bytes, func(g wireField) {
				switch g.num {
				case 1:
					q.State = quantumStates[g.varint]
				case 4:
					q.Destination = decodeLocationName(g.bytes)
				case 5:
					q.ETASeconds = g.float32()
				}
			})
			v.Quantum = q
		}
	})
	return v
}

// decodeFrame reads one TelemetryStreamResponse. Sections the game left out stay nil (the stream sends partial frames).
func decodeFrame(b []byte) (*Frame, error) {
	fr := &Frame{}
	err := eachField(b, func(f wireField) {
		switch f.num {
		case 1:
			_ = eachField(f.bytes, func(g wireField) {
				switch g.num {
				case 1:
					fr.Sequence = g.varint
				case 2:
					fr.GameTimeMs = int64(g.varint)
				}
			})
		case 3:
			fr.HasVehicle = true
			_ = eachField(f.bytes, func(g wireField) {
				if g.num == 2 {
					fr.Vehicle = decodeVehicleState(g.bytes)
				}
			})
		case 5:
			_ = eachField(f.bytes, func(g wireField) {
				if g.num != 1 {
					return
				}
				_ = eachField(g.bytes, func(h wireField) {
					if h.num == 1 {
						if name, ok := eventNames[h.varint]; ok {
							fr.Events = append(fr.Events, name)
						}
					}
				})
			})
		case 6:
			fr.HasActor = true
			_ = eachField(f.bytes, func(g wireField) {
				switch g.num {
				case 1:
					fr.Vitals = decodeVitals(g.bytes)
				case 2:
					fr.State = decodeActorState(g.bytes)
				case 3:
					fr.Environment = decodeEnvironment(g.bytes)
				}
			})
		case 9:
			_ = eachField(f.bytes, func(g wireField) {
				switch g.num {
				case 1:
					fr.GameState = gameStates[g.varint]
				case 2:
					fr.MenuOpen = g.boolean()
				case 3:
					fr.GameMode = g.str()
				}
			})
		}
	})
	return fr, err
}
