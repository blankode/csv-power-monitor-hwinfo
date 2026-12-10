# CSV Power Monitor for HWiNFO
<img width="1221" height="1041" alt="image" src="https://github.com/user-attachments/assets/2b6aeb2b-4d95-4578-9ead-6b271b3a8532" />

Portable Windows x64 energy monitor. HWiNFO CSV logging or shared memory supplies component readings; whole-PC wall power is estimated from CPU, GPU and RAM totals, adjustable additional load and PSU efficiency unless a direct system input sensor is available. The local browser dashboard shows watts, RON/kWh, hourly cost, historical usage and forecasts. No cloud telemetry.

## v3.3.0

- Redesigned, animated dashboard: live power gauge that shifts colour with load (teal → amber → red), counting numbers, live sparkline, animated 24-hour chart with hover tooltips, animated component breakdown bars, staggered card entrance, slow aurora background and smooth settings panel. The browser tab title shows current watts. Respects the system "reduce motion" setting.
- No changes to data collection, storage, settings or the update mechanism; existing settings and history carry over.

## v3.2.0

- Freshness follows new timestamps instead of a fixed 30-second wall-clock threshold; the default no-new-reading grace period is 120 seconds (30–600 configurable). Diagnostics show sensor timestamp, row arrival, CSV modification time and observed cadence. A repeated row is not recorded twice; gaps and clock jumps are excluded from integration.
- Native tray menu: Open overview, Start on boot (at Windows user sign-in), Automatically install updates, Check for updates now, Exit Power Monitor. Both opt-in switches default off. Automatic startup opens no browser window.
- Multi-size executable/tray/browser icon (16–256 px, 15 sizes). Tray registration is retried and restored after Explorer restarts.
- Settings and recorded consumption remain in `%APPDATA%\PowerMonitor-v3`.

## Build locally (no GitHub Actions)

Install Go 1.23+ and Python 3 with Pillow (`python -m pip install Pillow`). From this directory:

```powershell
python make_icon.py
go test ./...
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
go build -trimpath -ldflags '-s -w -H windowsgui' -o PowerMonitor.exe .
```

Optional local HWiNFO exports used for integration checks are not part of this public repository. Synthetic tests run without them. The generated `icon.ico` and `icon_windows_amd64.syso` must exist before building (the generator creates both).

## Releases and self-updates

Publish a stable GitHub Release tagged `vMAJOR.MINOR.PATCH`, with an asset named **PowerMonitor.exe**. The app checks this repository's latest stable release on request, and every six hours when automatic updates are enabled. It checks GitHub's SHA-256 asset digest, refuses missing or mismatching digests, stops the server gracefully, replaces the executable only after exit and relaunches silently. It retains a `.previous` backup and attempts rollback if launching the new executable fails. Use a user-writable permanent directory, not Program Files. Updates are not enabled by default. Windows tray, startup and installation behavior require live Windows testing.

Example manual release with GitHub CLI (authenticated as repository owner):

```powershell
gh release create v3.3.0 .\PowerMonitor.exe --title 'Power Monitor v3.3.0' --notes 'Animated dynamic dashboard redesign'
```

## HWiNFO logging

Keep HWiNFO sensors and CSV logging running, and select the active CSV file in the dashboard. HWiNFO's own startup/logging settings are separate from this app's start-on-sign-in option. No data is invented while logging is stopped. If a stale warning persists, check the last logged timestamp and CSV modification time shown in the overview.
