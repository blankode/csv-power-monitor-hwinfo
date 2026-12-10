# CSV Power Monitor for HWiNFO
<img width="1221" height="1041" alt="image" src="https://github.com/user-attachments/assets/2b6aeb2b-4d95-4578-9ead-6b271b3a8532" />

Portable Windows x64 energy monitor. Integrated LibreHardwareMonitor sensors, HWiNFO CSV logging/shared memory or the external LibreHardwareMonitor API supply component readings; whole-PC wall power is estimated from CPU, GPU and RAM totals, adjustable additional load and PSU efficiency unless a direct system input sensor is available. The local browser dashboard shows watts, RON/kWh, hourly cost, historical usage and forecasts. No cloud telemetry.

## v3.6.0 — PawnIO setup and repository cleanup

Integrated monitoring checks for a compatible PawnIO installation when first selected (including automatic startup at sign-in). If PawnIO is missing or older than the minimum supported version, a native Windows dialog offers to install it. Declining is remembered locally; the tray action remains available. The tray displays the detected installation version and offers **Install / update PawnIO...** independently of the automatic prompt.

- The installer is downloaded from the official [PawnIO website's release repository](https://github.com/namazso/PawnIO.Setup/releases/tag/2.2.0), pinned to version 2.2.0. The expected SHA-256 digest comes from that release's metadata. Power Monitor refuses a hash mismatch or an invalid Windows Authenticode signature. No arbitrary download URLs or unsigned/unrestricted drivers are used by the app.
- Installation requires explicit user approval and normal Windows elevation/UAC. Choose the official signed edition in the setup. The app does not disable security features, silently install a driver, or silently elevate its own sensor reader.
- Integrated sensor recording pauses during setup and the reader is refreshed afterwards without integrating the missing interval. Registry/service detection confirms an installation is registered; it does not guarantee every sensor is accessible. Restart Windows if requested, or run Power Monitor as administrator if some readings are still missing.
- A compatible existing installation is not automatically replaced. Manual installation offers the pinned version when appropriate and avoids downgrading a newer detected version. If network/signature checks or setup fail, use the tray action again or the official [PawnIO website](https://pawnio.eu/).
- The driver is installed system-wide and may be used by other software. Closing Power Monitor does not uninstall it.

### Repository layout

```text
app/                    Go application, sensor sources, tray and tests
  web/                  Embedded browser dashboard
  payload/              Generated sensor helper archive
sensor-helper/          .NET helper and upstream notices
tools/                  Build and multi-resolution icon generation
build.ps1               Root build entry point
go.mod                  Go module
README.md
```

The build produces `dist/PowerMonitor.exe`. Existing runtime data, settings, and auto-updater asset naming are unchanged. Generated executables, resources, helper packages and local logs are ignored by Git.

## v3.5.0 — integrated sensors

Power Monitor integrates the official [LibreHardwareMonitorLib 0.9.6](https://www.nuget.org/packages/LibreHardwareMonitorLib/0.9.6) library directly through a bundled, self-contained Windows x64 .NET sensor helper. The helper is started only when the integrated source is selected, communicates through private standard input/output pipes, reads power sensors only, and is closed when switching source or exiting Power Monitor. No separate monitoring GUI, HTTP server, port 8085, or .NET runtime installation is needed for this mode after building the full executable.

### Using the integrated mode

1. Build the complete executable using the updated `build.ps1`, or obtain a release built with it.
2. Launch Power Monitor. New installations default to **LibreHardwareMonitor (integrated)**. Existing installations retain their saved source; use **Settings → Data source → LibreHardwareMonitor (integrated) → Apply source / refresh sensors** to switch.
3. Review the sensor breakdown and CPU/GPU totals. Depending on the hardware, certain readings require administrator privileges and the [official PawnIO driver](https://github.com/namazso/PawnIO). Use the first-run PawnIO setup prompt or the tray's Install / update PawnIO action, and run Power Monitor as administrator to test missing sensors if necessary. Driver installation is opt-in; Power Monitor does not elevate itself automatically. Do not disable Windows security features. The ordinary tray startup toggle does not grant administrator privileges.
4. Keep Power Monitor running in the tray. Its integrated reader starts and stops with it. HWiNFO CSV/shared memory and the external LibreHardwareMonitor API remain available as optional sources.

Both LibreHardwareMonitor modes archive their sensor CSVs in the existing monthly `sensor-logs\\libre` directory and contribute to the same history ledger. Switching modes does not reset recorded history. Actual wattage sensor coverage depends on the hardware and driver. GPU package power may not equal GPU board power; the dashboard warns if a total is missing or incomplete. A physical wall power meter remains the reference for actual electricity consumption.

The library is used unmodified under MPL-2.0; its [source and upstream notices](https://github.com/LibreHardwareMonitor/LibreHardwareMonitor/tree/v0.9.6) remain available. The build includes the license and third-party notices in the embedded helper archive. The helper is published self-contained, so the resulting PowerMonitor.exe is larger than previous versions. The helper is extracted to a temporary directory on demand and normally removed when it stops.

## v3.4.0

- LibreHardwareMonitor local read-only sensor API support alongside both HWiNFO sources.
- Automatic power-sensor CSV logging in HWiNFO-compatible format, with separate files for each calendar month and sensor layout.
- Calendar-month, calendar-year and lifetime energy, cost and recorded-hours summaries; monthly CSV export. Older entries already in Power Monitor's history are recovered on startup.
- Source changes reset source-specific sensor selection but preserve recorded energy and tariff. No duplicate integration across source transitions.

### External LibreHardwareMonitor setup (optional legacy mode)

1. Download [LibreHardwareMonitor](https://github.com/LibreHardwareMonitor/LibreHardwareMonitor/releases) and extract it to a permanent directory such as `C:\Path\To\LibreHardwareMonitor\`.
2. Run LibreHardwareMonitor with administrator privileges where needed to expose CPU and GPU power sensors.
3. Enable **Options → Remote Web Server → Run**, use port **8085**, and restrict its listening interface to the loopback address `127.0.0.1` (where supported). Do not expose the sensor-control API to the network. The current Power Monitor integration expects the local endpoint `http://127.0.0.1:8085/data.json` without authentication.
4. Enable LibreHardwareMonitor's own Windows startup option if continuous monitoring after sign-in is desired. Keep Power Monitor's tray startup enabled separately.
5. In Power Monitor, open Settings, choose **LibreHardwareMonitor (external local API)**, then Apply source / refresh sensors. Review the CPU and GPU readings and select non-overlapping sensors. GPU board power takes priority; GPU package power is an incomplete fallback when board power is unavailable.

Power Monitor logs power sensors itself, so LibreHardwareMonitor's native CSV logging is not required. The source must remain running. This external API mode does not bundle or install the separate LibreHardwareMonitor GUI; use integrated mode to avoid that dependency.

### History and CSV compatibility

All supported sources contribute to the same persistent `%APPDATA%\PowerMonitor-v3\history.jsonl` energy ledger. Only one selected source is integrated at a time; gaps in readings and source changes are excluded. The rolling 24-hour/7-day/30-day view is retained. The Calendar history table reconstructs months, years and lifetime totals from all saved intervals, not only the most recent 30 days. Cost is recalculated at the current tariff (historical billing rates are not stored). Monthly grouping uses the Windows local timezone.

LibreHardwareMonitor raw power-sensor logs are saved automatically in `%APPDATA%\PowerMonitor-v3\sensor-logs\libre\YYYY-MM-<layout>.csv`. For example:

```csv
Date,Time,CPU Package Power [W],GPU Total Board Power [W]
01.12.2026,12:00:00.000,70.000,180.000
```

The date, time and wattage header conventions match HWiNFO's CSV parser, but the available sensors and column order may differ. The app creates a new file when the month or sensor layout changes; it never appends LibreHardwareMonitor rows to HWiNFO's own CSV. Existing Power Monitor history is preserved, but previously unrecorded external CSV files are not automatically imported. Raw logs are retained and can grow over time; back up or archive older raw CSV files as needed. The energy ledger is separate from the raw CSV archive. Sensor timestamps for the LibreHardwareMonitor API are based on successful local fetches; the endpoint does not expose a per-sample timestamp.

## v3.3.0

- Redesigned, animated dashboard: live power gauge that shifts colour with load (teal → amber → red), counting numbers, live sparkline, animated 24-hour chart with hover tooltips, animated component breakdown bars, staggered card entrance, slow aurora background and smooth settings panel. The browser tab title shows current watts. Respects the system "reduce motion" setting.
- No changes to data collection, storage, settings or the update mechanism; existing settings and history carry over.

## v3.2.0

- Freshness follows new timestamps instead of a fixed 30-second wall-clock threshold; the default no-new-reading grace period is 120 seconds (30–600 configurable). Diagnostics show sensor timestamp, row arrival, CSV modification time and observed cadence. A repeated row is not recorded twice; gaps and clock jumps are excluded from integration.
- Native tray menu: Open overview, Start on boot (at Windows user sign-in), Automatically install updates, Check for updates now, Exit Power Monitor. Both opt-in switches default off. Automatic startup opens no browser window.
- Multi-size executable/tray/browser icon (16–256 px, 15 sizes). Tray registration is retried and restored after Explorer restarts.
- Settings and recorded consumption remain in `%APPDATA%\PowerMonitor-v3`.

## Build locally (no GitHub Actions)

Install Go 1.23+, Python 3 with Pillow (`python -m pip install Pillow`), and the .NET 8 SDK or newer SDK capable of targeting .NET 8. The build needs internet access to restore the pinned NuGet package, .NET runtime and upstream notices.

From the repository directory on Windows:

```powershell
powershell -ExecutionPolicy Bypass -File .\build.ps1
```

The script generates the icon, publishes the self-contained Windows x64 sensor helper, packages it inside the executable, runs the Go tests, builds dist/PowerMonitor.exe and prints its SHA-256 digest. A plain Go-only build without the generated helper archive is not a full integrated-sensor release.

Optional local HWiNFO exports used for integration checks are not part of this public repository. Synthetic tests run without them. Go tests and Windows cross-compilation of the host can be performed without a published helper; the .NET sensor build and physical hardware access must be verified on Windows before publishing a release.

## Releases and self-updates

Publish a stable GitHub Release tagged `vMAJOR.MINOR.PATCH`, with an asset named **PowerMonitor.exe**. The app checks this repository's latest stable release on request, and every six hours when automatic updates are enabled. It checks GitHub's SHA-256 asset digest, refuses missing or mismatching digests, stops the server gracefully, replaces the executable only after exit and relaunches silently. It retains a `.previous` backup and attempts rollback if launching the new executable fails. Use a user-writable permanent directory, not Program Files. Updates are not enabled by default. Windows tray, startup and installation behavior require live Windows testing.

Example manual release with GitHub CLI (authenticated as repository owner):

```powershell
gh release create v3.6.0 .\dist\PowerMonitor.exe --title 'Power Monitor v3.6.0' --notes 'PawnIO setup and repository cleanup'
```

## HWiNFO logging

Keep HWiNFO sensors and CSV logging running, and select the active CSV file in the dashboard. HWiNFO's own startup/logging settings are separate from this app's start-on-sign-in option. No data is invented while logging is stopped. If a stale warning persists, check the last logged timestamp and CSV modification time shown in the overview.

### Automatic CSV logging at Windows sign-in (HWiNFO Pro)

Automatic sensor logging through command-line arguments requires a licensed HWiNFO64 Pro installation. The free edition can start automatically, but CSV logging must be started manually. See the [official HWiNFO command-line reference](https://www.hwinfo.com/forum/threads/supported-command-line-parameters-in-hwinfo64-pro.8549/).

**1. Configure HWiNFO**

HWiNFO should start with its Sensors window visible so that you can inspect readings whenever needed, while CSV logging continues in the background.

| HWiNFO setting | Recommended value |
| --- | --- |
| Sensors-only | Enabled |
| Minimize Sensors on Startup | **Disabled** |
| Minimize Sensors instead of Closing | Enabled |
| Minimize to Tray | Enabled |
| Auto Start | Disabled when using the separate scheduled task |

You can minimize HWiNFO to the notification area and reopen its Sensors window from the tray without interrupting logging.
- Disable HWiNFO's built-in Auto Start if creating the separate scheduled task below. Otherwise, two startup mechanisms may race and HWiNFO may start without the logging arguments.
- Alternatively, keep built-in Auto Start and edit the existing HWiNFO task in Windows Task Scheduler to use the logging arguments below. Do not configure both tasks.

**2. Create the scheduled task**

Open PowerShell as Administrator under the Windows account that will run HWiNFO. Replace the two example paths with your own executable and desired CSV location. Use a permanent, writable log directory.

```powershell
$exe = 'C:\Path\To\HWiNFO64\HWiNFO64.exe'
$csv = 'C:\Path\To\Logs\Hwinfostatistics.CSV'
$taskName = 'HWiNFO Auto Logging'
$user = "$env:USERDOMAIN\$env:USERNAME"

if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) {
    throw 'Set $exe to the actual HWiNFO executable or supported launcher path.'
}
New-Item -ItemType Directory -Force -Path (Split-Path -Parent $csv) | Out-Null

$action = New-ScheduledTaskAction `
    -Execute $exe `
    -Argument ('-l"{0}" -poll_rate=5000' -f $csv) `
    -WorkingDirectory (Split-Path -Parent $exe)

$trigger = New-ScheduledTaskTrigger -AtLogOn -User $user
$settings = New-ScheduledTaskSettingsSet `
    -ExecutionTimeLimit ([TimeSpan]::Zero) `
    -AllowStartIfOnBatteries `
    -DontStopIfGoingOnBatteries `
    -StartWhenAvailable `
    -MultipleInstances IgnoreNew

$principal = New-ScheduledTaskPrincipal `
    -UserId $user -LogonType Interactive -RunLevel Highest

Register-ScheduledTask -TaskName $taskName `
    -Action $action -Trigger $trigger -Settings $settings `
    -Principal $principal -Force
```

This runs HWiNFO at user sign-in (not before login), in the interactive desktop session, with elevated privileges and no recurring UAC prompt for an administrator account. In Task Scheduler, the corresponding security option is **Run only when user is logged on**. The Sensors window should be visible when the minimization-on-startup option is disabled. The 5-second polling interval (`-poll_rate=5000`) is a reasonable default for continuous power monitoring with less polling and disk-write overhead than a 2-second interval. Use `2000` if finer sampling is preferred. Actual overhead depends on the hardware and enabled sensors.

For installations that require the dedicated HWiNFO launcher, use the supported launcher or batch entry point that forwards the command-line arguments. See [HWiNFO's startup guidance](https://www.hwinfo.com/forum/threads/auto-logging-save-to-file.10641/). The filename must immediately follow `-l`, as in `-l"C:\Path\To\Logs\Hwinfostatistics.CSV"` ([author's example](https://hwinfo.com/forum/threads/auto-logging-to-a-specific-drive-and-csv.10469/)). Keep the default CSV format.

**3. Start and verify**

Exit any existing HWiNFO instance first, then run:

```powershell
Start-ScheduledTask -TaskName 'HWiNFO Auto Logging'
Get-ScheduledTask -TaskName 'HWiNFO Auto Logging'
Get-ScheduledTaskInfo -TaskName 'HWiNFO Auto Logging'

# Verify that new CSV rows appear (Ctrl+C to stop watching).
$csv = 'C:\Path\To\Logs\Hwinfostatistics.CSV'
Get-Content -LiteralPath $csv -Tail 1 -Wait
```

#### Troubleshooting: HWiNFO does not open a window

A successful `Start-ScheduledTask` command does not guarantee that the application launched successfully. Check the task result, process and configured action:

```powershell
Get-ScheduledTaskInfo -TaskName 'HWiNFO Auto Logging' | Format-List *
Get-Process HWiNFO* -ErrorAction SilentlyContinue
(Get-ScheduledTask -TaskName 'HWiNFO Auto Logging').Actions | Format-List *
```

If the task already exists but was configured to run non-interactively, update its principal from an elevated PowerShell session under the intended Windows account. There is no need to recreate the task or change the CSV path:

```powershell
$principal = New-ScheduledTaskPrincipal `
    -UserId "$env:USERDOMAIN\$env:USERNAME" `
    -LogonType Interactive `
    -RunLevel Highest

Set-ScheduledTask -TaskName 'HWiNFO Auto Logging' -Principal $principal
```

Exit the existing HWiNFO instance, ensure **Minimize Sensors on Startup** is disabled, then retry `Start-ScheduledTask -TaskName 'HWiNFO Auto Logging'`. If it still does not launch, inspect `LastTaskResult`, confirm the executable or launcher path and logging arguments, and verify that the HWiNFO Pro license is active.

Power Monitor's own silent startup is independent of HWiNFO: Power Monitor can remain in the tray while HWiNFO displays its Sensors window.

**4. Configure Power Monitor**

- In the dashboard settings, select CSV mode and enter the same CSV path used in the task.
- Right-click the Power Monitor tray icon and enable **Start on boot (at Windows user sign-in)**.
- Keep PowerMonitor.exe in a permanent, user-writable directory, for example `C:\Path\To\PowerMonitor\PowerMonitor.exe`.
- Verify that the sensor timestamp advances and live power updates. A short wait during startup is normal.

HWiNFO may replace the fixed-name CSV on restart rather than append to it. Power Monitor keeps its own recorded consumption history separately in `%APPDATA%\PowerMonitor-v3`. Back up the raw CSV separately if you need to retain it. Neither application records consumption while Windows is off.

**5. Remove the custom startup task (optional)**

```powershell
Unregister-ScheduledTask -TaskName 'HWiNFO Auto Logging' -Confirm:$false
```

This removes future scheduled launches; it does not stop an already running HWiNFO instance. Disable Power Monitor startup separately from its tray menu.
