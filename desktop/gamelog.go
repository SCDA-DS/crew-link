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
)

// LogEntry is one line for cargo.log_game.
type LogEntry struct {
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Amount string `json:"amount,omitempty"`
	At     string `json:"at"`
}

var contractKinds = map[string]string{
	"Contract Accepted": "accepted", "Contract Complete": "completed", "Contract Failed": "failed",
	"Contract Abandoned": "abandoned", "Received Blueprint": "blueprint",
}

// parseContractLine picks contract results, payouts and blueprints out of one Game.log line.
func parseContractLine(line string) (LogEntry, bool) {
	t := reNoteTime.FindStringSubmatch(line)
	if t == nil {
		return LogEntry{}, false
	}
	if m := reContractEvt.FindStringSubmatch(line); m != nil {
		title := strings.TrimSpace(m[2])
		if title == "" || strings.Contains(title, "~mission(") {
			return LogEntry{}, false
		}
		return LogEntry{Kind: contractKinds[m[1]], Title: title, At: t[1]}, true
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
	if e, ok := parseContractLine(line); ok {
		w.pending = append(w.pending, e)
		w.recent = append([]LogEntry{e}, w.recent...)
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
			for sc.Scan() {
				if e, ok := parseContractLine(sc.Text()); ok {
					out = append(out, e)
				}
			}
			_ = f.Close()
		}
	}
	return out, files
}
