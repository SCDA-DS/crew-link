package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// --- a tiny protobuf encoder, only for building test frames
func key(n, t int) []byte { return uvarint(uint64(n<<3 | t)) }
func uvarint(v uint64) []byte {
	var b []byte
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}
func fVarint(n int, v uint64) []byte { return append(key(n, 0), uvarint(v)...) }
func fFloat(n int, v float64) []byte {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, math.Float32bits(float32(v)))
	return append(key(n, 5), b...)
}
func fBytes(n int, parts ...[]byte) []byte {
	body := bytes.Join(parts, nil)
	return append(append(key(n, 2), uvarint(uint64(len(body)))...), body...)
}
func fStr(n int, s string) []byte { return fBytes(n, []byte(s)) }

func sampleFrame(events ...uint64) []byte {
	vitals := fBytes(1, fBytes(1, fFloat(1, 62), fFloat(2, 100)), fBytes(2, fFloat(1, 90), fFloat(2, 100)), fFloat(7, 118.4), fBytes(5, fFloat(1, 36.9), fFloat(2, 40)))
	loc := fBytes(6, fBytes(1, fStr(1, "Stanton"), fStr(2, "Stanton")), fBytes(1, fStr(1, "hurston"), fStr(2, "Hurston")), fVarint(3, 1))
	state := fBytes(2, fVarint(1, 3), fVarint(2, 1), fStr(3, "Pilot seat"), fVarint(4, 15001986), loc, fVarint(8, 2), fStr(9, "CMDR_Dad"))
	actor := fBytes(6, vitals, state)
	vehicle := fBytes(3, fBytes(2, fStr(1, "Cutlass Red"), fStr(3, "Drake Interplanetary"), fVarint(4, 1), fBytes(10, fFloat(1, 0.75)), fFloat(11, 0.5),
		fBytes(13, fVarint(1, 4), fBytes(4, fStr(2, "Lorville")), fFloat(5, 42))))
	var ev []byte
	for _, e := range events {
		ev = append(ev, fBytes(1, fVarint(1, e))...)
	}
	out := bytes.Join([][]byte{fBytes(1, fVarint(1, 7)), vehicle, actor, fBytes(9, fVarint(1, 3))}, nil)
	if len(ev) > 0 {
		out = append(out, fBytes(5, ev)...)
	}
	return out
}

func TestDecodeFrame(t *testing.T) {
	fr, err := decodeFrame(sampleFrame(6))
	if err != nil {
		t.Fatal(err)
	}
	if fr.Sequence != 7 || fr.GameState != "in_game" {
		t.Fatalf("header/game: %+v", fr)
	}
	if fr.Vitals.Health.Current != 62 || math.Abs(fr.Vitals.HeartRate-118.4) > 0.01 {
		t.Fatalf("vitals: %+v", fr.Vitals)
	}
	s := fr.State
	if s.PlayerName != "CMDR_Dad" || s.Locomotion != "seated" || s.CrewRole != "pilot" || s.UECBalance != 15001986 || !s.Armistice {
		t.Fatalf("state: %+v", s)
	}
	if strings.Join(s.Location, "/") != "Stanton/Hurston" {
		t.Fatalf("location: %v", s.Location)
	}
	v := fr.Vehicle
	if v.Name != "Cutlass Red" || *v.Health != 0.5 || *v.Shields != 0.75 || v.Quantum.State != "traveling" || v.Quantum.Destination != "Lorville" {
		t.Fatalf("vehicle: %+v %+v", v, v.Quantum)
	}
	if len(fr.Events) != 1 || fr.Events[0] != "downed" {
		t.Fatalf("events: %v", fr.Events)
	}
	if _, err := decodeFrame([]byte{0x0a, 0x05, 1}); err == nil {
		t.Fatal("truncated frame should fail")
	}
}

func TestPayloadRespectsSwitchesAndNeverSendsBalance(t *testing.T) {
	tr := newTracker()
	fr, _ := decodeFrame(sampleFrame())
	now := time.Now()
	tr.Apply(fr, now)
	p := tr.Payload(defaultShare(), now)
	b, _ := json.Marshal(p)
	js := string(b)
	for _, want := range []string{`"player_name":"CMDR_Dad"`, `"heart_rate":118.4`, `"health_pct":62`, `"name":"Cutlass Red"`, `"hull_pct":50`, `"shields_pct":75`, `"life":"alive"`, `"Hurston"`, `"destination":"Lorville"`} {
		if !strings.Contains(js, want) {
			t.Errorf("payload missing %s: %s", want, js)
		}
	}
	for _, never := range []string{"15001986", "uec", "crimestat", "contract"} {
		if strings.Contains(strings.ToLower(js), never) {
			t.Errorf("payload must not contain %s by default: %s", never, js)
		}
	}
	off := tr.Payload(ShareGroups{Status: true}, now)
	if _, ok := off["vitals"]; ok {
		t.Error("vitals sent while switched off")
	}
	if _, ok := off["location"]; ok {
		t.Error("location sent while switched off")
	}
	if _, ok := off["ship"]; ok {
		t.Error("ship sent while switched off")
	}
	cs := tr.Payload(ShareGroups{CrimeStat: true}, now)
	if cs["crimestat"] != uint64(2) {
		t.Errorf("crimestat when on: %v", cs["crimestat"])
	}
}

func TestLifeStateFromEvents(t *testing.T) {
	tr := newTracker()
	now := time.Now()
	f, _ := decodeFrame(sampleFrame())
	tr.Apply(f, now)
	f, _ = decodeFrame(sampleFrame(6)) // downed at 62 health
	tr.Apply(f, now)
	if p := tr.Payload(defaultShare(), now); p["life"] != "downed" {
		t.Fatalf("want downed, got %v", p["life"])
	}
	// revived: health climbs
	tr.Apply(&Frame{HasActor: true, Vitals: &Vitals{Health: &Gauge{Current: 80, Max: 100}}}, now)
	if p := tr.Payload(defaultShare(), now); p["life"] != "alive" {
		t.Fatalf("want alive after revive, got %v", p["life"])
	}
	tr.SetMedic(true, now)
	tr.Apply(&Frame{Events: []string{"dead"}}, now)
	p := tr.Payload(defaultShare(), now)
	if p["life"] != "dead" || p["need_medic"] != false {
		t.Fatalf("dead clears medic: %v", p)
	}
	ev := tr.TakeEvents(defaultShare())
	kinds := []string{}
	for _, e := range ev {
		kinds = append(kinds, e.Kind)
	}
	if strings.Join(kinds, ",") != "downed,need_medic,dead" {
		t.Fatalf("events: %v", kinds)
	}
	if len(tr.TakeEvents(defaultShare())) != 0 {
		t.Fatal("events should only be sent once")
	}
}

func TestShipDropsWhenYouLeave(t *testing.T) {
	tr := newTracker()
	now := time.Now()
	f, _ := decodeFrame(sampleFrame())
	tr.Apply(f, now)
	tr.Apply(&Frame{HasActor: true}, now.Add(time.Second))
	if _, ok := tr.Payload(defaultShare(), now)["ship"]; !ok {
		t.Fatal("ship should survive a partial frame")
	}
	tr.Apply(&Frame{HasActor: true}, now.Add(5*time.Second))
	if _, ok := tr.Payload(defaultShare(), now)["ship"]; ok {
		t.Fatal("ship should drop after 3s missing")
	}
}

func TestGRPCFraming(t *testing.T) {
	var body bytes.Buffer
	for _, m := range [][]byte{sampleFrame(), {}, sampleFrame(1)} {
		h := make([]byte, 5)
		binary.BigEndian.PutUint32(h[1:], uint32(len(m)))
		body.Write(h)
		body.Write(m)
	}
	n := 0
	err := readGRPCMessages(&body, func(b []byte) { n++ }, func() error { return io.EOF })
	if err != io.EOF || n != 3 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestGameLogAndUserCfg(t *testing.T) {
	dir := t.TempDir()
	log := "<2026-11-28T10:00:00.000Z> FileVersion: 4.10.3.13165946\n[User CFG ] server.game.telemetry.enabled=true\n<GameTelemetry> Local services server is running on 127.0.0.1:2942\n"
	_ = os.WriteFile(filepath.Join(dir, "Game.log"), []byte(log), 0o644)
	info := readGameLog(dir)
	if info.Port != 2942 || info.Version != "4.10.3.13165946" || !info.TelemetryOn {
		t.Fatalf("log info: %+v", info)
	}
	_ = os.WriteFile(filepath.Join(dir, "user.cfg"), []byte("r_displayInfo = 0"), 0o644)
	if userCfgHasTelemetry(dir) {
		t.Fatal("not yet on")
	}
	done, err := enableTelemetry([]GameChannel{{Name: "LIVE", Dir: dir}})
	if err != nil || len(done) == 0 {
		t.Fatal(done, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "user.cfg"))
	want := "r_displayInfo = 0\r\n;; Crew Link: local telemetry API (127.0.0.1) - remove these lines to turn it off\r\ngrpc.client.server.enabled=1\r\nserver.game.telemetry.enabled=1\r\n"
	if string(b) != want || !userCfgHasTelemetry(dir) {
		t.Fatalf("user.cfg: %q", b)
	}
	// running it again doesn't add more lines
	_, _ = enableTelemetry([]GameChannel{{Name: "LIVE", Dir: dir}})
	if b2, _ := os.ReadFile(filepath.Join(dir, "user.cfg")); string(b2) != string(b) {
		t.Fatal("duplicate line")
	}
	// a user.cfg that already has both switches (like the one on Dave's PC) is left alone
	both := ";; Local telemetry API (127.0.0.1:2942) - delete this file to disable\r\n;; 4.10 LIVE switch:\r\ngrpc.client.server.enabled=1\r\n;; 5.0+ switch:\r\nserver.game.telemetry.enabled=1\r\n"
	_ = os.WriteFile(filepath.Join(dir, "user.cfg"), []byte(both), 0o644)
	if d, _ := enableTelemetry([]GameChannel{{Name: "LIVE", Dir: dir}}); !strings.Contains(d[0], "already") {
		t.Fatal(d)
	}
	// 4.10 log announces the port differently
	_ = os.WriteFile(filepath.Join(dir, "Game.log"), []byte("<2026-11-28T03:57:46.851Z> FileVersion: 4.10.201.48085\n<2026-11-28T03:57:56.555Z>    [sc.game.telemetry.v1.GameTelemetryService]: 127.0.0.1:2942 [Insecure]\n"), 0o644)
	if li := readGameLog(dir); li.Port != 2942 || li.Version != "4.10.201.48085" {
		t.Fatalf("4.10 log: %+v", li)
	}
	// channel detection via override
	_ = os.MkdirAll(filepath.Join(dir, "Bin64"), 0o755)
	if chs := findChannels(dir); len(chs) != 1 || chs[0].Dir != dir {
		t.Fatalf("channels: %v", chs)
	}
}

// fakeSupa records RPC calls and plays the server's part of linking.
type fakeSupa struct {
	mu       sync.Mutex
	calls    []string
	bodies   []map[string]any
	approved bool
	unlinked bool
}

func (f *fakeSupa) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn := strings.TrimPrefix(r.URL.Path, "/rest/v1/rpc/")
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.calls = append(f.calls, fn)
	f.bodies = append(f.bodies, body)
	if (r.Header.Get("Content-Profile") != "crew" && r.Header.Get("Content-Profile") != "cargo") || r.Header.Get("apikey") == "" {
		w.WriteHeader(400)
		return
	}
	switch fn {
	case "start_link", "go_offline":
		_, _ = w.Write([]byte("null"))
	case "poll_link":
		if f.approved {
			_, _ = w.Write([]byte(`[{"state":"approved","display_name":"Dave","share_org_name":"Medical Corp"}]`))
		} else {
			_, _ = w.Write([]byte(`[{"state":"pending"}]`))
		}
	case "log_game":
		if r.Header.Get("Content-Profile") != "cargo" {
			w.WriteHeader(400)
			return
		}
		es, _ := body["p_entries"].([]any)
		_, _ = w.Write([]byte(strconv.Itoa(len(es))))
	case "report":
		if f.unlinked {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"code":"28000","message":"This PC isn't linked any more"}`))
			return
		}
		_, _ = w.Write([]byte(`[{"linked_to":"Dave","share_org_name":"Medical Corp"}]`))
	}
}

func (f *fakeSupa) lastBody(fn string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.calls) - 1; i >= 0; i-- {
		if f.calls[i] == fn {
			return f.bodies[i]
		}
	}
	return nil
}

func newFakeServer(t *testing.T, fs *fakeSupa) *httptest.Server {
	srv := httptest.NewServer(fs)
	t.Cleanup(srv.Close)
	return srv
}

func (f *fakeSupa) count(fn string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == fn {
			n++
		}
	}
	return n
}

func TestLinkReportAndUnlinkFlow(t *testing.T) {
	fs := &fakeSupa{}
	srv := httptest.NewServer(fs)
	defer srv.Close()
	app := newApp(loadConfig(t.TempDir()), &Supa{URL: srv.URL, Key: "k", HTTP: srv.Client()})
	opened := ""
	app.openURL = func(u string) { opened = u }

	ls, err := app.StartLink()
	if err != nil {
		t.Fatal(err)
	}
	if len(ls.Code) != 8 || !strings.HasSuffix(opened, "/#link="+ls.Code) {
		t.Fatalf("code %q opened %q", ls.Code, opened)
	}
	// the server only ever sees the token's hash
	start := fs.bodies[0]
	if h, _ := start["p_secret_hash"].(string); len(h) != 64 || h == ls.token {
		t.Fatalf("hash: %v", start)
	}
	fs.mu.Lock()
	fs.approved = true
	fs.mu.Unlock()
	deadline := time.Now().Add(6 * time.Second)
	for app.cfg.Get().Token == "" && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if c := app.cfg.Get(); c.Token != ls.token || c.LinkedTo != "Dave" || c.ShareOrg != "Medical Corp" {
		t.Fatalf("config after approval: %+v", c)
	}

	// in game → reports go out
	f, _ := decodeFrame(sampleFrame())
	app.tr.Apply(f, time.Now())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { app.sendLoop(ctx); close(done) }()
	for fs.count("report") == 0 && time.Now().Before(deadline.Add(3*time.Second)) {
		time.Sleep(100 * time.Millisecond)
	}
	if fs.count("report") == 0 {
		t.Fatal("no report sent")
	}
	cancel()
	<-done
	if fs.count("go_offline") != 1 {
		t.Fatal("should go offline when closing")
	}

	// server says the PC was unlinked → token forgotten
	fs.mu.Lock()
	fs.unlinked = true
	fs.mu.Unlock()
	app.tr.Apply(f, time.Now())
	ctx2, cancel2 := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel2()
	app.sendLoop(ctx2)
	if app.cfg.Get().Token != "" {
		t.Fatal("token should be cleared after unlink")
	}
}

func TestLocalPageRejectsOtherSites(t *testing.T) {
	app := newApp(loadConfig(t.TempDir()), newSupa())
	h := app.handler()
	try := func(origin, hdr string) int {
		req := httptest.NewRequest("POST", "/api/pause", strings.NewReader(`{"Paused":true}`))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if hdr != "" {
			req.Header.Set("X-CrewLink", hdr)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code
	}
	if c := try("https://evil.example", "1"); c != 403 {
		t.Fatalf("other origin: %d", c)
	}
	if c := try("", ""); c != 403 {
		t.Fatalf("missing header: %d", c)
	}
	if c := try("http://127.0.0.1:47911", "1"); c != 200 || !app.cfg.Get().Paused {
		t.Fatalf("own page: %d", c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/state", nil))
	if !strings.Contains(w.Body.String(), `"conn":"searching"`) {
		t.Fatal(w.Body.String())
	}
}

// A fake game telemetry server speaking gRPC over plain HTTP/2, like the game on 127.0.0.1.
func TestStreamTelemetryOverH2C(t *testing.T) {
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 || r.URL.Path != streamPath || r.Header.Get("Content-Type") != "application/grpc" {
			http.Error(w, "bad", 400)
			return
		}
		w.Header().Set("Content-Type", "application/grpc")
		w.Header().Set("Trailer", "Grpc-Status")
		for i := 0; i < 3; i++ {
			m := sampleFrame()
			h := make([]byte, 5)
			binary.BigEndian.PutUint32(h[1:], uint32(len(m)))
			_, _ = w.Write(append(h, m...))
			w.(http.Flusher).Flush()
		}
		w.Header().Set("Grpc-Status", "0")
	}))
	srv.Config.Protocols = &p
	srv.Start()
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	n := 0
	err := streamTelemetry(context.Background(), newH2CClient(), port, "", func(b []byte) {
		if fr, err := decodeFrame(b); err == nil && fr.State.PlayerName == "CMDR_Dad" {
			n++
		}
	})
	if err != io.EOF || n != 3 {
		t.Fatalf("frames=%d err=%v", n, err)
	}
	if !portOpen(port) {
		t.Fatal("portOpen")
	}
}

func TestGameLogFacts(t *testing.T) {
	var w logWatcher
	for _, l := range []string{
		`<2026-11-28T03:58:09.640Z> [Notice] <Expect Incoming Connection> session=db8a node_id=00000000 nickname="CMDR_Test" playerGEID=1 [Team_Network][Network][Gateway]`,
		`<2026-11-28T03:59:12.280Z> [Notice] <SHUDEvent_OnNotification> Added notification "Entering Armistice Zone - Combat Prohibited: " [0] to queue.`,
		`<2026-11-28T03:59:35.460Z> [Notice] <SHUDEvent_OnNotification> Added notification "Entered Rough & Ready Jurisdiction: " [1] to queue.`,
		`<2026-11-28T03:59:36.320Z> [Notice] <RequestLocationInventory> Player[CMDR_Test] requested inventory for Location[RR_P2_L4]`,
		`<2026-11-28T04:00:00.000Z> some other line with nickname="Someone_Else" in it`,
	} {
		w.apply(l + "\n")
	}
	f := w.Facts()
	if f.Handle != "CMDR_Test" || f.Jurisdiction != "Rough & Ready" || !f.Armistice {
		t.Fatalf("facts: %+v", f)
	}
	w.apply(`<x> [Notice] <SHUDEvent_OnNotification> Added notification "Leaving Armistice Zone - Combat Permitted: " [2]` + "\n")
	if w.Facts().Armistice {
		t.Fatal("left armistice")
	}

	// 4.10 telemetry: actor only. Name and location come from the log.
	tr := newTracker()
	tr.Apply(&Frame{HasActor: true, Vitals: &Vitals{Health: &Gauge{Current: 97.8, Max: 100}, HeartRate: 59.9}, State: &ActorState{Locomotion: "seated", SeatName: "RSI_Galaxy_CoPilot_SeatDashboard_9320792", UECBalance: 889189}}, time.Now())
	tr.SetLogFacts(w.Facts())
	p := tr.Payload(defaultShare(), time.Now())
	b, _ := json.Marshal(p)
	js := string(b)
	for _, want := range []string{`"player_name":"CMDR_Test"`, `"jurisdiction":"Rough \u0026 Ready"`, `"heart_rate":59.9`, `"locomotion":"seated"`} {
		if !strings.Contains(js, want) {
			t.Errorf("missing %s in %s", want, js)
		}
	}
	if strings.Contains(js, "889189") {
		t.Fatal("balance leaked")
	}
}

func TestFollowGameLog(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "Game.log")
	_ = os.WriteFile(p, []byte(`<a> <Expect Incoming Connection> nickname="CMDR_One" x`+"\n"), 0o644)
	var w logWatcher
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go w.follow(ctx, func() string { return p })
	wait := func(cond func(LogFacts) bool) bool {
		for i := 0; i < 40; i++ {
			if cond(w.Facts()) {
				return true
			}
			time.Sleep(100 * time.Millisecond)
		}
		return false
	}
	if !wait(func(f LogFacts) bool { return f.Handle == "CMDR_One" }) {
		t.Fatal("handle not read")
	}
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString(`<b> <SHUDEvent_OnNotification> Added notification "Entered Area18 Jurisdiction: " [1]` + "\n")
	_ = f.Close()
	if !wait(func(f LogFacts) bool { return f.Jurisdiction == "Area18" }) {
		t.Fatal("appended line not read")
	}
	// game restarts: new, shorter log
	_ = os.WriteFile(p, []byte(`<c> <Expect Incoming Connection> nickname="CMDR_Two" x`+"\n"), 0o644)
	if !wait(func(f LogFacts) bool { return f.Handle == "CMDR_Two" && f.Jurisdiction == "" }) {
		t.Fatalf("restart not noticed: %+v", w.Facts())
	}
}

func TestStreamRefusedWithoutPassphrase(t *testing.T) {
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/grpc")
		if r.Header.Get("authorization") != "Bearer abc" {
			w.Header().Set("Grpc-Status", "16")
			w.Header().Set("Grpc-Message", "bad passphrase")
			return
		}
		w.Header().Set("Trailer", "Grpc-Status")
		w.Header().Set("Grpc-Status", "0")
	}))
	srv.Config.Protocols = &p
	srv.Start()
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	if err := streamTelemetry(context.Background(), newH2CClient(), port, "", func([]byte) {}); err != errNeedPassphrase {
		t.Fatalf("want errNeedPassphrase, got %v", err)
	}
	if err := streamTelemetry(context.Background(), newH2CClient(), port, "abc", func([]byte) {}); err != io.EOF {
		t.Fatalf("with passphrase: %v", err)
	}
}

// SDK 5.0: tracked-contract details arrive only when the revision changes; later frames repeat just the revision.
func TestContractKeptUntilRevisionChanges(t *testing.T) {
	tr, now := newTracker(), time.Now()
	full := &Frame{State: &ActorState{Contract: &Contract{Revision: 3, HasDetails: true, Title: "Data Heist", Done: 1, Total: 4}}}
	tr.Apply(full, now)
	tr.Apply(&Frame{State: &ActorState{Contract: &Contract{Revision: 3}}}, now)
	c, _ := tr.Payload(ShareGroups{Contract: true}, now)["contract"].(map[string]any)
	if c == nil || c["title"] != "Data Heist" {
		t.Fatalf("details lost on a revision-only frame: %v", c)
	}
	tr.Apply(&Frame{State: &ActorState{Contract: &Contract{Revision: 4}}}, now) // new revision, details not yet here
	if tr.Payload(ShareGroups{Contract: true}, now)["contract"] != nil {
		t.Fatal("stale details shown for a newer revision")
	}
	tr.Apply(&Frame{State: &ActorState{}}, now) // no tracked contract any more
	if tr.Payload(ShareGroups{Contract: true}, now)["contract"] != nil {
		t.Fatal("contract kept after it was untracked")
	}
}

// The respawn event can be missed: living vitals a little after a death mean the player respawned.
func TestRespawnWithoutEvent(t *testing.T) {
	tr, t0 := newTracker(), time.Now()
	g := func(v float64) *Vitals { return &Vitals{Health: &Gauge{Current: v, Max: 100}} }
	tr.Apply(&Frame{Vitals: g(80)}, t0)
	tr.Apply(&Frame{Vitals: g(0), Events: []string{"dead"}}, t0.Add(time.Second))
	tr.Apply(&Frame{Vitals: g(0)}, t0.Add(4*time.Second)) // still dead
	if tr.Payload(defaultShare(), t0)["life"] != "dead" {
		t.Fatal("should still be dead")
	}
	tr.Apply(&Frame{Vitals: g(100)}, t0.Add(40*time.Second)) // in a med bed, no respawn event
	if l := tr.Payload(defaultShare(), t0)["life"]; l != "alive" {
		t.Fatalf("after respawn: %v", l)
	}
}
