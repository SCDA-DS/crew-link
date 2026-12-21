package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const version = "0.12.0"

type linkState struct {
	Code    string    `json:"code"`
	Expires time.Time `json:"expires"`
	State   string    `json:"state"` // pending, expired, error
	Error   string    `json:"error,omitempty"`
	token   string
	cancel  context.CancelFunc
}

type App struct {
	cfg  *ConfigStore
	supa *Supa
	tr   *Tracker
	web  string // Crew Link web tool, for the link page

	mu         sync.Mutex
	conn       string // searching, no_game, telemetry_off, waiting, connected
	connErr    string
	port       int
	chans      []GameChannel
	logInfo    LogInfo
	logChannel string
	lastSent   map[string]any
	lastSentAt time.Time
	sendErr    string
	sends      uint64
	online     bool // we have live status on the server
	link       *linkState
	quit       chan struct{}
	openURL    func(string)
	logw       logWatcher
	quitOnce   sync.Once
	schemaKey  string
	schemaErr  string
	logSaved   int    // contract log entries saved this session
	importMsg  string // status of "import old logs"
	importing  bool
	update     updateState
	remote     *remoteHub
	acts       *actionBook
	dash       dashBook
	ins        *insights
	eleven     *elevenState
	actsClient *http.Client
}

// flushContracts saves queued contract results to your own contract log.
func (a *App) flushContracts(ctx context.Context) {
	cfg := a.cfg.Get()
	entries := a.logw.TakeEntries()
	if len(entries) == 0 {
		return
	}
	if !cfg.Share.Contracts {
		return // switched off: dropped, never sent
	}
	if cfg.Token == "" || cfg.Paused {
		a.logw.PutBack(entries)
		return
	}
	for i := 0; i < len(entries); i += 300 {
		end := min(i+300, len(entries))
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		n, err := a.supa.LogGame(cctx, cfg.Token, entries[i:end])
		cancel()
		if err != nil {
			a.logw.PutBack(entries[i:])
			a.set(func() { a.sendErr = "Contract log: " + err.Error() })
			return
		}
		a.set(func() { a.logSaved += n })
	}
}

// ImportOldLogs reads the game's backed-up logs and saves past contract results (duplicates are ignored by the server).
func (a *App) ImportOldLogs() error {
	cfg := a.cfg.Get()
	if cfg.Token == "" {
		return errors.New("link this PC first")
	}
	a.mu.Lock()
	if a.importing {
		a.mu.Unlock()
		return errors.New("already importing")
	}
	a.importing, a.importMsg = true, "Reading old game logs…"
	chs := append([]GameChannel(nil), a.chans...)
	a.mu.Unlock()
	go func() {
		defer a.set(func() { a.importing = false })
		entries, files := oldLogEntries(chs)
		saved := 0
		for i := 0; i < len(entries); i += 300 {
			end := min(i+300, len(entries))
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			n, err := a.supa.LogGame(ctx, cfg.Token, entries[i:end])
			cancel()
			if err != nil {
				a.set(func() { a.importMsg = fmt.Sprintf("Stopped after %d: %s", saved, err.Error()) })
				return
			}
			saved += n
			a.set(func() { a.importMsg = fmt.Sprintf("Saving… %d of %d", end, len(entries)) })
		}
		a.set(func() {
			a.importMsg = fmt.Sprintf("Done: read %d old logs, found %d contract results, %d new saved to your contract log.", files, len(entries), saved)
		})
	}()
	return nil
}

// refreshSchema reads the telemetry schema from the newest StarCitizen.exe (cached), so a patch that renumbers fields
// doesn't break Crew Link. Falls back to the built-in schema.
func (a *App) refreshSchema(chs []GameChannel) {
	key := ""
	for _, c := range chs {
		if st, err := os.Stat(filepath.Join(c.Dir, "Bin64", "StarCitizen.exe")); err == nil {
			key += fmt.Sprintf("%s:%d:%d;", c.Dir, st.Size(), st.ModTime().Unix())
		}
	}
	a.mu.Lock()
	same := key == a.schemaKey
	a.schemaKey = key
	a.mu.Unlock()
	if same || key == "" {
		return
	}
	s, err := loadSchema(chs, configDirFor(a.cfg))
	a.set(func() {
		if err != nil {
			a.schemaErr = err.Error()
		} else {
			a.schemaErr = ""
		}
	})
	if err == nil {
		current.Store(s)
	}
}

// Quit closes Crew Link (from the page or the tray menu).
func (a *App) Quit() { a.quitOnce.Do(func() { close(a.quit) }) }

// logLoop keeps the Game.log facts (handle, jurisdiction, armistice) flowing into the tracker.
func (a *App) logLoop(ctx context.Context) {
	go a.logw.follow(ctx, func() string {
		a.mu.Lock()
		defer a.mu.Unlock()
		return newestGameLog(a.chans)
	})
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.tr.SetLogFacts(a.logw.Facts())
		}
	}
}

func newApp(cfg *ConfigStore, supa *Supa) *App {
	a := &App{cfg: cfg, supa: supa, tr: newTracker(), remote: &remoteHub{}, acts: newActionBook(), actsClient: newH2CClient(), web: defaultWebURL, conn: "searching", quit: make(chan struct{}), openURL: openBrowser}
	a.ins = newInsights(configDirFor(cfg))
	a.eleven = newEleven()
	a.tr.onEvent = func(kind string, at time.Time) { a.ins.onEvent(kind, at) }
	a.logw.onEntry = func(e LogEntry) { a.ins.onLog(e, time.Now()) }
	return a
}

func (a *App) alertRules() AlertRules {
	if r := a.cfg.Get().Alerts; r != nil {
		return *r
	}
	return defaultAlertRules()
}

// insightsLoop updates alerts, the performance history and session stats twice a second.
func (a *App) insightsLoop(ctx context.Context) {
	for ctx.Err() == nil {
		now := time.Now()
		snap := a.tr.insightSnap(now)
		if snap.live {
			a.dash.mu.Lock()
			frame, at := append([]byte(nil), a.dash.frame...), a.dash.at
			a.dash.mu.Unlock()
			if frame != nil && now.Sub(at) < 2*time.Second {
				snap.perf = perfFromGame(decodeGame(frame), now)
				if snap.perf != nil && snap.perf.Shard != "" {
					a.tr.SetShard(snap.perf.Shard)
				}
			}
		}
		a.ins.tick(now, snap, a.alertRules())
		sleep(ctx, 500*time.Millisecond)
	}
}

// Insights is what /api/insights returns (alerts, performance, sessions). Local only.
func (a *App) Insights() map[string]any {
	cur, past := a.ins.Sessions()
	if len(past) > 30 {
		past = past[:30]
	}
	perf := a.ins.Perf()
	return map[string]any{"alerts": a.ins.Alerts(), "rules": a.alertRules(), "perf": perf, "shard": a.ins.Shard(),
		"session": cur, "sessions": past, "now": time.Now().UnixMilli()}
}

func (a *App) set(fn func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	fn()
}

// refreshGame finds installed channels and reads their newest Game.log.
func (a *App) refreshGame() {
	chs := findChannels(a.cfg.Get().GameDir)
	var best LogInfo
	var bestName string
	var bestTime time.Time
	for _, c := range chs {
		st, err := os.Stat(filepath.Join(c.Dir, "Game.log"))
		if err != nil || !st.ModTime().After(bestTime) {
			continue
		}
		bestTime, bestName, best = st.ModTime(), c.Name, readGameLog(c.Dir)
	}
	a.set(func() { a.chans, a.logInfo, a.logChannel = chs, best, bestName })
	go a.refreshSchema(chs)
}

// passphrase is the one pasted into Crew Link, else the one the game saved in the profile of the channel being played
// (the channel with the newest Game.log), else any channel's.
func (a *App) passphrase() (pass, source string) {
	if p := a.cfg.Get().Passphrase; p != "" {
		return p, "saved"
	}
	a.mu.Lock()
	chs, cur := append([]GameChannel(nil), a.chans...), a.logChannel
	a.mu.Unlock()
	sort.SliceStable(chs, func(i, j int) bool { return chs[i].Name == cur && chs[j].Name != cur })
	for _, c := range chs {
		if p := profilePassphrase(c.Dir); p != "" {
			return p, "profile:" + c.Name
		}
	}
	return "", ""
}

func (a *App) portsToTry() []int {
	a.mu.Lock()
	logPort := a.logInfo.Port
	a.mu.Unlock()
	seen := map[int]bool{}
	var out []int
	for _, p := range []int{a.cfg.Get().Port, logPort, 2942, 50051} {
		if p > 0 && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// telemetryLoop keeps a stream open to the game whenever it's running.
func (a *App) telemetryLoop(ctx context.Context) {
	client := newH2CClient()
	lastScan := time.Time{}
	for ctx.Err() == nil {
		if time.Since(lastScan) > 20*time.Second {
			a.refreshGame()
			lastScan = time.Now()
		}
		port := 0
		for _, p := range a.portsToTry() {
			if portOpen(p) {
				port = p
				break
			}
		}
		if port == 0 {
			a.set(func() {
				a.port = 0
				switch {
				case len(a.chans) == 0 && a.cfg.Get().GameDir == "":
					a.conn = "no_game"
				case gameRunning():
					a.conn = "telemetry_off"
				default:
					a.conn = "searching"
				}
			})
			sleep(ctx, 3*time.Second)
			continue
		}
		a.set(func() { a.port, a.conn, a.connErr = port, "waiting", "" })
		pass, _ := a.passphrase()
		err := streamTelemetry(ctx, client, port, pass, func(msg []byte) {
			fr, err := decodeFrame(msg)
			if err != nil {
				return
			}
			now := time.Now()
			a.tr.Apply(fr, now)
			a.acts.setFrame(msg, now)
			a.dash.set(msg, now)
			a.set(func() { a.conn = "connected" })
		})
		if ctx.Err() != nil {
			return
		}
		a.set(func() {
			a.conn = "waiting"
			if errors.Is(err, errNeedPassphrase) {
				a.conn = "need_passphrase"
			}
			if err != nil && !errors.Is(err, context.Canceled) {
				a.connErr = err.Error()
			}
		})
		if errors.Is(err, errNeedPassphrase) {
			sleep(ctx, 5*time.Second)
		}
		sleep(ctx, 2*time.Second)
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// sendLoop reports about once a second while you're in game, linked and not paused.
func (a *App) sendLoop(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	var lastJSON string
	for {
		select {
		case <-ctx.Done():
			a.goOffline()
			return
		case <-t.C:
		}
		cfg := a.cfg.Get()
		_, lastFrame, _, _ := a.tr.Snapshot()
		live := !lastFrame.IsZero() && time.Since(lastFrame) < 10*time.Second
		payload := a.tr.Payload(cfg.Share, time.Now())
		a.set(func() { a.lastSent = payload })
		if !live {
			a.flushContracts(ctx)
		}
		if cfg.Token == "" || cfg.Paused || !live {
			if a.isOnline() && (cfg.Token == "" || cfg.Paused || time.Since(lastFrame) > 20*time.Second) {
				a.goOffline()
			}
			a.tr.TakeEvents(cfg.Share) // don't send stale events later
			continue
		}
		a.flushContracts(ctx)
		events := a.tr.TakeEvents(cfg.Share)
		b, _ := json.Marshal(payload)
		if string(b) == lastJSON && len(events) == 0 && time.Since(a.sentAt()) < 10*time.Second {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		res, err := a.supa.Report(cctx, cfg.Token, payload, events)
		cancel()
		if errors.Is(err, ErrUnlinked) {
			_ = a.cfg.Update(func(c *Config) { c.Token, c.LinkedTo, c.ShareOrg = "", "", "" })
			a.set(func() { a.sendErr, a.online = "This PC was unlinked from Crew Link. Link it again to share.", false })
			continue
		}
		if err != nil {
			a.set(func() { a.sendErr = err.Error() })
			continue
		}
		lastJSON = string(b)
		if res.LinkedTo != cfg.LinkedTo || res.ShareOrgName != cfg.ShareOrg {
			_ = a.cfg.Update(func(c *Config) { c.LinkedTo, c.ShareOrg = res.LinkedTo, res.ShareOrgName })
		}
		a.set(func() { a.sendErr, a.lastSentAt, a.online = "", time.Now(), true; a.sends++ })
	}
}

func (a *App) sentAt() time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lastSentAt
}

func (a *App) isOnline() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.online
}

func (a *App) goOffline() {
	tok := a.cfg.Get().Token
	if tok == "" || !a.isOnline() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.supa.GoOffline(ctx, tok); err == nil {
		a.set(func() { a.online = false })
	}
}

// StartLink registers a fresh code and token, opens the approval page and waits for the player to approve.
func (a *App) StartLink() (*linkState, error) {
	a.CancelLink()
	code, token := newLinkCode(), newToken()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	if err := a.supa.StartLink(ctx, code, token, a.cfg.Get().DeviceName); err != nil {
		cancel()
		return nil, err
	}
	ls := &linkState{Code: code, Expires: time.Now().Add(15 * time.Minute), State: "pending", token: token, cancel: cancel}
	a.set(func() { a.link = ls })
	a.openURL(a.web + "/#link=" + code)
	go func() {
		defer cancel()
		for {
			sleep(ctx, 2*time.Second)
			if ctx.Err() != nil {
				a.set(func() {
					if a.link == ls && ls.State == "pending" {
						ls.State = "expired"
					}
				})
				return
			}
			res, err := a.supa.PollLink(ctx, code, token)
			if err != nil {
				continue
			}
			switch res.State {
			case "approved":
				_ = a.cfg.Update(func(c *Config) { c.Token, c.LinkedTo, c.ShareOrg = token, res.DisplayName, res.ShareOrgName })
				a.set(func() {
					if a.link == ls {
						a.link = nil
					}
					a.sendErr = ""
				})
				return
			case "expired":
				a.set(func() { ls.State = "expired" })
				return
			}
		}
	}()
	return ls, nil
}

func (a *App) CancelLink() {
	a.mu.Lock()
	ls := a.link
	a.link = nil
	a.mu.Unlock()
	if ls != nil && ls.cancel != nil {
		ls.cancel()
	}
}

func (a *App) Unlink() {
	a.goOffline()
	_ = a.cfg.Update(func(c *Config) { c.Token, c.LinkedTo, c.ShareOrg = "", "", "" })
}

// State is everything the local page shows.
func (a *App) State() map[string]any {
	frames, last, recent, local := a.tr.Snapshot()
	cfg := a.cfg.Get()
	_, passSource := a.passphrase()
	a.mu.Lock()
	defer a.mu.Unlock()
	chs := append([]GameChannel(nil), a.chans...)
	sort.Slice(chs, func(i, j int) bool { return chs[i].Name < chs[j].Name })
	cfgOn := map[string]bool{}
	for _, c := range chs {
		cfgOn[c.Name] = userCfgHasTelemetry(c.Dir)
	}
	ev := make([]map[string]any, 0, len(recent))
	for _, e := range recent {
		ev = append(ev, map[string]any{"kind": e.Kind, "detail": e.Detail, "at": e.At.Format(time.RFC3339)})
	}
	var lastAgo any
	if !last.IsZero() {
		lastAgo = time.Since(last).Seconds()
	}
	var sentAgo any
	if !a.lastSentAt.IsZero() {
		sentAgo = time.Since(a.lastSentAt).Seconds()
	}
	return map[string]any{
		"version": version, "update": a.update, "remote": a.remoteState(), "conn": a.conn, "conn_error": a.connErr, "port": a.port,
		"channels": chs, "user_cfg_on": cfgOn, "game_log": a.logInfo, "game_log_channel": a.logChannel,
		"env_var_on": os.Getenv("GRPC_CLIENT_SERVER_ENABLED") == "true",
		"frames":     frames, "last_frame_ago": lastAgo, "read": local,
		"payload": a.lastSent, "sent_ago": sentAgo, "sends": a.sends, "send_error": a.sendErr,
		"linked": cfg.Token != "", "linked_to": cfg.LinkedTo, "share_org": cfg.ShareOrg, "device_name": cfg.DeviceName,
		"share": cfg.Share, "paused": cfg.Paused, "game_dir": cfg.GameDir, "has_passphrase": cfg.Passphrase != "", "passphrase_source": passSource, "link": a.link, "events": ev, "web": a.web,
		"schema": sch().Source, "schema_error": a.schemaErr,
		"contract_recent": a.logw.Recent(), "contract_saved": a.logSaved, "import_msg": a.importMsg, "importing": a.importing,
	}
}
