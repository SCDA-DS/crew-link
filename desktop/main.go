// Crew Link — shares your Star Citizen vitals and status with your org's Crew Link screen.
// Reads only the game's own local telemetry feed (no memory reading, no injection). See README.md.
package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"time"
)

func main() {
	noBrowser := flag.Bool("no-browser", false, "don't open the Crew Link page on start")
	cfgDir := flag.String("config", configDir(), "where settings are kept")
	flag.Parse()

	app := newApp(loadConfig(*cfgDir), newSupa())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started, _ := app.serveUI(ctx)
	if !started {
		// Already running: just show its page.
		openBrowser("http://" + uiAddr + "/")
		return
	}
	go app.telemetryLoop(ctx)
	go app.logLoop(ctx)
	done := make(chan struct{})
	go func() { app.sendLoop(ctx); close(done) }()
	if !*noBrowser {
		openBrowser("http://" + uiAddr + "/")
	}

	trayDone := runTray(app, ctx.Done())

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	select {
	case <-sig:
	case <-app.quit:
	}
	cancel()
	<-done   // sendLoop takes you offline on the way out
	select { // let the tray icon disappear
	case <-trayDone:
	case <-time.After(2 * time.Second):
	}
}
