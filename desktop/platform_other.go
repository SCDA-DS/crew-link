//go:build !windows

package main

import "os/exec"

func openBrowser(url string) { _ = exec.Command("xdg-open", url).Start() }

func gameRunning() bool { return false }

func setUserEnv(name, value string) error { return nil }

func runTray(app *App, stop <-chan struct{}) <-chan struct{} {
	done := make(chan struct{})
	close(done)
	return done
}
