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

type LogFacts struct {
	Handle       string `json:"handle,omitempty"`
	Jurisdiction string `json:"jurisdiction,omitempty"`
	Armistice    bool   `json:"armistice"`
}

type logWatcher struct {
	mu    sync.Mutex
	facts LogFacts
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
