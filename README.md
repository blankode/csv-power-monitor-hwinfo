# Power Monitor

**v3.6.4 · Windows x64**

[Download latest release](https://github.com/blankode/csv-power-monitor-hwinfo/releases/latest)

Portable PC electricity monitoring with integrated LibreHardwareMonitor sensors, automatic logging and long-term energy statistics. Everything runs locally, with no cloud telemetry or required HWiNFO installation.

<img width="1221" height="1041" alt="Power Monitor dashboard" src="https://github.com/user-attachments/assets/2b6aeb2b-4d95-4578-9ead-6b271b3a8532" />

## Features

- Live estimated whole-PC wattage, component breakdown and power trend.
- Configurable electricity tariff (selected currency/kWh), hourly cost and consumption forecasts.
- Rolling 24-hour, 7-day and 30-day statistics, plus calendar-month, yearly and lifetime history.
- Automatic monthly power-sensor CSV archives and energy history exports.
- Automatic or manual sensor selection, with configurable additional hardware load and PSU efficiency.
- Native system tray, optional startup at Windows sign-in and automatic updates.
- Integrated LibreHardwareMonitor and optional HWiNFO CSV/shared memory or external LibreHardwareMonitor sources.

## Getting started

1. Download `PowerMonitor.exe` from [Releases](https://github.com/blankode/csv-power-monitor-hwinfo/releases) and place it in a permanent, user-writable directory.
2. Run the executable. Fresh installations default to **LibreHardwareMonitor (integrated)**.
3. If prompted, approve the official PawnIO driver installation and Windows UAC request. The tray also provides **Install / update PawnIO...** for later installation.
4. Open Settings, choose your currency, enter your electricity tariff and review the automatically selected sensors. Adjust estimated additional load and PSU efficiency if needed.
5. Enable **Start on boot (at sign-in)** and optionally **Automatically install updates** from the tray.

The integrated mode requires no separate monitoring application or .NET runtime installation. PawnIO is downloaded only with user approval, and the installer is checked against its official SHA-256 digest and Windows Authenticode signature. If sensors are still missing, try running Power Monitor as administrator or restart Windows if the installer requests it. If integrated CPU power is missing or remains at 0 W, run Power Monitor as administrator. To retain elevated access at sign-in, opt in to **Start on boot as administrator...** from the tray while running elevated. This replaces ordinary startup with a per-user interactive Windows task; enable only for a trusted executable in a protected location. Ordinary startup remains available and does not elevate the app.

## System tray

| Option | Function |
| --- | --- |
| Open overview | Open the local dashboard in your browser |
| Open data folder | Open the persistent history and CSV directory |
| Start on boot (at sign-in) | Launch Power Monitor automatically on Windows login |
| Start on boot as administrator... | Optional elevated startup, configured while running as administrator |
| Automatically install updates | Check for and install new stable releases |
| Check for updates now | Manually check for a new release |
| Install / update PawnIO... | Install the supported official hardware driver |
| Exit Power Monitor | Stop recording, sensor helper and local web server |

Closing the browser does not stop monitoring. Elevated startup status is cached in the background so opening the tray menu does not wait for Task Scheduler.

## Upgrading from v3.3.0

Use **Check for updates now** in the existing tray menu, or enable automatic updates. Intermediate versions are not required. The executable is replaced in place and the existing settings, history and startup preferences are retained.

Existing installations keep their selected sensor source. To use the new built-in monitor, open **Settings → Data source → LibreHardwareMonitor (integrated) → Apply source / refresh sensors** and complete PawnIO setup if prompted.

If an automatic update fails, exit Power Monitor and replace the old executable manually in the same location. Keep a backup of the existing executable and data directory. Direct update compatibility is supported by the v3.3.0 updater, but the complete v3.6.4 Windows build and in-place upgrade should be smoke-tested before publication.

## Currency and CSV exports

Choose a currency by code or name in the Electricity price card and save the local electricity tariff. ISO 4217 monetary currencies and units are supported offline; precious metals and reserved/test codes are excluded. Existing settings without a currency retain RON. Changing currency requires entering its tariff; no automatic exchange-rate conversion is performed.

Both history export buttons require selecting a currency before downloading. The saved tariff is filled in when the selected currency matches the dashboard; otherwise enter a tariff for the selected currency. The export recalculates costs from kWh, labels the cost and tariff columns with the selected currency code, and includes the code in the filename. Export choices do not change dashboard settings or recorded energy. Raw hardware CSV logging remains in watts and requires no currency selection.

## Data and accuracy

All history is stored under `%APPDATA%\PowerMonitor-v3`:

```text
settings.json
history.jsonl
sensor-logs/libre/YYYY-MM-<layout>.csv
```

**CSV controls:** In Settings, both LibreHardwareMonitor modes show the exact current raw CSV path, live file size in MB and bytes, and a Copy path button. Reset CSV file requires confirmation and permanently removes only the currently active raw archive; logging automatically recreates it on the next successful sample. Previous monthly/layout archives, calculated consumption history and settings are unaffected. Close other programs holding the CSV open if Windows refuses deletion.

Changing sensor sources preserves recorded consumption. Monthly LibreHardwareMonitor CSVs use HWiNFO-compatible date, time and wattage headers. The energy ledger is separate from the raw logs; previously unrecorded external CSVs are not automatically imported. Historical costs are recalculated using the current currency and tariff, and periods without readings are not counted as measured consumption.

Power Monitor estimates wall power from available non-overlapping component readings, extra hardware load and PSU efficiency unless a direct AC input sensor is available. PawnIO improves hardware access but does not guarantee every component exposes a power sensor. GPU package power may differ from board power. AMD's LibreHardwareMonitor package label can also represent a board-power reading; the dashboard keeps this measurement-scope caveat in diagnostics while displaying the normal live status when readings are valid. In integrated or external LibreHardwareMonitor mode, automatic CPU estimates with missing or zero package power pause calculated history; raw CSV readings remain available. Direct wall readings and intentional manual GPU-only selections are unaffected. Use a wall power meter for calibration.

Optional legacy sources: HWiNFO CSV mode requires active logging; shared memory mode requires HWiNFO shared memory support. External LibreHardwareMonitor API mode expects a running local endpoint at `http://127.0.0.1:8085/data.json`. Integrated mode does not require either external application.

## Build from source

Requirements: Go 1.23+, .NET 8 SDK, Python 3 and Pillow. Internet access is required to restore the pinned NuGet package, runtime and upstream notices.

```powershell
python -m pip install Pillow
powershell -ExecutionPolicy Bypass -File .\build.ps1
```

The build generates icons, publishes the self-contained sensor helper, embeds it in the Go application, runs tests and produces `dist\PowerMonitor.exe`. A Go-only build is not sufficient for integrated monitoring.

## Publishing a release

Build and test the full executable on Windows first, including integrated readings, PawnIO installation and a direct upgrade from v3.3.0. Publish a stable GitHub Release tagged `v3.6.4` with the exact asset name `PowerMonitor.exe`.

```powershell
# Verify the binary is within the existing updater's 100 MiB limit.
if ((Get-Item .\dist\PowerMonitor.exe).Length -gt 100MB) {
    throw 'Release exceeds the v3.3.0 updater size limit.'
}
Get-FileHash .\dist\PowerMonitor.exe -Algorithm SHA256
gh release create v3.6.4 .\dist\PowerMonitor.exe --title 'Power Monitor v3.6.4' --notes 'Multi-currency electricity pricing and currency-confirmed CSV exports' --latest
```

The updater requires a valid GitHub SHA-256 asset digest, a user-writable executable location and a download that completes within its 90-second timeout. Automatic checks run at startup and every six hours when enabled. No GitHub Actions are required.

## Third-party components

[LibreHardwareMonitorLib 0.9.6](https://github.com/LibreHardwareMonitor/LibreHardwareMonitor/tree/v0.9.6) is used unmodified under MPL-2.0; upstream licensing notices are included in the embedded helper. [PawnIO](https://pawnio.eu/) is installed separately using its official signed installer (currently pinned to 2.2.0).
