package main

// Updates: Crew Link checks the Crew Link website for a newer version (download/version.json, written by build.sh).
// "Update now" downloads the new CrewLink.exe over HTTPS, checks its SHA-256 against version.json (the same file CI
// rebuilds from source and verifies), swaps it in next to the running exe and restarts. Nothing runs that doesn't
// match the published hash.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type releaseInfo struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	File    string `json:"file"`
}

type updateState struct {
	Latest    string `json:"latest,omitempty"`
	Available bool   `json:"available"`
	Busy      bool   `json:"busy,omitempty"`
	Err       string `json:"error,omitempty"`
	CheckedAt int64  `json:"checked_at,omitempty"`
}

// newerVersion reports whether a is newer than b ("0.10.0" > "0.9.3").
func newerVersion(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func (a *App) updateBase() string { return strings.TrimRight(a.web, "/") + "/download/" }

func fetchRelease(ctx context.Context, base string) (*releaseInfo, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"version.json", nil)
	req.Header.Set("Cache-Control", "no-cache")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("update check: HTTP %d", res.StatusCode)
	}
	var r releaseInfo
	if err := json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&r); err != nil {
		return nil, err
	}
	if r.Version == "" || len(r.SHA256) != 64 || r.File == "" || strings.ContainsAny(r.File, `/\`) {
		return nil, errors.New("update check: bad version.json")
	}
	return &r, nil
}

// checkUpdate asks the website for the latest version.
func (a *App) checkUpdate(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	r, err := fetchRelease(ctx, a.updateBase())
	a.set(func() {
		a.update.CheckedAt = time.Now().UnixMilli()
		if err != nil {
			return // offline or the site is down: say nothing, try again later
		}
		a.update.Latest, a.update.Available = r.Version, newerVersion(r.Version, version)
	})
}

// updateLoop checks shortly after start and then every 6 hours.
func (a *App) updateLoop(ctx context.Context) {
	sleep(ctx, 20*time.Second)
	for ctx.Err() == nil {
		a.checkUpdate(ctx)
		sleep(ctx, 6*time.Hour)
	}
}

// downloadVerified fetches the release file and returns it only if its SHA-256 matches.
func downloadVerified(ctx context.Context, base string, r *releaseInfo) ([]byte, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+r.File, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("download: HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), r.SHA256) {
		return nil, errors.New("the download didn't match the published fingerprint, so it wasn't used")
	}
	return b, nil
}

// swapExe puts the new exe in place of the running one: running exes can be renamed on Windows, not overwritten.
func swapExe(exe string, data []byte) error {
	dir := filepath.Dir(exe)
	next := filepath.Join(dir, "CrewLink.new.exe")
	old := filepath.Join(dir, "CrewLink.old.exe")
	if err := os.WriteFile(next, data, 0o755); err != nil {
		return fmt.Errorf("can't write next to Crew Link (%v) — move CrewLink.exe to a folder you own, or download it from the website", err)
	}
	_ = os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		_ = os.Remove(next)
		return err
	}
	if err := os.Rename(next, exe); err != nil {
		_ = os.Rename(old, exe)
		return err
	}
	return nil
}

// cleanupOldExe removes the previous version left by an update.
func cleanupOldExe() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	old := filepath.Join(filepath.Dir(exe), "CrewLink.old.exe")
	for i := 0; i < 10; i++ { // the old process may still be closing
		if err := os.Remove(old); err == nil || os.IsNotExist(err) {
			return
		}
		time.Sleep(time.Second)
	}
}

// ApplyUpdate downloads, verifies, swaps and restarts. It returns once the new version has been started.
func (a *App) ApplyUpdate() error {
	a.mu.Lock()
	if a.update.Busy {
		a.mu.Unlock()
		return errors.New("already updating")
	}
	a.update.Busy, a.update.Err = true, ""
	a.mu.Unlock()
	err := a.applyUpdate()
	a.set(func() {
		a.update.Busy = false
		if err != nil {
			a.update.Err = err.Error()
		}
	})
	return err
}

func (a *App) applyUpdate() error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	base := a.updateBase()
	r, err := fetchRelease(ctx, base)
	if err != nil {
		return err
	}
	if !newerVersion(r.Version, version) {
		return errors.New("you already have the latest version")
	}
	data, err := downloadVerified(ctx, base, r)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	if err := swapExe(exe, data); err != nil {
		return err
	}
	// Start the new version; it waits for this one to free the page's port.
	if err := exec.Command(exe, "-after-update").Start(); err != nil {
		return fmt.Errorf("updated, but couldn't restart — open Crew Link again (%v)", err)
	}
	go func() { time.Sleep(300 * time.Millisecond); a.Quit() }()
	return nil
}
