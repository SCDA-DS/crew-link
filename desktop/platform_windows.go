//go:build windows

package main

import (
	"os/exec"
	"strings"
	"syscall"
)

func openBrowser(url string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// gameRunning reports whether StarCitizen.exe is running (to tell "telemetry is off" from "game closed").
func gameRunning() bool {
	cmd := exec.Command("tasklist", "/FI", "IMAGENAME eq StarCitizen.exe", "/NH")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	return err == nil && strings.Contains(strings.ToLower(string(out)), "starcitizen.exe")
}

func setUserEnv(name, value string) error {
	cmd := exec.Command("setx", name, value)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}
