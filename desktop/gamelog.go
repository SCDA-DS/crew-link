package main

// Game.log helper for LIVE 4.10, whose telemetry has no player name or location.
// Only three facts are taken from the log — your handle, the jurisdiction you entered, and armistice on/off.
// Every other line is ignored and nothing from the log is stored.

import (
	"bufio"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	reHandle       = regexp.MustCompile(`<Expect Incoming Connection>.*?nickname="?([A-Za-z0-9_\-]{2,40})"?`)
	reHandleInv    = regexp.MustCompile(`<RequestLocationInventory> Player\[([A-Za-z0-9_\-]{2,40})\]`)
	reJurisdiction = regexp.MustCompile(`<SHUDEvent_OnNotification> Added notification "Entered (.{2,60}?) Jurisdiction`)
	reArmisticeIn  = regexp.MustCompile(`<SHUDEvent_OnNotification> Added notification "Entering Armistice Zone`)
	reArmisticeOut = regexp.MustCompile(`<SHUDEvent_OnNotification> Added notification "Leaving Armistice Zone`)
)

// Contract results from Game.log notifications (saved to your own contract log in Cargo Manifest).
var (
	reNoteTime    = regexp.MustCompile(`^<(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?Z)>`)
	reContractEvt = regexp.MustCompile(`<SHUDEvent_OnNotification> Added notification "(Contract Accepted|Contract Complete|Contract Failed|Contract Abandoned|Received Blueprint):\s+(.+?):\s*" \[`)
	reAwarded     = regexp.MustCompile(`<SHUDEvent_OnNotification> Added notification "Awarded ([\d,.]+) aUEC`)
	reMission     = regexp.MustCompile(`MissionId: \[([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\]`)
	// Hauling objectives: "Deliver 0/103 SCU of Tin to Port Tressler". "Objective Complete" notifications wrap onto a
	// second line (": " [n] to queue … MissionId: […]), so the parser remembers the first half.
	reObjective = regexp.MustCompile(`<SHUDEvent_OnNotification> Added notification "(New Objective|Objective Complete|Objective Failed|Objective Withdrawn): (Deliver \d+/\d+ SCU of .+? to .+?)(?::\s*" \[|\s*$)`)
	reObjTail   = regexp.MustCompile(`^<[^>]+>\s*:\s*" \[\d+\] to queue`)
)

var objectiveKinds = map[string]string{
	"New Objective": "objective_new", "Objective Complete": "objective_done",
	"Objective Failed": "objective_failed", "Objective Withdrawn": "objective_failed",
}

// LogEntry is one line for cargo.log_game.
type LogEntry struct {
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Amount  string `json:"amount,omitempty"`
	At      string `json:"at"`
	Mission string `json:"mission,omitempty"` // the game's MissionId: ties objectives to their contract
}

// isObjective: hauling objectives feed the Contracts tab; they aren't contract results.
func (e LogEntry) isObjective() bool { return strings.HasPrefix(e.Kind, "objective_") }

var contractKinds = map[string]string{
	"Contract Accepted": "accepted", "Contract Complete": "completed", "Contract Failed": "failed",
	"Contract Abandoned": "abandoned", "Received Blueprint": "blueprint",
}

// contractParser reads Game.log line by line (it keeps the first half of a wrapped objective notification).
type contractParser struct{ pend *LogEntry }

// parseContractLine reads one line on its own (no wrapped objectives).
func parseContractLine(line string) (LogEntry, bool) {
	if out := (&contractParser{}).feed(line); len(out) > 0 {
		return out[0], true
	}
	return LogEntry{}, false
}

// feed picks contract results, payouts, blueprints and hauling objectives out of Game.log.
func (p *contractParser) feed(line string) []LogEntry {
	line = strings.TrimRight(line, "\r")
	var out []LogEntry
	if p.pend != nil {
		e := *p.pend
		p.pend = nil
		if reObjTail.MatchString(line) {
			if m := reMission.FindStringSubmatch(line); m != nil {
				e.Mission = m[1]
			}
			return []LogEntry{e}
		}
		out = append(out, e) // no tail: keep it without a mission, and read this line normally
	}
	if e, ok := p.one(line); ok {
		out = append(out, e)
	}
	return out
}

func (p *contractParser) one(line string) (LogEntry, bool) {
	t := reNoteTime.FindStringSubmatch(line)
	if t == nil {
		return LogEntry{}, false
	}
	if m := reObjective.FindStringSubmatch(line); m != nil {
		e := LogEntry{Kind: objectiveKinds[m[1]], Title: strings.TrimSpace(m[2]), At: t[1]}
		if mm := reMission.FindStringSubmatch(line); mm != nil {
			e.Mission = mm[1]
			return e, true
		}
		if strings.HasSuffix(strings.TrimSpace(line), e.Title) { // wrapped: the MissionId is on the next line
			p.pend = &e
			return LogEntry{}, false
		}
		return e, true
	}
	if m := reContractEvt.FindStringSubmatch(line); m != nil {
		title := strings.TrimSpace(m[2])
		if title == "" || strings.Contains(title, "~mission(") {
			return LogEntry{}, false
		}
		e := LogEntry{Kind: contractKinds[m[1]], Title: title, At: t[1]}
		if mm := reMission.FindStringSubmatch(line); mm != nil && mm[1] != "00000000-0000-0000-0000-000000000000" {
			e.Mission = mm[1]
		}
		return e, true
	}
	if m := reAwarded.FindStringSubmatch(line); m != nil {
		amt := strings.NewReplacer(",", "", ".", "").Replace(m[1])
		if amt == "" || len(amt) > 12 {
			return LogEntry{}, false
		}
		return LogEntry{Kind: "reward", Title: "aUEC", Amount: amt, At: t[1]}, true
	}
	return LogEntry{}, false
}

type LogFacts struct {
	Handle       string `json:"handle,omitempty"`
	Jurisdiction string `json:"jurisdiction,omitempty"`
	Armistice    bool   `json:"armistice"`
}

type logWatcher struct {
	mu      sync.Mutex
	onEntry func(LogEntry) // session stats (called with mu held; must not call back into the watcher)
	parser  contractParser
	facts   LogFacts
	pending []LogEntry // contract results waiting to be saved
	recent  []LogEntry // for the local page
}

// TakeEntries returns contract results waiting to be saved.
func (w *logWatcher) TakeEntries() []LogEntry {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.pending
	w.pending = nil
	return out
}

// PutBack re-queues entries that couldn't be sent (kept to a sensible size).
func (w *logWatcher) PutBack(es []LogEntry) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending = append(es, w.pending...)
	if len(w.pending) > 2000 {
		w.pending = w.pending[len(w.pending)-2000:]
	}
}

func (w *logWatcher) Recent() []LogEntry {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]LogEntry(nil), w.recent...)
}

func (w *logWatcher) Facts() LogFacts {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.facts
}

// apply reads one line. A new session (handle line) starts fresh.
func (w *logWatcher) apply(line string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if got := w.parser.feed(line); len(got) > 0 {
		for _, e := range got {
			if w.onEntry != nil {
				w.onEntry(e)
			}
			w.pending = append(w.pending, e)
			if e.isObjective() {
				continue
			}
			w.recent = append([]LogEntry{e}, w.recent...)
		}
		if len(w.recent) > 20 {
			w.recent = w.recent[:20]
		}
		return
	}
	if m := reHandle.FindStringSubmatch(line); m != nil {
		w.facts = LogFacts{Handle: m[1]}
		return
	}
	if m := reHandleInv.FindStringSubmatch(line); m != nil && w.facts.Handle == "" {
		w.facts.Handle = m[1]
	}
	if m := reJurisdiction.FindStringSubmatch(line); m != nil {
		w.facts.Jurisdiction = strings.TrimSpace(m[1])
	}
	if reArmisticeIn.MatchString(line) {
		w.facts.Armistice = true
	} else if reArmisticeOut.MatchString(line) {
		w.facts.Armistice = false
	}
}

// follow reads Game.log from the start, then keeps reading new lines; a new game session (file replaced or shorter) restarts it.
func (w *logWatcher) follow(ctx context.Context, path func() string) {
	for ctx.Err() == nil {
		p := path()
		f, err := os.Open(p)
		if err != nil {
			sleep(ctx, 5*time.Second)
			continue
		}
		w.mu.Lock()
		w.facts = LogFacts{}
		w.mu.Unlock()
		r := bufio.NewReaderSize(f, 64<<10)
		var pos int64
		for ctx.Err() == nil {
			line, err := r.ReadString('\n')
			pos += int64(len(line))
			if line != "" && strings.HasSuffix(line, "\n") {
				w.apply(line)
			}
			if err == io.EOF {
				sleep(ctx, time.Second)
				st, serr := os.Stat(p)
				if serr != nil || st.Size() < pos || path() != p {
					break // game restarted and replaced the log, or another channel is newer
				}
				if line != "" && !strings.HasSuffix(line, "\n") {
					// half-written line: rewind and read it again next time
					pos -= int64(len(line))
					_, _ = f.Seek(pos, io.SeekStart)
					r.Reset(f)
				}
				continue
			}
			if err != nil {
				break
			}
		}
		_ = f.Close()
	}
}

// newestGameLog picks the most recently written Game.log among the installed channels.
func newestGameLog(chs []GameChannel) string {
	best, bestT := "", time.Time{}
	for _, c := range chs {
		p := filepath.Join(c.Dir, "Game.log")
		if st, err := os.Stat(p); err == nil && st.ModTime().After(bestT) {
			best, bestT = p, st.ModTime()
		}
	}
	return best
}

// oldLogEntries reads the game's backed-up logs (logbackups\*.log in each install) for past contract results.
func oldLogEntries(chs []GameChannel) ([]LogEntry, int) {
	var out []LogEntry
	files := 0
	for _, c := range chs {
		paths, _ := filepath.Glob(filepath.Join(c.Dir, "logbackups", "*.log"))
		for _, p := range paths {
			f, err := os.Open(p)
			if err != nil {
				continue
			}
			files++
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
			var p contractParser
			for sc.Scan() {
				// old sessions: contract results only (finished hauls shouldn't reappear in the Contracts tab)
				for _, e := range p.feed(sc.Text()) {
					if !e.isObjective() {
						out = append(out, e)
					}
				}
			}
			_ = f.Close()
		}
	}
	return out, files
}
