package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// descriptor builders (FileDescriptorProto, DescriptorProto, FieldDescriptorProto, EnumDescriptorProto)
func dField(name string, num int) []byte { return fBytes(2, fStr(1, name), fVarint(3, uint64(num))) }
func dMsg(name string, fields ...[]byte) []byte {
	return fBytes(4, append(fStr(1, name), bytes.Join(fields, nil)...))
}
func dEnum(name string, values ...string) []byte {
	b := fStr(1, name)
	for i, v := range values {
		b = append(b, fBytes(2, fStr(1, v), fVarint(2, uint64(i)))...)
	}
	return fBytes(5, b)
}
func dFile(name string, parts ...[]byte) []byte {
	return append(fStr(1, name), bytes.Join(parts, nil)...)
}

// A future game build where CIG renumbered fields. Crew Link must still read them, by name.
func TestSchemaFromExeHandlesRenumberedFields(t *testing.T) {
	types := dFile("sc/game/telemetry/v1/types.proto",
		fStr(2, "sc.game.telemetry.v1"),
		dMsg("Gauge", dField("current", 1), dField("max", 2)),
		dMsg("ActorVitals", dField("health", 1), dField("heart_rate", 17)), // moved from 7 to 17
		dMsg("ActorState", dField("locomotion", 1), dField("player_name", 20)),
		dMsg("ActorFrame", dField("vitals", 1), dField("state", 2)),
		dEnum("ActorLocomotionState", "ACTOR_LOCOMOTION_STATE_UNSPECIFIED", "ACTOR_LOCOMOTION_STATE_ON_FOOT", "ACTOR_LOCOMOTION_STATE_EVA", "ACTOR_LOCOMOTION_STATE_SEATED", "ACTOR_LOCOMOTION_STATE_LADDER"),
		fStr(12, "proto3"),
	)
	api := dFile("sc/game/telemetry/v1/api.proto", fStr(3, "sc/game/telemetry/v1/types.proto"),
		dMsg("TelemetryStreamResponse", dField("header", 1), dField("actor", 11))) // actor moved from 6 to 11
	junk := bytes.Repeat([]byte{0x90, 0xff, 0x13, 0x00}, 50000)
	exe := bytes.Join([][]byte{junk, types, {0xff, 0xff, 0xff}, junk, api, {0x00, 0xff}, junk}, nil)
	dir := t.TempDir()
	p := filepath.Join(dir, "StarCitizen.exe")
	_ = os.WriteFile(p, exe, 0o644)

	s, err := schemaFromExe(p)
	if err != nil {
		t.Fatal(err)
	}
	if s.Fields["ActorVitals"]["heart_rate"] != 17 || s.Fields["TelemetryStreamResponse"]["actor"] != 11 {
		t.Fatalf("schema: %v", s.Fields)
	}
	if s.Enums["ActorLocomotionState"][4] != "ladder" || s.Enums["ActorLocomotionState"][3] != "seated" {
		t.Fatalf("enum: %v", s.Enums["ActorLocomotionState"])
	}
	merged := mergeSchema(builtinSchema, s)
	current.Store(merged)
	defer current.Store(nil)

	frame := fBytes(11, fBytes(1, fBytes(1, fFloat(1, 80), fFloat(2, 100)), fFloat(17, 131)), fBytes(2, fVarint(1, 4), fStr(20, "CMDR_Future")))
	fr, err := decodeFrame(frame)
	if err != nil || fr.Vitals == nil {
		t.Fatalf("decode: %v %+v", err, fr)
	}
	if math.Abs(fr.Vitals.HeartRate-131) > 0.01 || fr.State.PlayerName != "CMDR_Future" || fr.State.Locomotion != "ladder" {
		t.Fatalf("renumbered frame: %+v %+v", fr.Vitals, fr.State)
	}
	// messages the exe didn't describe fall back to built-in numbers
	if merged.Fields["VehicleState"]["name"] != 1 {
		t.Fatal("built-in fallback missing")
	}

	// cached by exe size/date
	chs := []GameChannel{{Name: "LIVE", Dir: dir}}
	_ = os.MkdirAll(filepath.Join(dir, "Bin64"), 0o755)
	_ = os.Rename(p, filepath.Join(dir, "Bin64", "StarCitizen.exe"))
	cache := t.TempDir()
	if s2, err := loadSchema(chs, cache); err != nil || s2.Fields["ActorVitals"]["heart_rate"] != 17 {
		t.Fatal(err)
	}
	if m, _ := filepath.Glob(filepath.Join(cache, "schema-*.json")); len(m) != 1 {
		t.Fatal("no cache written")
	}
}

func TestNoSchemaInExe(t *testing.T) {
	p := filepath.Join(t.TempDir(), "StarCitizen.exe")
	_ = os.WriteFile(p, bytes.Repeat([]byte("sc/game/telemetry/v1/ not a descriptor "), 1000), 0o644)
	if _, err := schemaFromExe(p); err == nil {
		t.Fatal("should fail")
	}
}

func TestShipFlightAndWarnings(t *testing.T) {
	// 4.10 pilot frame: flight instruments + "hit" and "missile" warning lights
	flight := fBytes(8, fBytes(1, fVarint(1, 0)), fBytes(3, fFloat(1, 212), fFloat(2, 0.42), fFloat(3, 0.9), fFloat(6, 1500)))
	ann := fBytes(7, fVarint(1, 1), fVarint(9, 6), fVarint(10, 3))
	frame := fBytes(3, fBytes(2, fStr(1, "Aegis Gladius"), fStr(3, "Aegis Dynamics"), fVarint(4, 1), ann, flight))
	fr, err := decodeFrame(frame)
	if err != nil {
		t.Fatal(err)
	}
	v := fr.Vehicle
	if v.Name != "Aegis Gladius" || *v.Speed != 212 || *v.Altitude != 1500 || v.Landed != nil && *v.Landed {
		t.Fatalf("flight: %+v", v)
	}
	if len(v.Warnings) != 2 || v.Warnings[0] != "hit:major" || v.Warnings[1] != "misl:minor" {
		t.Fatalf("warnings: %v", v.Warnings)
	}
	tr := newTracker()
	tr.Apply(fr, timeNow())
	sh := tr.Payload(defaultShare(), timeNow())["ship"].(map[string]any)
	if sh["h2_fuel_pct"] != 42.0 || sh["qt_fuel_pct"] != 90.0 || sh["speed"] != 212.0 {
		t.Fatalf("ship payload: %v", sh)
	}
}

// Optional: check the built-in numbers and the parser against a real descriptor set (e.g. one grabbed from the game
// with grpcurl). Not committed; run with CREWLINK_REAL_DESC=path go test -run Real
func TestRealDescriptorMatchesBuiltin(t *testing.T) {
	path := os.Getenv("CREWLINK_REAL_DESC")
	if path == "" {
		t.Skip("set CREWLINK_REAL_DESC to a FileDescriptorSet")
	}
	set, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var exe []byte
	_ = eachField(set, func(f wireField) {
		exe = append(exe, bytes.Repeat([]byte{0xcc}, 1000)...)
		exe = append(exe, f.bytes...)
	})
	exe = append(exe, bytes.Repeat([]byte{0xcc}, 1000)...)
	p := filepath.Join(t.TempDir(), "StarCitizen.exe")
	_ = os.WriteFile(p, exe, 0o644)
	s, err := schemaFromExe(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(s.Source, len(s.Fields), "messages")
	compareWithBuiltin(t, s)
}

// The same check straight against a game exe (or the descriptor bytes cut from one):
// CREWLINK_REAL_EXE=path/to/StarCitizen.exe go test -run RealExe
func TestRealExeMatchesBuiltin(t *testing.T) {
	path := os.Getenv("CREWLINK_REAL_EXE")
	if path == "" {
		t.Skip("set CREWLINK_REAL_EXE to a StarCitizen.exe")
	}
	s, err := schemaFromExe(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(s.Source, len(s.Fields), "messages")
	compareWithBuiltin(t, s)
}

// compareWithBuiltin fails when a built-in field number or enum value disagrees with the game, or when a name the
// decoders look up doesn't exist in the game's version of that message (it would silently read nothing).
func compareWithBuiltin(t *testing.T, s *Schema) {
	t.Helper()
	for msg, fields := range s.Fields {
		b := builtinSchema.Fields[msg]
		for name, num := range fields {
			if bn, ok := b[name]; ok && bn != num {
				t.Errorf("%s.%s: real %d, built-in %d", msg, name, num, bn)
			}
		}
		for name := range b {
			if _, ok := fields[name]; !ok && name != "" {
				t.Errorf("%s.%s: built-in name not in the game's schema", msg, name)
			}
		}
	}
	for enum, vals := range s.Enums {
		for k, v := range vals {
			if bv, ok := builtinSchema.Enums[enum][k]; ok && bv != v {
				t.Errorf("enum %s[%d]: real %q, built-in %q", enum, k, v, bv)
			}
		}
	}
}

// 5.0: the game wants a passphrase. Crew Link finds the request's auth field and the metadata key in the exe,
// sends the saved passphrase both ways, and reports a refusal clearly.
func TestPassphrase(t *testing.T) {
	strField := func(name string, num int) []byte {
		return fBytes(2, fStr(1, name), fVarint(3, uint64(num)), fVarint(5, 9))
	}
	types := dFile("sc/game/telemetry/v1/types.proto", fStr(2, "sc.game.telemetry.v1"),
		dMsg("ActorVitals", dField("health", 1)), fStr(12, "proto3"))
	api := dFile("sc/game/telemetry/v1/api.proto",
		dMsg("TelemetryStreamRequest", strField("client_name", 1), strField("passphrase", 2)))
	junk := bytes.Repeat([]byte{0x90, 0xff, 0x13, 0x00}, 5000)
	exe := bytes.Join([][]byte{junk, types, junk, api, []byte("\x00x-sc-telemetry-passphrase\x00"), junk}, nil)
	p := filepath.Join(t.TempDir(), "StarCitizen.exe")
	_ = os.WriteFile(p, exe, 0o644)
	s, err := schemaFromExe(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.AuthKeys) != 1 || s.AuthKeys[0] != "x-sc-telemetry-passphrase" {
		t.Fatalf("auth keys: %v", s.AuthKeys)
	}
	current.Store(mergeSchema(builtinSchema, s))
	defer current.Store(nil)

	body := requestBody("open-sesame")
	want := append([]byte{0, 0, 0, 0, 13}, fStr(2, "open-sesame")...) // only the passphrase field, not client_name
	if !bytes.Equal(body, want) {
		t.Fatalf("body % x", body)
	}
	if b := requestBody(""); !bytes.Equal(b, []byte{0, 0, 0, 0, 0}) {
		t.Fatalf("empty body % x", b)
	}
	h := authHeaders("open-sesame")
	if h["x-sc-telemetry-passphrase"] != "open-sesame" || h["authorization"] != "Bearer open-sesame" {
		t.Fatalf("headers %v", h)
	}
	if len(authHeaders("")) != 0 {
		t.Fatal("no passphrase, no headers")
	}
	if grpcErr("x", "16", "") != errNeedPassphrase || grpcErr("x", "14", "") == errNeedPassphrase {
		t.Fatal("grpcErr")
	}
}

func TestProfilePassphrase(t *testing.T) {
	dir := t.TempDir()
	prof := filepath.Join(dir, "user", "client", "0", "Profiles", "default")
	_ = os.MkdirAll(prof, 0o755)
	if profilePassphrase(dir) != "" {
		t.Fatal("no profile yet")
	}
	_ = os.WriteFile(filepath.Join(prof, "attributes.xml"), []byte(`<Attributes Version="1">
 <Attr name="GameTelemetryEnabled" value="1"/>
 <Attr name="GameTelemetryPassphrase" value="amber-falcon-drift&amp;co"/>
</Attributes>`), 0o644)
	if p := profilePassphrase(dir); p != "amber-falcon-drift&co" {
		t.Fatalf("got %q", p)
	}
}
