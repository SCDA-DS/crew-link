package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Lines in the exact format of a real Game.log.
const (
	lineComplete = `<2025-12-20T11:25:54.569Z> [Notice] <SHUDEvent_OnNotification> Added notification "Contract Complete: NEW HIRE: Locate Missing Person: " [11] to queue. New queue size: 2, MissionId: [..], ObjectiveId: [] [Team_CoreGameplayFeatures][Missions][Comms]`
	lineAwarded  = `<2026-03-13T13:15:16.843Z> [Notice] <SHUDEvent_OnNotification> Added notification "Awarded 28875 aUEC: " [50] to queue. New queue size: 3, MissionId: [..], ObjectiveId: [] [Team_CoreGameplayFeatures][Missions][Comms]`
	lineBP       = `<2026-07-10T14:32:39.881Z> [Notice] <SHUDEvent_OnNotification> Added notification "Received Blueprint: BR-2 "Purgatory Camo" Shotgun: " [40] to queue. New queue size: 6, MissionId: [..], ObjectiveId: [] [Team_CoreGameplayFeatures][Missions][Comms]`
	lineAccepted = `<2026-11-28T04:00:00.000Z> [Notice] <SHUDEvent_OnNotification> Added notification "Contract Accepted:  Rookie Rank - Direct Medium Cargo Haul: " [3] to queue.`
	lineShared   = `<2026-11-28T04:00:00.000Z> [Notice] <SHUDEvent_OnNotification> Added notification "Contract Shared: ~mission(ReputationRank) Rank - Direct Cargo Haul: " [3] to queue.`
	lineUpdate   = `<2026-11-28T04:00:05.000Z> [Notice] <UpdateNotificationItem> Notification "Contract Complete: NEW HIRE: Locate Missing Person: " [11], Action: Remove`
)

func TestParseContractLines(t *testing.T) {
	cases := []struct {
		line string
		want LogEntry
		ok   bool
	}{
		{lineComplete, LogEntry{Kind: "completed", Title: "NEW HIRE: Locate Missing Person", At: "2025-12-20T11:25:54.569Z"}, true},
		{lineAwarded, LogEntry{Kind: "reward", Title: "aUEC", Amount: "28875", At: "2026-03-13T13:15:16.843Z"}, true},
		{lineBP, LogEntry{Kind: "blueprint", Title: `BR-2 "Purgatory Camo" Shotgun`, At: "2026-07-10T14:32:39.881Z"}, true},
		{lineAccepted, LogEntry{Kind: "accepted", Title: "Rookie Rank - Direct Medium Cargo Haul", At: "2026-11-28T04:00:00.000Z"}, true},
		{lineShared, LogEntry{}, false}, // only results, not shares
		{lineUpdate, LogEntry{}, false}, // the same notification being removed from screen
		{`<2026-11-28T04:00:00.000Z> Added notification "Awarded 1,250 aUEC: " [1]`, LogEntry{}, false}, // not from the notification system
		{`<2026-11-28T04:00:00.000Z> [Notice] <SHUDEvent_OnNotification> Added notification "Awarded 1,250 aUEC: " [1]`, LogEntry{Kind: "reward", Title: "aUEC", Amount: "1250", At: "2026-11-28T04:00:00.000Z"}, true},
	}
	for _, c := range cases {
		got, ok := parseContractLine(c.line)
		if ok != c.ok || got != c.want {
			t.Errorf("%q\n got %+v %v\nwant %+v %v", c.line[:60], got, ok, c.want, c.ok)
		}
	}
}

func TestContractLogIsQueuedAndSent(t *testing.T) {
	fs := &fakeSupa{}
	srv := newFakeServer(t, fs)
	app := newApp(loadConfig(t.TempDir()), &Supa{URL: srv.URL, Key: "k", HTTP: srv.Client()})
	_ = app.cfg.Update(func(c *Config) { c.Token = "tok" })
	for _, l := range []string{lineAccepted, lineComplete, lineAwarded, lineBP, lineShared} {
		app.logw.apply(l + "\n")
	}
	if len(app.logw.Recent()) != 4 {
		t.Fatalf("recent: %v", app.logw.Recent())
	}
	app.flushContracts(context.Background())
	if fs.count("log_game") != 1 {
		t.Fatal("not sent")
	}
	body := fs.lastBody("log_game")
	if es, _ := body["p_entries"].([]any); len(es) != 4 || body["p_token"] != "tok" {
		t.Fatalf("body: %v", body)
	}
	// switched off: dropped, never sent
	_ = app.cfg.Update(func(c *Config) { c.Share.Contracts = false })
	app.logw.apply(lineComplete + "\n")
	app.flushContracts(context.Background())
	if fs.count("log_game") != 1 {
		t.Fatal("sent while switched off")
	}
	// paused: kept for later
	_ = app.cfg.Update(func(c *Config) { c.Share.Contracts, c.Paused = true, true })
	app.logw.apply(lineBP + "\n")
	app.flushContracts(context.Background())
	if fs.count("log_game") != 1 || len(app.logw.TakeEntries()) != 1 {
		t.Fatal("paused entries should wait")
	}
}

func TestImportOldLogs(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "logbackups"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "logbackups", "Game Build(1) 01 Jan 26 (10 00 00).log"), []byte(lineComplete+"\n"+lineAwarded+"\nnoise\n"+lineBP+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "logbackups", "other.log"), []byte(lineAccepted+"\n"), 0o644)
	es, files := oldLogEntries([]GameChannel{{Name: "LIVE", Dir: dir}})
	if files != 2 || len(es) != 4 {
		t.Fatalf("files=%d entries=%v", files, es)
	}
	fs := &fakeSupa{}
	srv := newFakeServer(t, fs)
	app := newApp(loadConfig(t.TempDir()), &Supa{URL: srv.URL, Key: "k", HTTP: srv.Client()})
	if err := app.ImportOldLogs(); err == nil {
		t.Fatal("needs a link first")
	}
	_ = app.cfg.Update(func(c *Config) { c.Token = "tok" })
	app.set(func() { app.chans = []GameChannel{{Name: "LIVE", Dir: dir}} })
	if err := app.ImportOldLogs(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if s := app.State(); s["importing"] == false && s["import_msg"] != "" && s["import_msg"] != "Reading old game logs…" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if msg := app.State()["import_msg"].(string); msg != "Done: read 2 old logs, found 4 contract results, 4 new saved to your contract log." {
		t.Fatal(msg)
	}
}
