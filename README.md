# Crew Link

Live crew status for Star Citizen orgs — health, heart rate, downed / dead, ship and location — from the game's own
local telemetry feed. Part of SC Org Tools: https://scda-crew.pages.dev

Two parts in this repo:

| | |
|---|---|
| `desktop/` | **CrewLink.exe** — a small Windows app (Go, no dependencies) each player runs. Reads `127.0.0.1` telemetry from the game (gRPC), shows on a local page exactly what it reads and sends, and reports only the groups the player switches on. |
| `src/` | The **Crew Link** web tool (React): the squad screen, linking PCs, squads. |

## How it fits together

1. The game exposes telemetry on `127.0.0.1:2942` once enabled: `grpc.client.server.enabled=1` in `user.cfg` on 4.10 LIVE,
   `server.game.telemetry.enabled=1` on 5.0+ (the `GRPC_CLIENT_SERVER_ENABLED=true` env var also works on 4.10). The app's
   **Turn on telemetry** button adds both lines and the env var. 4.10's feed carries vitals, locomotion/seat, environment and
   events only, so the app reads three facts from Game.log as a fallback: handle, jurisdiction entered, armistice.
   From 5.0 the game asks apps for a **telemetry passphrase** (Options → FOIP → Game Telemetry), sent as
   `authorization: Bearer <passphrase>` (official SDK 5.0: developers.robertsspaceindustries.com/sc/sdk/5.0.0/telemetry/). The game generates one and saves it in the
   profile (`user\client\0\Profiles\default\attributes.xml`, `GameTelemetryPassphrase`); the app reads it from there,
   or uses one pasted into the app (`%APPDATA%\CrewLink\config.json`). It is only ever sent to the game on 127.0.0.1.
   A refusal (UNAUTHENTICATED) shows as "needs the game's passphrase". 5.0 also adds location, player name, CrimeStat,
   operator mode, quantum travel and the tracked contract to the feed, which replace the Game.log fallbacks.
   **Ship controls (5.0+):** the app's own page (127.0.0.1:47911) has buttons for game actions, paired with live state
   from CIG's SDK field catalog (power, doors, lights, gear, flight assists, weapon aiming settings), plus every action the
   game lists in `ListTriggerableActions`, with favourites. An action is sent only when the player presses a button on
   that page — never from the website, telemetry, a timer or a loop (Developer Terms §4) — and only actions the game
   offers. Needs Options → FOIP → Game Telemetry Actions. Nothing about controls is sent online.
   **Ship dashboard:** speed, altitude, vertical speed, heading, G, hull, shields (with faces), fuel, boost, the ten
   warning lamps, power, flight assists, master mode, quantum travel and weapons — decoded from the feed and shown only
   on the app's page and the paired tablet (`/api/ship`), never sent online.
   **Alerts, stats and overlay (local):** ship warning alerts (missile, hits, proximity, system failures — from the ship's warning lamps), survival alerts (health, oxygen when the air isn't breathable, hunger and thirst
   — they count down from 100 — body temperature in °C, radiation, intoxication), a quantum-arrival warning, a contract
   countdown (5 min / 1 min), a performance panel from Game Telemetry Debug Info (FPS, CPU/GPU, VRAM, ping, loss, server
   FPS, hitches, shard), per-session stats saved to `sessions.json`, and an OBS overlay at `/overlay`. None of it is sent
   online. The only new shared item is the **shard** (a share switch), for the crew screen's "same shard" view.
   **Spoken alerts:** the device's own voices, or ElevenLabs with the player's own API key (kept in this PC's
   `config.json`, only sent to api.elevenlabs.io, never shown on the page). Each phrase is generated once and cached in
   `tts/`; `/api/tts` needs the X-CrewLink header and allows 20 new phrases a minute. When the key is refused, the
   credits run out or ElevenLabs is unreachable, the page falls back to the device voice.
   **Player | Setup views:** the PC page opens on Player (you, contract, ship dashboard, controls, performance,
   sessions) when not sharing with an org; Setup holds connection, account, sharing, alerts, tablet and overlay.
   **Tablet access (opt-in):** a second page on the home network (port 47912) with only the Ship controls. Devices pair
   with a 6-digit code from the PC page (5 minutes, 5 tries, one device per code) and get a random token cookie
   (HttpOnly, SameSite=Strict; only its SHA-256 is stored). Only private addresses are answered; devices can be removed.
   **Updates:** the app reads `download/version.json` from the website; "Update now" downloads `CrewLink.exe`, refuses
   it unless its SHA-256 matches, swaps it in beside the running exe and restarts.
   The tracked contract's details arrive only when its revision changes; the app keeps the last ones until then.
   The built-in schema matches the 5.0 PTU descriptors and CIG's SDK 5.0.4 protos; check a new build with
   `CREWLINK_REAL_EXE=…\StarCitizen.exe go test -run RealExe` in `desktop/`.
2. The app gets a random device token. The player approves a one-time code on `/#link=CODE` while signed in with
   Discord; only the token's SHA-256 is stored (`crew.devices`). The app never sees a Supabase or Discord login.
3. The app reads the telemetry schema embedded in `StarCitizen.exe` (cached per exe build) and decodes fields **by
   name**, so a patch that renumbers fields doesn't break it; built-in 4.10/5.0 numbers are the fallback.
4. About once a second while in game, the app calls `crew.report(token, status, events)`; org members see
   `crew.live_status` (realtime + 5 s polling). Closing the app or pausing calls `crew.go_offline`.

Database: `platform-core/supabase/migrations/*_crew_link.sql` (schema `crew`).

### What is never sent
aUEC balance, the game's telemetry passphrase, chat, keystrokes, other players' names, game memory. Contract and CrimeStat are off unless switched on.

## Develop

```bash
# web (needs ../shared-kit next to this repo)
npm install && npm run dev && npm test
# desktop
cd desktop && go test ./... && go run .      # page on http://127.0.0.1:47911
bash desktop/build.sh                         # rebuild public/download/CrewLink.exe (Go 1.24.7) — commit it
```

CI rebuilds the exe and fails if it doesn't match the committed one, so the download always matches this source.

## Cloudflare Pages

Project `scda-crew`: build `bash scripts/cf-build.sh`, output `dist`, same `VITE_…` env vars as the other tools.
