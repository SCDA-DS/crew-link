package main

// Finding the Star Citizen install, reading which port the telemetry server uses from Game.log,
// and (only when the player presses the button) switching the telemetry server on.

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

var channels = []string{"LIVE", "PTU", "EPTU", "TECH-PREVIEW", "HOTFIX"}

// candidateRoots lists likely "StarCitizen" folders (each holds LIVE, PTU…).
func candidateRoots() []string {
	var out []string
	add := func(p string) {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			out = append(out, p)
		}
	}
	if runtime.GOOS != "windows" {
		return out
	}
	for d := 'C'; d <= 'Z'; d++ {
		drive := string(d) + `:\`
		if _, err := os.Stat(drive); err != nil {
			continue
		}
		add(filepath.Join(drive, "Program Files", "Roberts Space Industries", "StarCitizen"))
		add(filepath.Join(drive, "Roberts Space Industries", "StarCitizen"))
		add(filepath.Join(drive, "Games", "Roberts Space Industries", "StarCitizen"))
		add(filepath.Join(drive, "StarCitizen"))
	}
	return out
}

// GameChannel is one installed channel, e.g. C:\…\StarCitizen\LIVE.
type GameChannel struct {
	Name string `json:"name"`
	Dir  string `json:"dir"`
}

func findChannels(override string) []GameChannel {
	var roots []string
	if override != "" {
		// Accept either the StarCitizen folder or a channel folder.
		if _, err := os.Stat(filepath.Join(override, "Bin64")); err == nil {
			return []GameChannel{{Name: filepath.Base(override), Dir: override}}
		}
		roots = []string{override}
	} else {
		roots = candidateRoots()
	}
	var out []GameChannel
	for _, r := range roots {
		for _, c := range channels {
			dir := filepath.Join(r, c)
			if _, err := os.Stat(filepath.Join(dir, "Bin64")); err == nil {
				out = append(out, GameChannel{Name: c, Dir: dir})
			}
		}
	}
	return out
}

var (
	reServerPort = regexp.MustCompile(`Local services server is running on 127\.0\.0\.1:(\d+)`)
	reVersion    = regexp.MustCompile(`FileVersion:\s*([0-9.]+)`)
	reCfgOn      = regexp.MustCompile(`(?i)server\.game\.telemetry\.enabled\s*=\s*(1|true)`)
)

// LogInfo is what Game.log tells us about the telemetry server.
type LogInfo struct {
	Port        int    `json:"port"`
	Version     string `json:"version"`
	TelemetryOn bool   `json:"telemetry_on"`
	Found       bool   `json:"found"`
}

func readGameLog(dir string) LogInfo {
	info := LogInfo{}
	f, err := os.Open(filepath.Join(dir, "Game.log"))
	if err != nil {
		return info
	}
	defer f.Close()
	info.Found = true
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if m := reServerPort.FindStringSubmatch(line); m != nil {
			info.Port, _ = strconv.Atoi(m[1])
			info.TelemetryOn = true
		} else if info.Version == "" {
			if m := reVersion.FindStringSubmatch(line); m != nil {
				info.Version = m[1]
			}
		}
	}
	return info
}

func userCfgHasTelemetry(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "user.cfg"))
	return err == nil && reCfgOn.Match(b)
}

// enableTelemetry switches the game's local telemetry server on for every installed channel:
//   - adds `server.game.telemetry.enabled=1` to user.cfg (5.0 and later), keeping everything else in the file
//   - sets the GRPC_CLIENT_SERVER_ENABLED user environment variable (4.10 LIVE)
//
// The game and the RSI Launcher must be restarted afterwards.
func enableTelemetry(chs []GameChannel) ([]string, error) {
	var done []string
	for _, c := range chs {
		p := filepath.Join(c.Dir, "user.cfg")
		b, err := os.ReadFile(p)
		if err != nil && !os.IsNotExist(err) {
			return done, err
		}
		if reCfgOn.Match(b) {
			done = append(done, fmt.Sprintf("%s: user.cfg already has telemetry on", c.Name))
			continue
		}
		text := string(b)
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\r\n"
		}
		text += "server.game.telemetry.enabled=1\r\n"
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return done, fmt.Errorf("couldn't write %s: %w (try running Crew Link once as administrator)", p, err)
		}
		done = append(done, fmt.Sprintf("%s: added telemetry line to user.cfg", c.Name))
	}
	if runtime.GOOS == "windows" && os.Getenv("GRPC_CLIENT_SERVER_ENABLED") != "true" {
		if err := setUserEnv("GRPC_CLIENT_SERVER_ENABLED", "true"); err != nil {
			return done, fmt.Errorf("couldn't set GRPC_CLIENT_SERVER_ENABLED: %w", err)
		}
		done = append(done, "set GRPC_CLIENT_SERVER_ENABLED=true for your Windows account")
	}
	return done, nil
}
