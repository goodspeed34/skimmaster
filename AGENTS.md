# Skim Master - AGENTS.md

## Commands (run before finishing any task)
- Build: `go build ./cmd/skimmasterd`
- Test with race detector: `go test -race ./...`
- Vet: `go vet ./...`

## Architecture
- Language: Go (single static binary). Reuse Spy Server wire types from `../easyspyserv/pkg/spyproto`. Do NOT duplicate protocol codecs.
- Data flow: `easyspyserv` handles SDR + DSP + USB/LSB demod.
  - IQ stream -> CW decoder subprocesses (`libmorsedec` wrapper).
  - AF stream -> audio-mode decoder subprocesses (FT8, SSTV).
- Decoders are external OS binaries managed via `os/exec`:
  - `stdin`: raw sample stream (IQ or AF) fed via bounded channel (drop oldest on backpressure, never block Spy Server reader).
  - `stdout`: strict NDJSON (one JSON event per line: `spot`, `status`, `noise`).
  - `stderr`: unstructured logs only, forwarded to service logger.
- RF frequency conversion lives in one place (`internal/router/freq.go`).

## Frontend Constraints (I2P Router Console / 2010s Industrial UI)
- Pure Go `net/http` + `html/template` + `//go:embed` in `internal/webui/`.
- Zero frontend build chain: NO Node.js, npm, Vite, React, Vue, Tailwind, or SPA routers.
- SSR for layout, navigation, read-only /config and loopback /settings. Use POST-Redirect-GET for edits.
- Single SSE endpoint (`/events`) for incremental spot `prepend` (capped row count) and telemetry. Future 2D Canvas spectrum updates must be throttled (pause on `document.visibilitychange`).
- Visual style: classic 3-column/left-sidebar router console, 1px crisp borders, 0-2px radius, compact 12-13px Tahoma/Microsoft YaHei + monospace tabular numbers. NO modern SaaS cards or drop shadows.

## Guardrails
- Never allocate unbounded queues or unbounded spot histories.
- Never modify existing regression tests to make failing code pass.
- Update this file whenever a convention changes.

## Test fixtures
- Use sibling EasySpyServ commit 2431b123c1053c0850bb7e407d3a8145aa100130 with pkg/spyproto already included.
- Use newFakeServer(t) in spyclient tests. Connect to s.addr and call s.disconnect() to force a reconnect.
- Build ./testdata/mockdecoder explicitly. Flags are -chunk (bytes), -delay (Go duration before each read), and -stall-after (chunks before indefinite stall). Kill stalled children with a context deadline. The fixture cycles spot/status/noise and reports the first byte of each chunk for drop tests.

## Slice 1 ownership and configuration
- Start skimmasterd with -config config.json. Durations use Go duration strings. Each queue accepts 1 to 256 frames.
- Run each spyclient.Client once. One consumer per stream owns every received *Frame until it calls Release exactly once. Do not access a released frame or its payload. Copy bytes before retaining them independently.
- Each stream preallocates queue capacity plus two frame descriptors for the reader and consumer. Payload buffers grow on demand. A full queue drops its oldest frame. When every descriptor is held, the reader discards the incoming payload and counts the drop.
- Generation increases after each successful handshake. Disconnect flushes queued frames. Only final shutdown closes the streams.

## Slice 2 routing and decoder contract

Route IQ to CW and AF to concurrent FT8 and SSTV workers. Each worker drops its oldest queued samples when full and restarts independently if a stdin write stalls. Use readable live console output by default and --json for complete daemon NDJSON. Keep service logs on stderr.

- Decoder definitions use unique id, mode (CW, FT8, SSTV), enabled, command and args. Launch directly without a shell. Enabled CW requires IQ, FT8 and SSTV require AF. No decoders are enabled in config.json.
- For a local example build with go build -o ./mockdecoder ./testdata/mockdecoder (use mockdecoder.exe on Windows), then run skimmasterd -config config.mock.json against EasySpyServ. All example commands are relative to the launch directory.
- One dispatch loop per source releases each Spy Server frame exactly once after synchronous fan-out, including stale, unsupported and unused frames. Sinks copy bytes before returning. CW gets interleaved I16 IQ, audio modes get mono I16 PCM. Samples are raw little-endian bytes without framing.
- Each worker owns queue_capacity (default 16, range 1..256) plus two reusable buffers. Evict oldest on saturation. Return buffers on eviction, completed or failed write, invalidation and shutdown. Never retain a source frame in a worker.
- RF math belongs in internal/router/freq.go. References and results must be 1..4294967295 Hz inclusive. Zero and negative references are invalid. Hardware limits may be narrower. IQ adds signed offset_hz to negotiated center. AF adds a nonnegative tone to carrier for USB and subtracts it for LSB. Zero offset is valid.
- Decoder stdout accepts one UTF-8 JSON object per line. A spot requires nonblank callsign and integer offset_hz, status requires string message, noise requires finite numeric db. Optional seq, bytes and first are diagnostic fields. Ignore blanks. Limit content to 65536 bytes excluding LF and optional CR in CRLF. Count malformed or oversized records once, drain through newline or EOF, and resume. Decoder stderr goes to rate-limited service logs.
- Decoder pipes always use NDJSON. Format live text only at the daemon output boundary, omitting noise and routine slot completions. Attach trusted decoder_id, mode, generation, session_id and UTC timestamp, plus rf_hz for spots. The bounded event queue holds 256 records and discards oldest first.
- A new TCP generation invalidates child sessions, clears stale queues and starts fresh workers on first samples. Each child gets a daemon-wide monotonic session_id. Reject obsolete events on admission and publication.
- Arm write_timeout (default 10s) only during stdin writes. A timeout terminates that child. Restart after unexpected exit with 250ms exponential backoff, 20% jitter, 30s cap and 10s healthy reset. Shutdown allows 2s for EOF before forced termination. Wait once per started child.
- Mock fault flags include -exit-after, -exit-code, -malformed-every, -oversize-every, -trailing-every and -offset-hz. Fault records precede the normal event. Run go test -race -count=5 ./... for Slice 2 acceptance.

## Slice 3 embedded console
- Embed templates and static assets from internal/webui. Parse HTML once. Use textContent for decoder values, a single EventSource per live page and no external frontend dependencies.
- Attach the 256-record drop-oldest telemetry tap before Manager.Run only when enabled. Keep stdout independent. Copy data into 200 spot and 120 per-decoder noise rings. Compute medians after unlocking. Optional spot metrics are snr_db and wpm. Capture the last 512-byte UTF-8-safe stderr preview before rate limiting.
- Limit /events to 64 subscribers with 32 pending messages each. Publish without waiting, reconcile missed deltas with a snapshot, and remove subscribers under the broker lock before closing their channels. Make closure idempotent.
- Clear the ordinary write deadline at SSE entry. Set a fresh 2s deadline per write and flush, then clear it. Send 15s pings. Signal shutdownCh before HTTP shutdown, allow 400ms then force-close. HTTP must stop in under 500ms independently of decoder grace.
- Validate literal listener IP and environment-only credentials before binding or acquiring samples. Require web_auth and a restricted TLS proxy for non-loopback deployment. Redact configuration by allowlist.
- Verify go test -race -count=5 ./... and go test -race -count=20 ./internal/webui.

## Slice 4 process groups, adapters and sinks
- Start every managed child in a dedicated POSIX process group or a Windows kill-on-close Job Object before user code starts. Preserve the single Wait owner. Terminate the group on worker exit, timeout, source change and shutdown.
- WSPR shares AF routing with FT8 and SSTV. External CLI adapters normalize stdout. Their diagnostics go to stderr. Never infer a station identity from SSTV pixels.
- Only validated spots reach sinks. Each sink owns a 256-record drop-oldest queue. Each of at most 32 local Telnet clients has 32 pending lines. Keep network, disk and formatting work off worker publication. Count sink drops separately from telemetry and sample drops.
- Keep tray code Windows-specific and core dependencies standard-library only. Require Linux and Windows native race runs plus Linux amd64/arm64, Windows amd64 and macOS arm64 CGO-disabled builds before tagging v0.1.0.

## Slice 5 profiles, analysis and diagnostics
- Schedule weekly half-open UTC windows. Base covers gaps. Profiles switch serially, after all previous frame consumers, workers and telemetry collectors join. Keep the shared generation counter monotonic and keep HTTP and sinks outside acquisition lifetimes.
- Compute noise median, MAD and hysteresis from bounded copies off the sample path. Reset decoder history when changing targets. Keep raw decoder events unchanged.
- Deduplication affects only the 200-row console/export ring. Never accumulate a separate unbounded key map. Scope groups to profile, callsign, mode and RF Hz. Apply the existing web auth middleware to every export and diagnostic endpoint.
- Keep --check and --at free of network and process startup. --diag reads only the live loopback console. No clock probes unless the operator supplies a reference.

## Slice 6 guards and runtime control
- Keep schedule_min_dwell and schedule_cooldown optional, zero by default and capped at 24h. Use monotonic elapsed time for guards and UTC for rules. Reevaluate after draining. Keep per-profile departure times bounded.
- Clear --profile with --resume-schedule or the protected /config POST form. Preserve GET-only access outside the protected schedule and settings actions, Basic Auth, CSRF and origin checks. Never persist a runtime override. Keep --check offline and --diag live.
- Apply mode, callsign, profile, inclusive since UTC and limit before export. Limit each snapshot to 200 groups, 1 MiB encoded, 4096 query bytes and eight concurrent downloads. Release locks before encoding or writing.
- Windows acceptance includes the full five-run race suite and twenty runs for webui, schedule and noise. Retain all CI targets. Before release run native Linux and macOS vet, five-run race suites and twenty TestProcessTree race runs. Verify descendant teardown on watchdog, profile replacement and shutdown.

## Slice 7 station contract
- Preserve legacy --config operation. Directory owners lock station.lock. Save schema 1 via synced temporary files and replacement. Never commit recordings, credentials or generated state.
- Receiver profiles change frequency only. Build one immutable channel pool per capture epoch. Require complete input coverage. Keep RF math in router/freq.go, protocol identifiers in spyproto and DSP in EasySpyServ.
- Consolidate identical requests. Preserve separate bounded worker queues and trusted receiver instance, capture generation, channel ID, connection generation and decoder session. Reject stale events.
- Supervise managed children through internal/process. Keep tokens out of logs, decoder environments, arguments and JSON. Remote control requires authenticated TLS.
- Verify real EasySpyServ marker playback, retuning, setup, child recovery and zero-allocation dispatch. SKIM_TEST_RECORDING is optional local test input only. Update the pinned EasySpyServ commit in CI, scripts/release and documentation when changing the shared contract.

## Slice 8 native decoder bundles

- Keep skimmasterd CGO-free. Compile adapters separately with scripts/build-decoders.ps1 or sh scripts/build-decoders.sh. Keep mock-based default tests independent of native tools.
- Preserve explicit command and argument behavior. For automatic station presets leave command and args empty. Resolve the canonical executable from the sibling decoders directory, managed bin directory, then PATH. Validate a present decoders.json before use. Never execute probes in --check.
- Never bridge dropped audio across a native slot. Invalidate the affected native AF session, recycle its queued samples and align again on the next available UTC boundary. Other workers keep their independent queues. Live UTC is estimated. Offline UTC comes from the test recording metadata.
- Keep RF calculations in router, with offline translation restricted to tagged tests. No production DSP in the daemon. Preserve the 64 KiB NDJSON limit and use stderr only for startup or faults.
- Run go test -tags=realdecoders ./internal/worker/... after building adapters. SKIM_TEST_RECORDING enables optional local RF64 checks. Never commit or package private captures. See decoders/README.md for the end-to-end test.
- Ship matching source and upstream notices with every release. Keep EasySpyServ unchanged. Preserve the native POSIX release gates.
- Setup probes trusted adapters in decoders/ and decoders/local/ via --capabilities (alias --metadata). Keep discovery bounded and out of --check. Managed WAV setup reads the file rate before validation.
- Discover trusted Windows plugin DLLs in extio/ beside the daemon by reading PE headers without loading DLLs. Test uses one bounded temporary managed receiver or a read-only external handshake, never saves or launches decoders.
- Managed setup tests require a spectrum frame. Keep the last 2 KiB of test stderr, redact the temporary control credential and join the process before returning diagnostics. Keep radio preflight limits aligned with EasySpyServ Config.Limits.
- Keep ExtIO capability inspection in architecture-matched helper processes with bounded output and a three-second deadline. Only display enumerated controls. Do not infer hardware limits from the classic API ceiling. Ship both helpers on Windows amd64.

## Digital messages
- Preserve the complete decoded text in spot.message for FT8, FT4 and WSPR. For payloads without a reliable transmitter, use a decode record with message and offset_hz. Never publish decode-only records to callsign sinks. Keep /messages independent of spot grouping, bounded to 200 records, and use the existing SSE endpoint.
 - FTx mapping uses the 200-message snapshot only. Keep Maidenhead parsing and great-circle geometry outside sample and event locks. Never infer station locations from callsign prefixes. Embed offline map assets.

## Operator displays
- Preserve optional slot_ms (estimated live UTC slot start in Unix milliseconds), dt_s, drift_hz and snr_db. Missing metrics display as an em dash. Compute signal metrics in adapters only.
- CW decode events carry rolling text and track ID. Keep at most 200 latest tracks for 15 seconds, separate from confirmed spots, FTx messages and reporting sinks. Use the existing SSE stream.

- Limit CW live copy to 256 characters per track. Only CW callsign spots reach readable stdout. Keep the complete --json event stream.
- Exclude FT8, FT4 and WSPR from passband noise sampling, histories and alerts. Keep per-signal SNR.

- Give each console panel a stable ID and a native details/summary title bar. Remember fold state per page in browser storage. Folding must leave SSE and reception active. Setup uses script-free disclosures and keeps feedback and save controls outside them.

- Share bounded CW frequency state rules between the readable terminal and operator views. Use router.CWDisplayKHz, update same-call repeats in place and replace changed calls. Preserve exact RF in exports, JSON and live copy.

## Guided settings and CW qualification
- Only mount /settings on loopback. Require a local peer, loopback Host, same-origin POST, CSRF and a bounded body. Review before atomic replacement. Keep executable paths and arguments out of editable fields. Reject stale forms and disk conflicts.
- Settings reloads serialize acquisition shutdown and startup while retaining the listener, sinks and generation counters. First-run setup keeps custom program controls behind its one-time token.
- The bundled Morse adapter counts complete callsign words in the latest 256 transcript bytes per track. Require CQ or sender context, format checks and 1–3 matching copies (default two). Never count repeated polls as independent copies. Run the Meson parser tests and tagged TestDirectedCQSignals with rebuilt binaries.

- Decoder selection stays independent of scheduled tuning. Show band, IQ center or AF dial and RF listening span. Use the requested IQ rate for activation and the usable filter width for the displayed CW span. Share station.css across setup and settings.

## Local scheduler editor
- Keep /scheduler and /settings separate with loopback, origin, CSRF, stale-file and review checks. Invalidate the other editor's review after either save. Never apply unreviewed station changes with a schedule.
- Validate weekly UTC windows even when schedule_paused is true. Apply saved plans on the rotation loop, preserving managed receiver ownership and guard history for retained targets. Manual holds are runtime only.
