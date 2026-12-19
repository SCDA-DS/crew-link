package main

import (
	"encoding/binary"
	"math"
	"testing"
)

func fDouble(n int, v float64) []byte {
	b := binary.AppendUvarint(nil, uint64(n)<<3|1)
	return binary.LittleEndian.AppendUint64(b, math.Float64bits(v))
}

func TestDecodeDashboard(t *testing.T) {
	inst := fBytes(3, fFloat(1, 212.5), fFloat(2, 0.8), fFloat(3, 0.5), fBytes(4, fFloat(1, 1.2), fFloat(2, 9)),
		fBytes(5, fVarint(1, 1), fFloat(3, 0.4)), fFloat(7, 35), fFloat(10, 271))
	flight := fBytes(8, fBytes(1, fVarint(2, 1)), fBytes(2, fBytes(1, avail(true, true))), inst)
	packed := []byte{}
	for _, x := range []float32{1, 0.5, 0.25, 1} {
		packed = binary.LittleEndian.AppendUint32(packed, math.Float32bits(x))
	}
	qt := fBytes(13, fVarint(1, 4), fBytes(4, fStr(2, "Hurston")), fFloat(5, 80), fDouble(6, 1.234e9))
	vs := fBytes(2, fStr(1, "Cutlass Black"), fStr(3, "Drake"), fVarint(4, 1), flight,
		fBytes(7, fVarint(9, 6)), fBytes(10, fFloat(1, 0.75), fBytes(2, packed)), fFloat(11, 0.9),
		fBytes(12, fVarint(1, 2), fVarint(2, 1)), qt)
	weapons := fBytes(4, fStr(3, "Guns"), fBytes(4, fStr(1, "Panther"), fVarint(2, 1), fVarint(3, 1)),
		fBytes(5, fVarint(1, 1), fVarint(2, 6)))
	v, w := decodeDashboard(append(fBytes(3, vs), weapons...))
	if v == nil || w == nil {
		t.Fatal("missing")
	}
	in := v["flight"].(map[string]any)["instruments"].(map[string]any)
	if in["speed"] != 212.5 || in["heading"] != 271.0 || in["g_meter"].(map[string]any)["max"] != 9.0 || in["altitude"] != nil {
		t.Fatalf("instruments %v", in)
	}
	if in["boost"].(map[string]any)["engaged"] != true || in["vertical_speed_indicator"] != 0.0 {
		t.Fatalf("boost/defaults %v", in)
	}
	if v["name"] != "Cutlass Black" || v["type"] != "spaceship" || v["health"] != 0.9 {
		t.Fatalf("vehicle %v", v)
	}
	if v["annunciators"].(map[string]any)["hit"] != "major_on" || v["annunciators"].(map[string]any)["pwr"] != "" {
		t.Fatalf("annunciators %v", v["annunciators"])
	}
	if f := v["shields"].(map[string]any)["faces"].([]any); len(f) != 4 || f[2] != 0.25 {
		t.Fatalf("faces %v", f)
	}
	if m := v["master_mode"].(map[string]any); m["mode"] != "scm" || m["spooled"] != true {
		t.Fatalf("master %v", m)
	}
	q := v["quantum_travel"].(map[string]any)
	if q["state"] != "traveling" || q["destination"].(map[string]any)["display_name"] != "Hurston" || q["remaining_distance_m"] != 1.234e9 {
		t.Fatalf("qt %v", q)
	}
	if v["flight"].(map[string]any)["state"].(map[string]any)["gear"] != "retracted" {
		t.Fatal("gear")
	}
	ws := w["weapons"].([]any)
	if len(ws) != 1 || ws[0].(map[string]any)["ready_to_fire"] != true || w["preset_name"] != "Guns" {
		t.Fatalf("weapons %v", w)
	}
	if cm := w["countermeasures"].([]any); cm[0].(map[string]any)["amount"] != 6.0 || cm[0].(map[string]any)["type"] != "decoy" {
		t.Fatalf("cm %v", cm)
	}
	// on foot: no ship
	if v, _ := decodeDashboard(fBytes(6, nil)); v != nil {
		t.Fatal("ship on foot")
	}
}
