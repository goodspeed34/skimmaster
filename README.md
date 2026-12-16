# Skim Master

## Slice 8 · Run the bundled station

Extract the release ZIP into its own directory. On Windows, run these commands there.

```powershell
.\skimmasterd.exe --verify-decoders
$station = Join-Path $env:LOCALAPPDATA 'SkimMaster\Station'
.\skimmasterd.exe --dir $station
```

On first launch open http://127.0.0.1:8080/setup and enter the token displayed by the daemon. For terminal setup add `--wizard`. The packaged receiver is selected by `@bundle`. Both forms offer editable presets from 160 m through 10 m when the corresponding binaries are in the adjacent decoders directory. The default tone receiver is for testing. Choose a recording or a live receiver for real spots. Preview coverage before saving. Only channels fully inside the capture run.

For recording playback, copy [the native example](configs/15m-native.example.json) to a **new** station directory as config.json. Put the recording alongside it or change receiver.file to its absolute path. Use `--dir` with that directory. The example follows the earlier test dial of 21.080 MHz for FT4. The wizard uses 21.140 MHz for 15 m FT4. Both that dial and 21.0946 MHz WSPR fall outside this recording. Live decoder timing follows the computer clock, so accelerated, looped or arbitrarily started playback may miss digital signals. Use the timestamped test for offline checks.

Inspect `/channels` for the latest call per stream, `/workers` for completed and skipped slots and audio gaps, `/noise` for received levels, and `/config` for adapter verification. The overview and spot exports use the normal validated event stream.

See [Native adapter build and test instructions](decoders/README.md) for discovery order, known-answer tests, engine limitations and source redistribution. Skim Master and the original adapter code are licensed under GPL-3.0-or-later. EasySpyServ remains GPL-3.0-only. Bundles include upstream notices and source.zip.

## Slice 7 · Run a station from source

Build skimmasterd and EasySpyServ from the paired checkouts. Use EasySpyServ commit 2431b123c1053c0850bb7e407d3a8145aa100130 in the sibling easyspyserv directory. This commit includes the shared protocol package.

```powershell
go build ./cmd/skimmasterd
$station = Join-Path $env:LOCALAPPDATA 'SkimMaster\Station'
New-Item -ItemType Directory -Force "$station\bin"
go build -o "$station\bin\easyspyserv.exe" easyspyserv/cmd/easyspyserv
.\skimmasterd.exe --dir $station
```

On first launch open the loopback /setup URL printed in the terminal and enter the one-time setup token. Choose the tone source to start without hardware. Add decoder rows, preview coverage and save. Reload the console at the configured address after the setup listener closes. The default web listener is 127.0.0.1:8080. For terminal setup use `--dir $station --wizard`. Type SAVE to replace the entire configuration. An existing invalid configuration is preserved unless explicitly replaced. Protect this directory with a private Windows ACL.

Subsequent launches need only --dir. The aliases --state-dir and --config-dir are equivalent. Relative binaries, recordings and sink paths resolve from that directory. --config retains legacy working-directory resolution. Use --check for an offline estimate, --diag for live measurements, and /channels for actual connection state. Keep credentials in environment variables. The directory lock permits one running owner. state.json records process lifecycle only.

### 15 m RF64 playback

[Recording example](configs/15m-recording.example.json) uses the SDR Console metadata center of 21,038,400 Hz at 96 kS/s. Its nominal interval is 20,990,400–21,086,400 Hz. Set receiver.file to the local recording path, or place it next to config.json. In a separate empty station directory build EasySpyServ as above, then run

```powershell
go build -o "$station\bin\mockdecoder.exe" ./testdata/mockdecoder
Copy-Item configs/15m-recording.example.json "$station\config.json"
.\skimmasterd.exe --dir $station --check
.\skimmasterd.exe --dir $station
```

The recording loops. CW receives 80 kS/s IQ at 21.035 MHz. FT8 and FT4 receive separate 12 kS/s mono USB streams at 21.074 and 21.080 MHz. WSPR remains outside coverage. Mock decoders generate synthetic events even on live recordings. Replace each command with a compatible external decoder for real results. Do not report mock spots to external services. For an optional playback test set SKIM_TEST_RECORDING to an absolute path and run `go test -count=1 -run 'TestBandPlayback|TestStationDirectory' ./cmd/skimmasterd`.

### Multi-channel operation

A receiver object enables channel planning. Every decoder needs an input with type, frequency_hz, bandwidth_hz and sample_rate. AF also needs sideband. Use signed 16-bit raw samples. For IQ the sample rate determines the full DDC window and bandwidth_hz describes the usable portion. For USB request 300 through 300 + width Hz above the dial. LSB mirrors that interval below it. Only complete windows qualify. Exact requests share one TCP connection and independent worker queues. Reserve one of the 64 possible slots for FFT when enabled.

Use frequency-only profiles with receiver mode. Legacy profile decoder lists still work without a receiver object. Schedule guards and --resume-schedule continue to apply. The setup schedule field accepts daily UTC windows separated by |, for example `day,14.1 MHz,07:00,18:00 | night,7.1 MHz,18:00,07:00`.

Managed devices include tone, wav, rtl, rtl_tcp, hackrf and extio using device-default gain. Specify receiver.file for recordings, upstream for rtl_tcp, and dll and extio_host for ExtIO. Install required device tools separately. The supervisor generates a fresh credential on each launch. The data listener remains private to loopback.

For external operation choose external, specify the data address and nominal center/rate, and clear control_addr for fixed coverage. To authorize retuning, set control_addr to the HTTPS control origin or a literal loopback IP:port and provide EASYSPYSERV_CONTROL_TOKEN to both processes. Retuning disconnects **all** existing SDR clients. Use a dedicated station receiver and one scheduling authority. WAV recordings remain fixed. See [the control API](../easyspyserv/docs/protocol.md).

## Slice 2 — Decoder pipeline

Skim Master routes live Spy Server samples to independently supervised decoder processes.

| Input | Decoder | Sample format |
| --- | --- | --- |
| IQ | CW | Interleaved signed 16-bit IQ |
| AF | FT8 and SSTV concurrently | Mono signed 16-bit PCM |

Each decoder has a bounded queue that drops the oldest waiting samples when full. A slow decoder leaves acquisition and other workers free to continue. If a write to a decoder's stdin blocks for 10 seconds by default, the supervisor restarts that decoder.

Live **stdout** prints readable UTC decode lines and status messages. Routine slot completions and continuous noise readings stay off the terminal. Use `--json` for the complete NDJSON event stream, including when redirecting to scripts. Each event identifies its decoder, connection generation and process session. Spots include the resolved RF frequency in Hz. **stderr** carries service logs and decoder diagnostics.

## Try the mock decoders

Use the sibling EasySpyServ checkout with the shared protocol package described in [AGENTS.md](AGENTS.md). Start its synthetic tone source on `127.0.0.1:5555`. From the Skim Master directory, run

```sh
go build ./cmd/skimmasterd
go build -o ./mockdecoder ./testdata/mockdecoder
./skimmasterd -config config.mock.json
```

On Windows, use `-o mockdecoder.exe` for the second command and run `.\skimmasterd.exe -config config.mock.json`.

The mock decoders emit synthetic events. The default `config.json` runs without decoders. Use the bundled adapters or specify external binaries.

## Slice 3 — Embedded monitoring console

Start the daemon with the mock configuration above, then open [Overview](http://127.0.0.1:8080/). The console is built into the executable. Open Station settings on the local computer to edit reception. Workers shows queue depth, restarts and the latest decoder diagnostics. Noise reports the last 120 readings for eligible inputs in dB. Config masks unrecognized arguments. SNR and WPM appear when supplied by a decoder.

The console retains 200 recent spots in memory. A slow browser can miss updates and receive a replacement snapshot. UI drops are separate from receiver frame drops. The console output format is independent of the web display.

| Setting | Default | Purpose |
| --- | --- | --- |
| `web_addr` | `127.0.0.1:8080` | Literal IPv4 or bracketed IPv6 address and port. Use an empty string to disable HTTP. |
| `web_auth` | `false` | Require HTTP Basic Auth on every page, asset and event stream. |

Use `./skimmasterd --web-addr=127.0.0.1:8090` to override the JSON listener or `./skimmasterd --web-addr=` for headless operation. On Windows use `.\skimmasterd.exe`.

### Remote access

Prefer a loopback listener behind a TLS reverse proxy. Enable `web_auth` and supply nonempty `SKIMMASTER_WEB_USER` and `SKIMMASTER_WEB_PASSWORD` through the service environment. Non-loopback listeners require authentication at startup. Never expose the plain HTTP listener directly to the Internet. Restrict backend access to the proxy, forward the Authorization header, disable buffering on `/events`, and set the proxy read timeout above the 15-second heartbeat interval.

The console displays decoder messages and stderr previews. Keep secrets out of decoder output.

## Slice 4 — Operator setup

Build both commands with Go 1.27.5 or later. Put the adapter and selected decoder executables in the daemon service PATH. The daemon itself has no new Go module requirements.

    go build -o skimmasterd ./cmd/skimmasterd
    go build -o skimadapter ./cmd/skimadapter
    ./skimmasterd -config configs/skimmaster.example.json

The example selects one 14.074 MHz USB receiver with 12 kHz signed PCM and FT8 enabled. Change the receiver frequency and enable the matching profile for the signal being monitored. All AF workers share that carrier. Each wrapper runs its decoder directly. On Windows use .exe filenames.

| Profile | Required external program | Input and behavior |
| --- | --- | --- |
| CW | [libmorsedec](https://github.com/goodspeed34/libmorsedec) morsedec-iqlive | Set -iq-rate to the actual receiver IQ rate. Runs -F s16 -r RATE -a -j. Extracts calls following CQ or DE, signed frequency, SNR and WPM. For timestamped reports the candidate must remain stable across at least 2.5 seconds of channel updates. Short calls may be missed. |
| FT8 | [WSJT-X](https://wsjtx.sourceforge.io/) jt9 | Invokes jt9 -8 on 15-second UTC-aligned WAV files. Parses standard tilde-marked free text with a transmitting callsign. |
| WSPR | WSJT-X wsprd | Invokes wsprd -f 0 on two-minute UTC WAV files. Zero dial yields an audio offset in MHz for conversion to Hz. Use USB. |
| SSTV | [colaclanth/sstv](https://github.com/colaclanth/sstv) | Runs sstv -d INPUT.wav -o OUTPUT.png on five-minute blocks. Use -images to select a writable directory. Emits a status with the saved path and a completion spot at the nominal 1900 Hz tone with UNKNOWN identity. |

For example, select CW with adapter arguments `["-mode","CW","-iq-rate","192000"]`. For the other profiles use `["-mode","FT8"]`, `["-mode","WSPR"]` or `["-mode","SSTV","-images","images"]`. Programs must resolve in PATH, including libmorsedec runtime DLLs on Windows. Use a synchronized system clock. The AF adapter requires exactly 12000 samples/s. It aligns the first weak-signal block using wall time and relies on uninterrupted PCM thereafter. Restart after sample loss or retuning. Noise values are input RMS in dBFS, including signals. They are not calibrated receiver noise estimates.

These profiles need on-air validation before deployment. Unusual callsigns and nonstandard decoder output can be skipped. SSTV transmissions crossing block boundaries can be missed. The wrapper checks the PNG header and does not identify the sender. Monitor image directory growth. Keep credentials out of decoder diagnostics.

### Spot outputs

Both outputs are optional. Add this object to the top-level JSON configuration and replace the example station with your own callsign.

```json
"sinks": {
  "file": "spots/received",
  "format": "ndjson",
  "max_bytes": 10485760,
  "telnet": "127.0.0.1:7300",
  "station": "BI1XJT"
}
```

Empty file or telnet strings disable those outputs independently. File is a prefix. Records append to a UTC day file such as received-20261214.ndjson. At the size limit the previous file receives a timestamp suffix. Select adif for ADIF records. These represent received spots, not confirmed contacts. Set an external retention policy for old files. Give each daemon its own prefix.

Connect a local logging client to the configured TCP port for a read-only CRLF DX feed. The feed accepts up to 32 loopback clients, ignores commands, and excludes UNKNOWN SSTV spots. There is no login prompt, history replay or upstream reporting. UI sink drops include queue evictions and output failures. File health reflects the last attempted write. Check directory permissions and free space if it reports an error.

### Linux service and TLS

Install skimmasterd and skimadapter under /usr/local/bin. Install the desired decoder binaries in the system PATH. Copy the example to /etc/skimmaster/config.json and adjust it. Install deploy/skimmasterd.service in /etc/systemd/system. The dynamic service user writes relative paths under /var/lib/skimmaster.

    sudo systemctl daemon-reload
    sudo systemctl enable --now skimmasterd
    sudo journalctl -u skimmasterd -f

For remote monitoring, set web_auth to true. Set SKIMMASTER_WEB_USER and SKIMMASTER_WEB_PASSWORD in /etc/skimmaster/skimmaster.env with root-only permissions. Keep the listener on loopback and use deploy/Caddyfile with your TLS hostname. Restart the daemon after changes.

### Windows notification area

    go build -ldflags="-H=windowsgui" -o skimmasterd-tray.exe ./cmd/skimmasterd
    go build -o skimadapter.exe ./cmd/skimadapter
    .\skimmasterd-tray.exe --tray -config configs\skimmaster.example.json

Use the icon menu for Open Web Console, Status Summary and Quit. Double-click opens a local console. Open is disabled for headless or non-loopback listeners. Use the console build for interactive stdout diagnostics. Enable a file sink when running without stdout.

### Release checks

The parity workflow recreates the sibling EasySpyServ checkout from the pinned upstream commit. Run go vet ./..., go build ./cmd/skimmasterd and go test -race -count=5 ./... on Linux and Windows. Verify all four CGO-disabled builds and process-tree teardown before tagging v0.1.0.

## Slice 5 — Receiver rotation, noise and exports

Skim Master operates **one receiver target at a time**. [The weekly example](configs/schedule.example.json) uses the mock decoder from the setup above. Start two EasySpyServ instances on loopback ports 5555 and 5556 to exercise both targets. Change the profile addresses to your own receivers as needed.

    ./skimmasterd -config configs/schedule.example.json --check
    ./skimmasterd -config configs/schedule.example.json --at 2026-12-12T01:00:00Z
    ./skimmasterd -config configs/schedule.example.json
    ./skimmasterd -config configs/schedule.example.json --profile day

The first two commands validate settings and print a JSON preview without opening listeners, connecting to receivers or launching decoders. The third runs automatically. The fourth pins the day profile until restart. Use `--profile base` to pin the original settings. On Windows use `.\skimmasterd.exe`. Validation checks config and web authentication requirements. It does not test radio reachability or decoder installation.

### UTC schedule

- Put named targets in `profiles`. Each inherits the base receiver address, frequency in Hz, sideband and decoder selection unless overridden. The optional `decoders` array lists exactly the decoder IDs to enable, including previously disabled definitions. An empty array disables all decoders.
- Each schedule rule uses `profile`, `start` and `end` in 24-hour UTC HH:MM. Include the start minute and exclude the end. Leave out `days` for daily use or list three-letter weekdays. An overnight window belongs to its starting day. Overlaps, equal endpoints, duplicate names and unknown decoder IDs fail validation.
- The base settings cover gaps. The daemon evaluates the clock once per second. At a switch it cancels the old stream, drains owned frames, joins decoder supervisors and starts a fresh connection. Expect a brief acquisition gap. HTTP, SSE and reporting sinks stay up. The new generation resets receiver, worker and noise statistics. The console keeps recent spots labeled by profile.
- The schedule uses fixed UTC windows. Update times manually for seasonal changes to sunrise and sunset.

### Noise and spot history

Noise uses up to 120 readings per decoder. After eight prior samples, the baseline is their median. MAD is the median absolute deviation. A rise of at least 6 dB in one sample and at least the greater of 9 dB or six MADs above baseline triggers a spike. Smaller sustained deviations beyond 3 dB or three MADs trigger elevated or quiet states after three samples. Recovery also requires three samples. These are relative changes, not a diagnosis of interference or propagation.

Set `dedup_window` to a duration such as `60s` (default zero, maximum 24h). The console groups repeated spots with the same profile, case-insensitive callsign, mode and exact RF Hz within that interval of the last hit. A hit updates the latest record and count. Only the most recent 200 groups are retained. Raw stdout, file logs and local cluster reports remain independent. Grouped views refresh once per second.

Download the console snapshot at `/spots.json`, `/spots.csv` or `/spots.adi`. Filter by `callsign`, `mode`, `profile` or `limit` (1–200), for example `/spots.json?mode=FT8&profile=day&limit=25`. JSON and CSV include timestamps, Hz, profile, decoder, metrics and hit count. ADIF exports one record per displayed group with a valid callsign. These snapshots are best-effort UI history and require the web listener.

### Live diagnostics

Run `./skimmasterd --diag` with the same configuration and loopback address as the running daemon. For a remote deployment, request `/diag` through the authenticated TLS proxy. The overview rail reports per-stream frames/s, decoder input bytes/s, cumulative drop percentage, event counts, clock state and next transition. Workers shows per-decoder counts. Use `--check` for offline validation.

Linux reports the kernel time synchronization flag. Other platforms report unknown until an optional `time_reference` is configured. To compare against a trusted local SNTP server, set this field to its literal IP and UDP port, for example `192.0.2.10:123` with the address replaced. With HTTP enabled the daemon samples that server once a minute, flags offsets of one second or more and never adjusts the clock. No reference server is contacted by default.

## Slice 6 · Schedule control and bounded downloads

The schedule example keeps both guards at their default of zero. Set `schedule_min_dwell` to `"5m"` to hold the current receiver for at least five minutes. Set `schedule_cooldown` to `"10m"` to prevent returning to a departed profile for ten minutes. Both accept durations from zero through 24 hours. The longer remaining guard wins. Expired windows are skipped. History resets on restart.

    .\skimmasterd.exe -config configs/schedule.example.json --check --profile day
    .\skimmasterd.exe -config configs/schedule.example.json --profile day
    .\skimmasterd.exe -config configs/schedule.example.json --diag
    .\skimmasterd.exe -config configs/schedule.example.json --resume-schedule

Run the last two commands from a second terminal. The CLI requires the same literal loopback address and credentials as the running console. When using a different port, supply the same --web-addr option. Alternatively use **Resume schedule** on /config. TLS proxies must preserve the public Host and Origin. The action clears only the current process override and respects both guards. With no rules it returns to base. With the listener disabled restart without --profile.

The offline check validates the configured listener and authentication policy without testing port availability or measuring live health. Use /diag or --diag for observed cadence, clock state, pending guards and counters. Profile counters reset on receiver replacement. UI, reporting and transition counts span the daemon lifetime. Windows clock synchronization is unknown without a configured reference.

Use the overview export form or combine mode, callsign, profile, limit and inclusive UTC since filters, for example `/spots.csv?mode=CW&since=2026-12-14T00:00:00Z`. The latest grouped observation determines eligibility. Downloads retain complete records within 200 groups and 1 MiB. Inspect X-SkimMaster-Records and X-SkimMaster-Truncated. Queries are limited to 4096 bytes with one value per filter. Eight concurrent downloads are allowed. Retry later on HTTP 429.

### Pending native release checks

Run these on both Linux and macOS before release. Cross-builds alone do not exercise process groups.

    go vet ./...
    go test -race -count=5 ./...
    go test -race -count=20 -run '^TestProcessTree$' ./internal/worker

Verify descendant termination during watchdog recovery, profile replacement and daemon shutdown on each host.

## Choosing installed decoders

Setup lists adapters by mode, name, version and engine. Keep packaged adapters in decoders/ and place additional trusted executables in decoders/local/ beside skimmasterd. Opening setup runs these programs with --capabilities. Install only programs you trust. Restart setup to rescan. Choose a decoder and click Add selected decoder, then set its frequency. Uncheck presets to disable them. Receiver paths and ports are under Advanced. Set weekly tuning separately in Scheduler after first run. WAV setup reads the sample rate automatically.

Run an adapter with --metadata or --capabilities to print one JSON object, for example `{"name":"My decoder","version":"1","engine":"DSP","modes":["FT8"],"format":"s16","rate":"12000"}`. By default setup supplies --sample-rate and --bandwidth plus --mode ft8 or ft4 for those modes. Set "arguments":"none" for raw stdin programs accepting no arguments. Additional adapters save an explicit path. The standard bundled presets stay portable.

## Receiver setup

Select the source, then use **Test receiver** before saving. Managed tests briefly open the device and check the Spy Server handshake. External tests connect without retuning. Neither saves changes or starts decoders. Close other applications using the device first.

On Windows, place trusted ExtIO DLLs in the extio folder next to skimmasterd.exe. The x64 bundle includes both hosts. Install vendor dependencies separately. Listing files reads DLL headers only. Selecting or refreshing a plugin runs vendor code in the matching host.
Managed **Test receiver** requires a spectrum frame. The RTL sources start at 100 MHz and 2.4 MS/s. Local RTL-SDR requires rtl_sdr on PATH. RTL over TCP needs a running rtl_tcp endpoint. HackRF requires hackrf_transfer on PATH and 2–20 MS/s. Test failures include device diagnostics when available.

### ExtIO capability picker

Choose a trusted plugin under ExtIO to load advertised sample rates and optional AGC and gain controls. Refresh capabilities repeats the isolated query and resets gain and AGC to device defaults. Some DLLs require open hardware or do not enumerate settings. Enter the rate manually in that case. The classic host accepts centers through 2147483647 Hz. Actual tuner coverage can be narrower and must be checked with Test receiver. Discovery runs plugin code without calling OpenHW or StartHW.

Windows amd64 release builds require Visual Studio x86 C++ build tools and Clang. Both helpers use decoders/extio/host.c, derived from EasySpyServ under GPL-3.0-only. Place vendor DLLs next to the installed helpers. Leave vendor dependencies in place when upgrading both hosts.

### FTx Messages

Open /messages for the last 200 FT8, FT4 and WSPR decodes in receipt order, including repeated transmissions. Received UTC is the daemon arrival time. Audio Hz is the decoded offset, RF kHz includes the carrier and sideband. A dash indicates unavailable SNR. The view is in memory and the live telemetry tap may drop updates under load.

Spot NDJSON now includes the full decoded message when available. A decoded payload with no identifiable transmitter uses type decode with message and offset_hz instead of inventing a callsign. Only callsign spots enter exports and reporting sinks. The bundled FT library supports standard and nonstandard calls, free text and telemetry. Unresolved hashed calls may appear as <...>. The console cannot recover unsupported encodings or signals missed by the decoder.

### FTx station map

The Messages tab uses an embedded [Natural Earth 1:50m](https://www.naturalearthdata.com/) country map. No external tiles or callsign lookups are requested. Select orange Maidenhead squares to see calls, or blue paths for the station pair and approximate distance. Zoom and drag to inspect crowded areas. World resets the view.

The last 200 received messages supply the four- and six-character locators. A directed FT8 or FT4 message links the two stations only when both have reported a grid in that window. WSPR reports supply locations. Paths use the latest available grid centers and represent the geographic short path, not a measured signal trajectory. No paths are inferred between unrelated CQ calls.

### Operating views
Open /overview for the station log, /messages for digital traffic, and /cw for live Morse copy. Hold rows freezes the display while reception continues. Resume live returns to the bounded latest data. Workers opens with running decoders selected. Choose Show all for diagnostics.

Use the matching native adapters for timing and CW text. Live slot UTC estimates the start of the received sample window. Received UTC is daemon arrival. FT8 and FT4 DT measures the estimated start relative to 0.5 s into that window. Audio buffering and clock error affect DT. FT SNR compares reconstructed tone energy to nearby median noise in a 2500 Hz reference bandwidth. It has not been calibrated against WSJT-X. WSPR reports wsprd timing and drift. A dash means unavailable.

CW sorts tracks by RF and displays the last 256 characters per track for up to 15 seconds after the latest update. Hover for the entire strip. Only recognized callsign spots reach reporting sinks.

The readable terminal prints only callsign spots for CW. Live text stays on /cw and is also available with --json. FT8, FT4 and WSPR show per-decode SNR on /messages and are excluded from background noise statistics.

Click a panel title or focus it and press Enter or Space to collapse or expand it. The console remembers each panel per page in the current browser when local storage is available. Folding leaves reception and live updates running. First-run setup reopens its panels on each form submission so validation remains visible.

CW callsign spots in Overview, CW Skimmer and the readable terminal use the nearest 0.1 kHz (100 Hz, ties round up). A repeat of the same callsign updates the latest UTC, SNR, WPM and hit count in place without another terminal line. A new callsign replaces the station on that frequency. The 200 most recently discovered CW frequency entries are retained until replaced, evicted or acquisition changes. Live copy, exports, --json and reporting sinks preserve measured RF.

### Station settings and Morse confirmation

Start with the bundled test tone to check connectivity, or choose your actual receiver in first-run setup. Select an HF band supported by your radio, click **Tune to Morse segment** and select modes. For recordings use the original center frequency. **Preview settings** shows the nominal capture span and enabled preset count. A test tone cannot produce real callsigns.

On the computer running Skim Master open **Station settings** at /settings. Change base tuning, enable an existing preset or add a bundled mode on a band. Expand the frequency beside a decoder to adjust the exact channel. Presets stay visible across scheduled tuning changes. Each row gives its band, center or dial frequency and listening span. Keep the automatic programs and default filters unless your receiver or decoder needs different settings.

**Review changes** leaves the running receiver untouched. **Save and restart reception** writes the active configuration file atomically and restarts the acquisition and decoder processes. The web console stays open. This clears manual overrides and guard history. A scheduled profile takes precedence over base tuning. Coverage is a preview, not a hardware test. The editor is local only and keeps the program paths, network policy and schedule definitions out of the form.

The bundled CW adapter looks for complete calls in CQ, DE, QRZ and TEST exchanges including directed calls such as CQ DX, CQ 20, CQ EU and CQ POTA. A qualifying call must remain stable for 2.5 seconds. Fast accepts one copy, Balanced requires two and Strict requires three within the recent transcript. These are local consistency checks, not proof of identity or license assignment. Settings use cw_copies (1–3, omitted or zero defaults to two). Third-party commands keep their own validation rules.

### Weekly tuning

Open **Scheduler** at /scheduler on the station computer. Add a named profile for each center frequency, then add windows and select the days they start. For example, set a 7.1 MHz profile from 18:00 to 07:00 every day and keep 14.1 MHz as the station base. The end is exclusive. Gaps use the base. Times are UTC, including overnight windows.

Use **Review schedule** to check the next changes, then **Apply schedule**. Application reconnects channels and decoder sessions while keeping managed EasySpyServ and the console running. Recordings and fixed external receivers cannot follow hardware retunes. Enable the desired decoder presets separately in Station settings.

Minimum stay delays departure. Return delay prevents switching back too soon. Use 0s to disable either or enter up to 24h. The preview shows rule boundaries before these limits and manual holds. **Hold profile** pins a saved target temporarily. **Resume schedule** clears the hold. **Pause automatic tuning** saves schedule_paused in config.json and retains all windows. Clear the checkbox and apply to enable them again.
